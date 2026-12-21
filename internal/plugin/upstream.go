package plugin

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/feeeei/sub2api-plugin-framework/sdk/hostsvc"
	"github.com/feeeei/sub2api-plugin-framework/sdk/transport"
)

const (
	challengeTimeout   = 3 * time.Minute
	answerTimeout      = 10 * time.Minute
	modelAttempts      = 3
	maxSSEStreamBytes  = 12 << 20
	maxUpstreamErrBody = 64 << 10
)

var retryDelay = 2 * time.Second

// Usage 统计单次或多次带重试模型请求的 Token 消耗。
type Usage struct {
	InputTokens     int64 `json:"input_tokens"`
	OutputTokens    int64 `json:"output_tokens"`
	ReasoningTokens int64 `json:"reasoning_tokens"`
}

func (u *Usage) add(v Usage) {
	u.InputTokens += v.InputTokens
	u.OutputTokens += v.OutputTokens
	u.ReasoningTokens += v.ReasoningTokens
}

type modelResponse struct {
	Answer string
	Usage
}

type retryableError struct{ err error }

func (e retryableError) Error() string { return e.err.Error() }
func (e retryableError) Unwrap() error { return e.err }

func validModelName(model string, allowEffort bool) bool {
	return model != "" && len(model) <= 200 && strings.IndexFunc(model, unicode.IsControl) < 0 &&
		(allowEffort || !strings.ContainsAny(model, "()"))
}

// stripEffortSuffix 拆分形如 "gpt-5.4(high)" 的模型后缀：返回基础模型名与括号内的强度（若无则原样返回）。
func splitModelEffort(model, effort string) (string, string) {
	model = strings.TrimSpace(model)
	effort = strings.ToLower(strings.TrimSpace(effort))
	if effort == "none" {
		effort = ""
	}
	if strings.HasSuffix(model, ")") {
		if idx := strings.LastIndex(model, "("); idx > 0 {
			inParen := strings.ToLower(strings.TrimSpace(model[idx+1 : len(model)-1]))
			if slices.Contains(validEfforts, inParen) && inParen != "" && inParen != "none" {
				base := strings.TrimSpace(model[:idx])
				if effort == "" {
					effort = inParen
				}
				return base, effort
			}
		}
	}
	return model, effort
}

// askCodex 向选定 Sub2API 账号发起 Codex Responses 流式请求，并在流中断或回答不满足 accept 时最多重试 3 次。
// 认证失败、额度耗尽、账号冷却以及糖果题答错不会重试；重试期间的 Token 用量累加统计。
func (p *Plugin) askCodex(
	ctx context.Context,
	acct AccountMeta,
	model, effort, instructions, prompt string,
	limit time.Duration,
	accept func(answer string) error,
) (out modelResponse, attempts int, err error) {
	resolvedModel, resolvedEffort := splitModelEffort(model, effort)
	body, turnHeaders := codexTurn(acct.ID, resolvedModel, resolvedEffort, instructions, prompt)
	timeoutErr := fmt.Errorf("模型 %d 分钟内未完成回答，已中断请求", max(1, int(limit.Minutes())))

	for delay := retryDelay; ; delay *= 2 {
		if err = ctx.Err(); err != nil {
			return out, attempts, err
		}
		attempts++
		reqCtx, cancel := context.WithTimeoutCause(ctx, limit, timeoutErr)
		resp, execErr := p.executeCodexModel(reqCtx, acct, body, turnHeaders)
		cancel()

		out.Answer = resp.Answer
		out.add(resp.Usage)
		err = execErr
		if err == nil && accept != nil {
			if acceptErr := accept(resp.Answer); acceptErr != nil {
				err = retryableError{err: acceptErr}
			}
		}
		if err == nil || attempts >= modelAttempts || !errors.As(err, new(retryableError)) {
			return out, attempts, err
		}
		select {
		case <-time.After(delay):
		case <-ctx.Done():
			return out, attempts, ctx.Err()
		}
	}
}

