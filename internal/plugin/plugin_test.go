package plugin

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/feeeei/sub2api-plugin-framework/hostemu"
	"github.com/feeeei/sub2api-plugin-framework/plugintest"
	"github.com/feeeei/sub2api-plugin-framework/sdk"

	pluginroot "github.com/sub2api-plugins/sub2api-plugin-codex-candy-eval"
)

func testInfo() sdk.Info {
	return sdk.MustInfoFromManifestSource(pluginroot.ManifestSource)
}

func newTestPlugin(t *testing.T) *Plugin {
	t.Helper()
	p := New(testInfo())
	t.Cleanup(p.Close)
	return p
}

// TestConformance 执行 Sub2API 插件框架的标准宿主契约一致性测试。
func TestConformance(t *testing.T) {
	expected := testInfo()
	plugintest.RunConformance(t, func(t *testing.T) sdk.Plugin {
		return newTestPlugin(t)
	}, plugintest.ConformanceOptions{ExpectedInfo: &expected})
}

func TestConfigValidationAndStandalone21(t *testing.T) {
	if !HasStandalone21("最少需要取出 **21** 个糖果。") {
		t.Fatal("expected standalone 21 to match")
	}
	if HasStandalone21("日期 2021 年，编号 215，共 121 颗") {
		t.Fatal("expected embedded digits not to match standalone 21")
	}

	if code := ExtractMarkupCode("回答如下：\n```svg\n<svg viewBox=\"0 0 10 10\"></svg>\n```\n完毕", "svg"); !strings.HasPrefix(code, "<svg") {
		t.Fatalf("unexpected extracted svg: %q", code)
	}

	rejected := []string{
		`{"extra_headers":{"Authorization":"Bearer bad"}}`,
		`{"proxy_override":"ftp://bad"}`,
		`{"unknown_field":true}`,
		`{"action":{"id":"cmd-1","type":"run_candy","model":"gpt-5.4"}}`, // missing account_ids / all
		`{"action":{"id":"cmd-2","type":"run_fingerprint","all":true,"model":"gpt-5.4(high)"}}`,
	}
	for _, raw := range rejected {
		if _, err := Codec.Decode([]byte(raw)); err == nil {
			t.Errorf("expected config %s to fail validation", raw)
		}
	}
}

