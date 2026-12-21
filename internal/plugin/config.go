package plugin

import (
	"errors"
	"fmt"
	"net/textproto"
	"net/url"
	"slices"
	"strings"
	"unicode"

	"github.com/feeeei/sub2api-plugin-framework/sdk/config"
	"github.com/feeeei/sub2api-plugin-framework/sdk/transport"
	"github.com/sub2api-plugins/sub2api-plugin-codex-candy-eval/internal/fingerprint"
)

const (
	DefaultCodexResponsesURL = "https://chatgpt.com/backend-api/codex/responses"
	DefaultCodexModelsURL    = "https://chatgpt.com/backend-api/codex/models"
	DefaultTestURL           = "https://chatgpt.com/"
)

// ActionCommand 表示前端 UI 通过 config.save 下发的一次幂等操作指令。
// 每次操作携带唯一的 ID 与客户端毫秒时间戳，插件在内存中去重并在重启冷启动时忽略过期历史指令，
// 满足宿主对同一配置重复 ApplyConfig（例如回滚、TestConfig 或进程拉起）的幂等要求。
type ActionCommand struct {
	ID          string   `json:"id"`
	IssuedAtMS  int64    `json:"issued_at_ms"`
	Type        string   `json:"type"`
	AccountIDs  []string `json:"account_ids,omitempty"`
	All         bool     `json:"all,omitempty"`
	Model       string   `json:"model,omitempty"`
	Effort      string   `json:"effort,omitempty"`
	Runs        int      `json:"runs,omitempty"`
	Concurrency int      `json:"concurrency,omitempty"`
	Variant     string   `json:"variant,omitempty"`
	TargetTest  string   `json:"target_test,omitempty"`
}

// Config 是插件完整配置：既包含标准 OpenAI OAuth 出站传输参数，也承载评测端点与幂等 UI 操作指令。
type Config struct {
	ProxyOverride                string            `json:"proxy_override"`
	DialTimeoutSeconds           int               `json:"dial_timeout_seconds"`
	ResponseHeaderTimeoutSeconds int               `json:"response_header_timeout_seconds"`
	IdleConnTimeoutSeconds       int               `json:"idle_conn_timeout_seconds"`
	MaxIdleConnsPerHost          int               `json:"max_idle_conns_per_host"`
	ExtraHeaders                 map[string]string `json:"extra_headers"`
	InsecureSkipVerify           bool              `json:"insecure_skip_verify"`
	TestURL                      string            `json:"test_url"`
	CodexResponsesURL            string            `json:"codex_responses_url"`
	CodexModelsURL               string            `json:"codex_models_url"`
	CustomModels                 []string          `json:"custom_models"`
	Action                       *ActionCommand    `json:"action,omitempty"`
}

// DefaultConfig 返回完整默认配置；每次调用都返回独立副本。
func DefaultConfig() Config {
	return Config{
		DialTimeoutSeconds:           15,
		ResponseHeaderTimeoutSeconds: 0,
		IdleConnTimeoutSeconds:       90,
		MaxIdleConnsPerHost:          32,
		ExtraHeaders:                 map[string]string{},
		TestURL:                      DefaultTestURL,
		CodexResponsesURL:            DefaultCodexResponsesURL,
		CodexModelsURL:               DefaultCodexModelsURL,
		CustomModels:                 []string{},
	}
}

// Codec 在 ValidateConfig 与 ApplyConfig 之间共享，严格拒绝未知字段并保证规范化幂等。
var Codec = config.Codec[Config]{Default: DefaultConfig, Validate: validateConfig}

var protectedHeaders = map[string]struct{}{
	"Authorization":       {},
	"Proxy-Authorization": {},
	"Host":                {},
	"Content-Length":      {},
	"Transfer-Encoding":   {},
	"Connection":          {},
	"Upgrade":             {},
	"Cookie":              {},
}

var validEfforts = []string{"", "none", "low", "medium", "high", "xhigh", "max"}

func validateConfig(c *Config) error {
	if c.DialTimeoutSeconds < 1 || c.DialTimeoutSeconds > 120 {
		return errors.New("dial_timeout_seconds 必须在 1 到 120 之间")
	}
	if c.ResponseHeaderTimeoutSeconds < 0 || c.ResponseHeaderTimeoutSeconds > 600 {
		return errors.New("response_header_timeout_seconds 必须在 0 到 600 之间")
	}
	if c.IdleConnTimeoutSeconds < 1 || c.IdleConnTimeoutSeconds > 600 {
		return errors.New("idle_conn_timeout_seconds 必须在 1 到 600 之间")
	}
	if c.MaxIdleConnsPerHost < 1 || c.MaxIdleConnsPerHost > 256 {
		return errors.New("max_idle_conns_per_host 必须在 1 到 256 之间")
	}
	c.ProxyOverride = strings.TrimSpace(c.ProxyOverride)
	if _, err := transport.ParseProxyURL(c.ProxyOverride); err != nil {
		return fmt.Errorf("proxy_override 无效: %w", err)
	}
	var err error
	if c.TestURL, err = validateHTTPURL("test_url", c.TestURL, DefaultTestURL); err != nil {
		return err
	}
	if c.CodexResponsesURL, err = validateHTTPURL("codex_responses_url", c.CodexResponsesURL, DefaultCodexResponsesURL); err != nil {
		return err
	}
	if c.CodexModelsURL, err = validateHTTPURL("codex_models_url", c.CodexModelsURL, DefaultCodexModelsURL); err != nil {
		return err
	}
	if c.ExtraHeaders == nil {
		c.ExtraHeaders = map[string]string{}
	}
	normalizedHeaders := make(map[string]string, len(c.ExtraHeaders))
	for key, value := range c.ExtraHeaders {
		canonical := textproto.CanonicalMIMEHeaderKey(strings.TrimSpace(key))
		if canonical == "" {
			return errors.New("extra_headers 包含空的头名称")
		}
		if _, protected := protectedHeaders[canonical]; protected {
			return fmt.Errorf("extra_headers 不允许设置受保护的头 %s", canonical)
		}
		if strings.ContainsAny(value, "\r\n") {
			return fmt.Errorf("extra_headers[%s] 不能包含换行", canonical)
		}
		normalizedHeaders[canonical] = value
	}
	c.ExtraHeaders = normalizedHeaders

	cleanedModels := make([]string, 0, len(c.CustomModels))
	seenModels := make(map[string]struct{}, len(c.CustomModels))
	for _, m := range c.CustomModels {
		m = strings.TrimSpace(m)
		if m == "" {
			continue
		}
		if !validModelName(m, true) {
			return fmt.Errorf("custom_models 包含无效模型名称 %q", m)
		}
		if _, dup := seenModels[m]; !dup {
			seenModels[m] = struct{}{}
			cleanedModels = append(cleanedModels, m)
		}
	}
	if len(cleanedModels) > 200 {
		return errors.New("custom_models 最多允许 200 个模型")
	}
	c.CustomModels = cleanedModels

	if c.Action != nil {
		if err := validateAction(c.Action); err != nil {
			return err
		}
	}
	return nil
}