func (p *Plugin) executeCodexModel(ctx context.Context, acct AccountMeta, body codexRequest, turnHeaders http.Header) (modelResponse, error) {
	if err := ctx.Err(); err != nil {
		return modelResponse{}, context.Cause(ctx)
	}
	cfg, pool, host := p.current()
	if host == nil {
		return modelResponse{}, errors.New("宿主未启用 HostServices v2，无法获取账号凭据")
	}
	if cfg == nil || pool == nil {
		return modelResponse{}, errors.New("插件传输池尚未初始化")
	}

	idCtx, cancelID := context.WithTimeout(ctx, 12*time.Second)
	identity, err := host.Accounts().ResolveIdentity(idCtx, acct.NumericID)
	cancelID()
	if err != nil {
		if ctx.Err() != nil {
			return modelResponse{}, context.Cause(ctx)
		}
		return modelResponse{}, fmt.Errorf("解析账号出站凭据失败：%s", transport.SanitizeMessage(err.Error()))
	}
	if identity == nil || strings.TrimSpace(identity.Token) == "" {
		return modelResponse{}, errors.New("账号不在插件授权范围内或无法签发 OAuth 访问令牌")
	}

	// 从短期 JWT 载荷中提取非敏感展示标签（如套餐类型与脱敏邮箱），绝不持久化或打印 Token 本身。
	if plan, email := extractJWTDisplayProfile(identity.Token); plan != "" || email != "" {
		p.recordAccountProfile(acct.ID, plan, email)
	}

	targetURL := resolveResponsesEndpoint(cfg.CodexResponsesURL, acct.CustomBaseURL)
	var payload bytes.Buffer
	enc := json.NewEncoder(&payload)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(body); err != nil {
		return modelResponse{}, fmt.Errorf("序列化请求失败：%w", err)
	}
	rawBody := bytes.TrimSuffix(payload.Bytes(), []byte("\n"))

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, targetURL, bytes.NewReader(rawBody))
	if err != nil {
		return modelResponse{}, fmt.Errorf("构造上游请求失败：%w", err)
	}
	httpReq.ContentLength = int64(len(rawBody))

	for k, vals := range turnHeaders {
		for _, v := range vals {
			httpReq.Header.Add(k, v)
		}
	}
	// 叠加宿主签发的规范 Codex 客户端身份头与 ChatGPT 账号头（chatgpt-account-id、User-Agent、Originator、Version、OpenAI-Beta）。
	for k, vals := range identity.Headers {
		if len(vals) == 0 {
			continue
		}
		httpReq.Header.Del(k)
		for _, v := range vals {
			httpReq.Header.Add(k, v)
		}
	}
	for k, v := range cfg.ExtraHeaders {
		if _, exists := httpReq.Header[k]; !exists {
			httpReq.Header.Set(k, v)
		}
	}
	httpReq.Header.Set("Authorization", "Bearer "+strings.TrimSpace(identity.Token))

	proxy := identity.ProxyURL
	if cfg.ProxyOverride != "" {
		proxy = cfg.ProxyOverride
	}

	resp, err := pool.RoundTrip(httpReq, proxy)
	if err != nil {
		if ctx.Err() != nil {
			return modelResponse{}, context.Cause(ctx)
		}
		return modelResponse{}, retryableError{err: fmt.Errorf("上游连接失败：%s", transport.SanitizeMessage(err.Error()))}
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		errText := readUpstreamHTTPError(resp)
		httpErr := fmt.Errorf("HTTP %d：%s", resp.StatusCode, errText)
		if resp.StatusCode == http.StatusRequestTimeout || resp.StatusCode >= http.StatusInternalServerError {
			return modelResponse{}, retryableError{err: httpErr}
		}
		return modelResponse{}, httpErr
	}

	parsed, deltaFallback, err := readCodexSSEStream(ctx, resp.Body)
	if err != nil {
		if ctx.Err() != nil {
			return modelResponse{}, context.Cause(ctx)
		}
		return modelResponse{}, retryableError{err: err}
	}
	result, err := extractModelAnswer(parsed, deltaFallback)
	if err != nil {
		return result, retryableError{err: err}
	}
	return result, nil
}

func resolveResponsesEndpoint(defaultURL, customBase string) string {
	customBase = strings.TrimRight(strings.TrimSpace(customBase), "/")
	if customBase == "" {
		return defaultURL
	}
	lower := strings.ToLower(customBase)
	if strings.HasSuffix(lower, "/responses") {
		return customBase
	}
	if strings.Contains(lower, "/backend-api/codex") || strings.HasSuffix(lower, "/v1") {
		return customBase + "/responses"
	}
	return customBase + "/backend-api/codex/responses"
}

func readUpstreamHTTPError(resp *http.Response) string {
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, maxUpstreamErrBody))
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" {
		return resp.Status
	}
	var envelope struct {
		Detail any `json:"detail"`
		Error  any `json:"error"`
	}
	if json.Unmarshal(raw, &envelope) == nil {
		if msg := extractErrorField(envelope.Error); msg != "" {
			return transport.SanitizeMessage(truncate(msg, 360))
		}
		if msg := extractErrorField(envelope.Detail); msg != "" {
			return transport.SanitizeMessage(truncate(msg, 360))
		}
	}
	return transport.SanitizeMessage(truncate(trimmed, 360))
}