func fakeCodexJWT(planType, email string) string {
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"none","typ":"JWT"}`))
	claims := fmt.Sprintf(`{"https://api.openai.com/auth":{"chatgpt_plan_type":%q},"https://api.openai.com/profile":{"email":%q}}`, planType, email)
	payload := base64.RawURLEncoding.EncodeToString([]byte(claims))
	return header + "." + payload + ".sig"
}

func writeSSECompleted(w http.ResponseWriter, answer string, inputTok, outputTok, reasoningTok int64) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.WriteHeader(http.StatusOK)
	payload := map[string]any{
		"type": "response.completed",
		"response": map[string]any{
			"status": "completed",
			"output": []map[string]any{
				{
					"type": "message",
					"content": []map[string]any{
						{"type": "output_text", "text": answer},
					},
				},
			},
			"usage": map[string]any{
				"input_tokens":  inputTok,
				"output_tokens": outputTok,
				"output_tokens_details": map[string]any{
					"reasoning_tokens": reasoningTok,
				},
			},
		},
	}
	raw, _ := json.Marshal(payload)
	_, _ = fmt.Fprintf(w, "data: %s\n\n", raw)
}

func TestEndToEndEvaluationsAndKVPersistence(t *testing.T) {
	origRetry := retryDelay
	retryDelay = 10 * time.Millisecond
	t.Cleanup(func() { retryDelay = origRetry })

	var fpCallIdx atomic.Int32
	// 生成一条满足 ModelLike（自相关显著为负）的 1..355 伪模型序列供指纹流水线端到端验证。
	modelLikeSeq := func() string {
		vals := make([]string, 200)
		for i := range vals {
			if i%2 == 0 {
				vals[i] = strconv.Itoa(20 + (i*7)%110)
			} else {
				vals[i] = strconv.Itoa(220 + (i*11)%125)
			}
		}
		return strings.Join(vals, ", ")
	}()

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/backend-api/codex/models" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"models":[{"slug":"gpt-6.1-sol"},{"slug":"gpt-5.4"}]}`)
			return
		}
		if r.Header.Get("Authorization") != "Bearer "+fakeCodexJWT("pro", "pro@example.com") {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `{"error":{"message":"invalid token"}}`)
			return
		}
		if r.Header.Get("Chatgpt-Account-Id") != "ws-test-123" {
			w.WriteHeader(http.StatusForbidden)
			_, _ = io.WriteString(w, `{"error":{"message":"missing chatgpt-account-id"}}`)
			return
		}
		rawBody, _ := io.ReadAll(r.Body)
		bodyStr := string(rawBody)

		switch {
		case strings.Contains(bodyStr, "黑色的袋子里放有三种口味的糖果") && !strings.Contains(bodyStr, "孙悟空"):
			writeSSECompleted(w, "经过抽屉原理推导，最少需要取出 **21** 颗糖果。", 14200, 180, 120)
		case strings.Contains(bodyStr, "鹈鹕骑着自行车在孙悟空"):
			writeSSECompleted(w, "好的：\n```svg\n<svg xmlns=\"http://www.w3.org/2000/svg\" viewBox=\"0 0 200 100\"><text x=\"20\" y=\"50\">21!</text></svg>\n```", 14300, 520, 200)
		default:
			fpCallIdx.Add(1)
			writeSSECompleted(w, modelLikeSeq, 14100, 410, 0)
		}
	}))
	defer upstream.Close()

	hostSvc := hostemu.NewMemoryHostServices()
	hostSvc.AddAccount(
		hostemu.AccountRecord{
			ID:          101,
			Platform:    "openai",
			AccountType: "oauth",
			Name:        "Codex-Pro-01",
			Status:      "active",
			Schedulable: true,
			Metadata:    map[string]any{"Priority": 10, "Concurrency": 5},
		},
		&hostemu.IdentityRecord{
			Token: fakeCodexJWT("pro", "pro@example.com"),
			Headers: http.Header{
				"Chatgpt-Account-Id": {"ws-test-123"},
				"Originator":         {"codex_cli_rs"},
				"User-Agent":         {"codex_cli_rs/0.146.0 (Ubuntu 22.4.0; x86_64) xterm-256color"},
				"Version":            {"0.146.0"},
			},
		},
	)

	h := plugintest.New(t, newTestPlugin(t), plugintest.WithHostServices(hostSvc))
	ctx := context.Background()

	waitStatus := func(check func(status map[string]any) bool) map[string]any {
		t.Helper()
		deadline := time.Now().Add(6 * time.Second)
		var last map[string]any
		for time.Now().Before(deadline) {
			health, err := h.Health(ctx)
			if err != nil {
				t.Fatalf("Health failed: %v", err)
			}
			_ = json.Unmarshal([]byte(health.GetStatusJson()), &last)
			if check(last) {
				return last
			}
			time.Sleep(25 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for status condition; last=%+v", last)
		return nil
	}

	applyAction := func(action map[string]any) []byte {
		t.Helper()
		cfg := map[string]any{
			"codex_responses_url": upstream.URL + "/backend-api/codex/responses",
			"codex_models_url":    upstream.URL + "/backend-api/codex/models",
			"test_url":            upstream.URL + "/backend-api/codex/models",
			"action":              action,
		}
		raw, _ := json.Marshal(cfg)
		normalized, err := h.ValidateAndApplyConfig(ctx, raw)
		if err != nil {
			t.Fatalf("ValidateAndApplyConfig(%v): %v", action["type"], err)
		}
		return normalized
	}

	// 1. 执行糖果题测试并验证重复 ApplyConfig 幂等不重跑
	candyNorm := applyAction(map[string]any{
		"id":           "cmd-candy-1",
		"issued_at_ms": time.Now().UnixMilli(),
		"type":         "run_candy",
		"account_ids":  []string{"101"},
		"model":        "gpt-6.1-sol",
		"effort":       "low",
		"runs":         1,
	})
	// 再次 ApplyConfig 相同配置应当幂等
	if _, err := h.ApplyConfig(ctx, candyNorm); err != nil {
		t.Fatalf("duplicate ApplyConfig failed: %v", err)
	}

	st := waitStatus(func(s map[string]any) bool {
		accts, _ := s["accounts"].([]any)
		if len(accts) != 1 {
			return false
		}
		a0, _ := accts[0].(map[string]any)
		candies, _ := a0["candies"].([]any)
		return len(candies) == 1
	})
	acct0 := st["accounts"].([]any)[0].(map[string]any)
	if acct0["plan_type"] != "pro" {
		t.Errorf("expected JWT extracted plan_type=pro, got %v", acct0["plan_type"])
	}
	candy0 := acct0["candies"].([]any)[0].(map[string]any)
	if candy0["status"] != "correct" {
		t.Fatalf("expected candy status=correct, got %+v", candy0)
	}

	// 2. 执行指纹检测
	applyAction(map[string]any{
		"id":           "cmd-fp-1",
		"issued_at_ms": time.Now().UnixMilli(),
		"type":         "run_fingerprint",
		"account_ids":  []string{"101"},
		"model":        "gpt-6.1-sol",
		"concurrency":  3,
	})
	st = waitStatus(func(s map[string]any) bool {
		accts, _ := s["accounts"].([]any)
		if len(accts) != 1 {
			return false
		}
		a0, _ := accts[0].(map[string]any)
		fps, _ := a0["fingerprints"].([]any)
		return len(fps) == 1 && a0["running"] == nil
	})
	fp0 := st["accounts"].([]any)[0].(map[string]any)["fingerprints"].([]any)[0].(map[string]any)
	if fp0["status"] != "completed" || fp0["attribution"] == nil {
		t.Fatalf("expected fingerprint status=completed with attribution, got %+v", fp0)
	}

	// 3. 执行画鹈鹕（多合一版）
	applyAction(map[string]any{
		"id":           "cmd-pelican-1",
		"issued_at_ms": time.Now().UnixMilli(),
		"type":         "run_pelican",
		"account_ids":  []string{"101"},
		"model":        "gpt-6.1-sol",
		"effort":       "low",
		"variant":      "all-in-one",
	})
	st = waitStatus(func(s map[string]any) bool {
		accts, _ := s["accounts"].([]any)
		if len(accts) != 1 {
			return false
		}
		a0, _ := accts[0].(map[string]any)
		pels, _ := a0["pelicans"].([]any)
		return len(pels) == 1 && a0["running"] == nil
	})
	pel0 := st["accounts"].([]any)[0].(map[string]any)["pelicans"].([]any)[0].(map[string]any)
	if pel0["status"] != "completed" || !strings.Contains(fmt.Sprint(pel0["html"]), "<svg") {
		t.Fatalf("expected completed pelican with inline svg html, got %+v", pel0)
	}

	// 等待异步 KV 落盘后模拟插件进程重启，确认历史记录从 KV 完整恢复且旧指令不会重放！
	time.Sleep(150 * time.Millisecond)
	h2 := plugintest.New(t, newTestPlugin(t), plugintest.WithHostServices(hostSvc))
	// 模拟宿主启动时重放已保存配置（且令 issued_at_ms 过期以覆盖冷启动保护）
	staleActionCfg := map[string]any{
		"codex_responses_url": upstream.URL + "/backend-api/codex/responses",
		"codex_models_url":    upstream.URL + "/backend-api/codex/models",
		"action": map[string]any{
			"id":           "cmd-stale-old",
			"issued_at_ms": time.Now().Add(-10 * time.Minute).UnixMilli(),
			"type":         "run_candy",
			"account_ids":  []string{"101"},
			"model":        "gpt-6.1-sol",
			"runs":         1,
		},
	}
	staleRaw, _ := json.Marshal(staleActionCfg)
	if _, err := h2.ValidateAndApplyConfig(ctx, staleRaw); err != nil {
		t.Fatalf("h2 ValidateAndApplyConfig: %v", err)
	}

	deadline := time.Now().Add(4 * time.Second)
	restored := false
	for time.Now().Before(deadline) {
		health, err := h2.Health(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var snap map[string]any
		_ = json.Unmarshal([]byte(health.GetStatusJson()), &snap)
		accts, _ := snap["accounts"].([]any)
		if len(accts) == 1 {
			a0 := accts[0].(map[string]any)
			cLen := len(a0["candies"].([]any))
			fLen := len(a0["fingerprints"].([]any))
			pels := a0["pelicans"].([]any)
			if cLen == 1 && fLen == 1 && len(pels) == 1 {
				p0 := pels[0].(map[string]any)
				if strings.Contains(fmt.Sprint(p0["html"]), "<svg") {
					restored = true
					break
				}
			}
		}
		time.Sleep(30 * time.Millisecond)
	}
	if !restored {
		t.Fatal("records were not restored from host KV across plugin restart")
	}
}

func TestNotConfiguredIsNotSent(t *testing.T) {
	h := plugintest.New(t, newTestPlugin(t))
	req, _ := http.NewRequest(http.MethodGet, "http://127.0.0.1:9/", nil)
	_, err := h.Forward(context.Background(), req, hostemu.ForwardMeta{})
	var te *hostemu.TransportError
	if !errors.As(err, &te) || te.RequestSent || !strings.Contains(te.Code, "NOT_CONFIGURED") {
		t.Fatalf("expected not-sent NOT_CONFIGURED error, got %v", err)
	}
}