func validateHTTPURL(field, raw, fallback string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		trimmed = fallback
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return "", fmt.Errorf("%s 必须是有效的 http(s) 绝对地址", field)
	}
	return trimmed, nil
}

func validateAction(a *ActionCommand) error {
	a.ID = strings.TrimSpace(a.ID)
	a.Type = strings.TrimSpace(a.Type)
	a.Model = strings.TrimSpace(a.Model)
	a.Effort = strings.ToLower(strings.TrimSpace(a.Effort))
	a.Variant = strings.TrimSpace(a.Variant)
	a.TargetTest = strings.ToLower(strings.TrimSpace(a.TargetTest))

	if a.ID == "" || len(a.ID) > 128 || strings.IndexFunc(a.ID, unicode.IsControl) >= 0 {
		return errors.New("action.id 无效")
	}
	cleanedIDs := make([]string, 0, len(a.AccountIDs))
	seenIDs := make(map[string]struct{}, len(a.AccountIDs))
	for _, id := range a.AccountIDs {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if len(id) > 64 || strings.IndexFunc(id, unicode.IsControl) >= 0 {
			return errors.New("action.account_ids 包含无效账号标识")
		}
		if _, dup := seenIDs[id]; !dup {
			seenIDs[id] = struct{}{}
			cleanedIDs = append(cleanedIDs, id)
		}
	}
	if len(cleanedIDs) > 2000 {
		return errors.New("单次操作选择的账号数量过多")
	}
	if len(cleanedIDs) == 0 {
		a.AccountIDs = nil
	} else {
		a.AccountIDs = cleanedIDs
	}

	switch a.Type {
	case "run_candy":
		if !validModelName(a.Model, true) {
			return errors.New("请选择有效的测试模型")
		}
		if !slices.Contains(validEfforts, a.Effort) {
			return fmt.Errorf("不支持的推理强度 %q", a.Effort)
		}
		if a.Runs <= 0 {
			a.Runs = 1
		}
		if a.Runs > candyMaxRuns {
			return fmt.Errorf("每账号测试次数须在 1 到 %d 之间", candyMaxRuns)
		}
		if !a.All && len(a.AccountIDs) == 0 {
			return errors.New("请至少选择一个待测账号")
		}
	case "run_fingerprint":
		if !validModelName(a.Model, false) {
			return errors.New("请选择不含推理强度括号后缀的模型进行指纹检测")
		}
		if !slices.Contains(validEfforts, a.Effort) {
			return fmt.Errorf("不支持的推理强度 %q", a.Effort)
		}
		if a.Concurrency == 0 {
			a.Concurrency = fingerprint.ChallengeCount
		}
		if a.Concurrency < 1 || a.Concurrency > fingerprint.ChallengeCount {
			return fmt.Errorf("每账号并发须为 1–%d", fingerprint.ChallengeCount)
		}
		if !a.All && len(a.AccountIDs) == 0 {
			return errors.New("请至少选择一个待测账号")
		}
	case "run_pelican":
		if !validModelName(a.Model, true) {
			return errors.New("请选择有效的测试模型")
		}
		if !slices.Contains(validEfforts, a.Effort) {
			return fmt.Errorf("不支持的推理强度 %q", a.Effort)
		}
		if _, ok := findPelicanVariant(a.Variant); !ok {
			return errors.New("请选择画鹈鹕版本（original 或 all-in-one）")
		}
		if !a.All && len(a.AccountIDs) == 0 {
			return errors.New("请至少选择一个待测账号")
		}
	case "cancel_runs":
		if !a.All && len(a.AccountIDs) == 0 {
			return errors.New("请指定要停止的账号")
		}
	case "clear_records":
		switch a.TargetTest {
		case "candy", "fingerprint", "pelican", "all":
		default:
			return errors.New("清空记录的 target_test 必须为 candy、fingerprint、pelican 或 all")
		}
	case "refresh_accounts":
	default:
		return fmt.Errorf("未知的 action.type %q", a.Type)
	}
	return nil
}