func extractErrorField(v any) string {
	switch val := v.(type) {
	case string:
		return strings.TrimSpace(val)
	case map[string]any:
		if msg, ok := val["message"].(string); ok && strings.TrimSpace(msg) != "" {
			if code, ok := val["code"].(string); ok && strings.TrimSpace(code) != "" {
				return strings.TrimSpace(code) + ": " + strings.TrimSpace(msg)
			}
			return strings.TrimSpace(msg)
		}
		if detail, ok := val["detail"].(string); ok && strings.TrimSpace(detail) != "" {
			return strings.TrimSpace(detail)
		}
	}
	return ""
}

type sseResponseItem struct {
	Type    string `json:"type"`
	Content []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"content"`
}

type sseResponseBody struct {
	Status string            `json:"status"`
	Error  json.RawMessage   `json:"error"`
	Output []sseResponseItem `json:"output"`
	Usage  struct {
		InputTokens         int64 `json:"input_tokens"`
		OutputTokens        int64 `json:"output_tokens"`
		OutputTokensDetails struct {
			ReasoningTokens int64 `json:"reasoning_tokens"`
		} `json:"output_tokens_details"`
	} `json:"usage"`
}

func (r sseResponseBody) completed() bool {
	return r.Status == "completed" && (len(r.Error) == 0 || string(r.Error) == "null")
}

func (r sseResponseBody) tokenUsage() Usage {
	return Usage{
		InputTokens:     r.Usage.InputTokens,
		OutputTokens:    r.Usage.OutputTokens,
		ReasoningTokens: r.Usage.OutputTokensDetails.ReasoningTokens,
	}
}

func readCodexSSEStream(ctx context.Context, body io.Reader) (out sseResponseBody, deltaText string, err error) {
	limited := io.LimitReader(body, maxSSEStreamBytes)
	reader := bufio.NewReaderSize(limited, 64*1024)

	var items []sseResponseItem
	var deltas strings.Builder
	final := false

	for {
		if ctx.Err() != nil {
			return out, deltas.String(), context.Cause(ctx)
		}
		line, readErr := reader.ReadBytes('\n')
		if len(line) > 0 {
			trimmed := bytes.TrimSpace(line)
			if data, ok := bytes.CutPrefix(trimmed, []byte("data:")); ok {
				data = bytes.TrimSpace(data)
				if len(data) > 0 && !bytes.Equal(data, []byte("[DONE]")) {
					var event struct {
						Type     string          `json:"type"`
						Delta    string          `json:"delta"`
						Response json.RawMessage `json:"response"`
						Item     json.RawMessage `json:"item"`
					}
					if json.Unmarshal(data, &event) == nil {
						switch event.Type {
						case "response.output_text.delta":
							deltas.WriteString(event.Delta)
						case "response.output_item.done":
							var item sseResponseItem
							if json.Unmarshal(event.Item, &item) == nil {
								items = append(items, item)
							}
						case "response.completed", "response.incomplete", "response.failed":
							raw := bytes.TrimSpace(event.Response)
							if len(raw) == 0 || raw[0] != '{' {
								return out, deltas.String(), errors.New("模型返回了无效的完成事件")
							}
							if err := json.Unmarshal(raw, &out); err != nil {
								return out, deltas.String(), fmt.Errorf("解析模型完成响应失败：%w", err)
							}
							status := strings.TrimPrefix(event.Type, "response.")
							if out.Status == "" {
								out.Status = status
							}
							final = true
						case "error":
							return out, deltas.String(), fmt.Errorf("模型流返回错误：%s", transport.SanitizeMessage(truncate(string(data), 360)))
						}
					}
				}
			}
		}
		if readErr != nil {
			if errors.Is(readErr, io.EOF) {
				break
			}
			return out, deltas.String(), fmt.Errorf("读取模型响应流中断：%s", transport.SanitizeMessage(readErr.Error()))
		}
	}
	if !final {
		return out, deltas.String(), errors.New("模型响应流在完成事件前中断")
	}
	if len(out.Output) == 0 {
		out.Output = items
	}
	return out, deltas.String(), nil
}

func extractModelAnswer(out sseResponseBody, deltaFallback string) (modelResponse, error) {
	res := modelResponse{Usage: out.tokenUsage()}
	if !out.completed() {
		return res, fmt.Errorf("模型响应未完成（%s）：%s", out.Status, truncate(string(out.Error), 300))
	}
	var answer strings.Builder
	for _, item := range out.Output {
		if item.Type != "message" {
			continue
		}
		for _, part := range item.Content {
			if part.Type == "output_text" || part.Type == "text" {
				answer.WriteString(part.Text)
			}
		}
	}
	text := answer.String()
	if strings.TrimSpace(text) == "" && strings.TrimSpace(deltaFallback) != "" {
		text = deltaFallback
	}
	if strings.TrimSpace(text) == "" {
		if slices.ContainsFunc(out.Output, func(item sseResponseItem) bool { return strings.HasSuffix(item.Type, "_call") }) {
			return res, errors.New("模型尝试调用工具，未直接输出文本回答")
		}
		return res, errors.New("模型未返回有效文本")
	}
	res.Answer = text
	return res, nil
}

// BuiltinCodexModels 是开箱即用的常用 Codex / GPT 评测模型清单（当上游模型清单尚未拉取时兜底，且始终与动态拉取结果合并）。
var BuiltinCodexModels = []string{
	"gpt-6.3-astra",
	"gpt-6.2-astra",
	"gpt-6.2-sol",
	"gpt-6.1-sol",
	"gpt-6.1-terra",
	"gpt-6-astra",
	"gpt-6-sol",
	"gpt-6-luna",
	"gpt-5.6-sol",
	"gpt-5.6-terra",
	"gpt-5.6-luna",
	"gpt-5.5",
	"gpt-5.4",
	"gpt-5.3-codex",
	"gpt-5.2-codex",
	"gpt-5.2",
	"gpt-5.1-codex-max",
	"gpt-5.1-codex",
	"gpt-5.1-codex-mini",
}

// fetchAccountCodexModels 使用账号的出站身份拉取上游 /backend-api/codex/models 支持的模型 slug 列表。
func fetchAccountCodexModels(
	ctx context.Context,
	identity *hostsvc.OutboundIdentity,
	modelsBaseURL string,
	customBaseURL string,
	pool *transport.Pool,
	proxyOverride string,
) ([]string, error) {
	if identity == nil || strings.TrimSpace(identity.Token) == "" || pool == nil {
		return nil, errors.New("账号凭据不可用")
	}
	endpoint := modelsBaseURL
	if strings.TrimSpace(customBaseURL) != "" {
		trimmed := strings.TrimRight(strings.TrimSpace(customBaseURL), "/")
		lower := strings.ToLower(trimmed)
		switch {
		case strings.HasSuffix(lower, "/models"):
			endpoint = trimmed
		case strings.Contains(lower, "/backend-api/codex") || strings.HasSuffix(lower, "/v1"):
			endpoint = trimmed + "/models"
		default:
			endpoint = trimmed + "/backend-api/codex/models"
		}
	}
	parsed, err := url.Parse(endpoint)
	if err != nil {
		return nil, err
	}
	q := parsed.Query()
	if q.Get("client_version") == "" {
		ver := strings.TrimSpace(identity.Headers.Get("Version"))
		if ver == "" {
			ver = codexClientVersion
		}
		q.Set("client_version", ver)
	}
	parsed.RawQuery = q.Encode()

	reqCtx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, parsed.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	for k, vals := range identity.Headers {
		if len(vals) == 0 {
			continue
		}
		req.Header.Del(k)
		for _, v := range vals {
			req.Header.Add(k, v)
		}
	}
	if req.Header.Get("Version") == "" {
		req.Header.Set("Version", codexClientVersion)
	}
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(identity.Token))

	proxy := identity.ProxyURL
	if proxyOverride != "" {
		proxy = proxyOverride
	}
	resp, err := pool.RoundTrip(req, proxy)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	var payload struct {
		Models []struct {
			Slug string `json:"slug"`
			ID   string `json:"id"`
		} `json:"models"`
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, err
	}
	seen := make(map[string]struct{})
	var ids []string
	addSlug := func(s string) {
		s = strings.TrimSpace(s)
		lower := strings.ToLower(s)
		if s == "" || strings.Contains(s, "*") || strings.Contains(lower, "image") || strings.HasPrefix(lower, "codex-auto-") {
			return
		}
		if !validModelName(s, true) {
			return
		}
		if _, exists := seen[s]; !exists {
			seen[s] = struct{}{}
			ids = append(ids, s)
		}
	}
	for _, m := range payload.Models {
		if m.Slug != "" {
			addSlug(m.Slug)
		} else {
			addSlug(m.ID)
		}
	}
	for _, m := range payload.Data {
		addSlug(m.ID)
	}
	slices.Sort(ids)
	return ids, nil
}

func itoa64(v int64) string { return strconv.FormatInt(v, 10) }
