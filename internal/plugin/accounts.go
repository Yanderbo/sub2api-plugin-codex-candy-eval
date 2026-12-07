package plugin

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/feeeei/sub2api-plugin-framework/sdk/hostsvc"
)

// AccountMeta 是单个 Sub2API OpenAI OAuth 账号在评测插件中的只读元数据视图。
type AccountMeta struct {
	ID            string    `json:"id"`
	NumericID     int64     `json:"numeric_id"`
	Name          string    `json:"name"`
	Platform      string    `json:"platform"`
	AccountType   string    `json:"account_type"`
	Email         string    `json:"email,omitempty"`
	PlanType      string    `json:"plan_type,omitempty"`
	Priority      int       `json:"priority"`
	Concurrency   int       `json:"concurrency,omitempty"`
	Status        string    `json:"status"`
	Schedulable   bool      `json:"schedulable"`
	Disabled      bool      `json:"disabled"`
	Unavailable   bool      `json:"unavailable,omitempty"`
	StatusMessage string    `json:"status_message,omitempty"`
	RetryAfter    time.Time `json:"next_retry_after,omitzero"`
	GroupIDs      []int64   `json:"group_ids,omitempty"`
	CustomBaseURL string    `json:"-"`
}

// AccountProfile 保存从短期 JWT 载荷或账号元数据中提炼出的非敏感展示属性（套餐与邮箱）。
type AccountProfile struct {
	PlanType string `json:"plan_type,omitempty"`
	Email    string `json:"email,omitempty"`
}

type hostAccountSnapshot struct {
	Priority                int            `json:"Priority"`
	Concurrency             int            `json:"Concurrency"`
	ErrorMessage            string         `json:"ErrorMessage"`
	RateLimitResetAt        *time.Time     `json:"RateLimitResetAt"`
	OverloadUntil           *time.Time     `json:"OverloadUntil"`
	TempUnschedulableUntil  *time.Time     `json:"TempUnschedulableUntil"`
	TempUnschedulableReason string         `json:"TempUnschedulableReason"`
	GroupIDs                []int64        `json:"GroupIDs"`
	Extra                   map[string]any `json:"Extra"`
}

func mapHostAccount(raw hostsvc.Account, cached AccountProfile, now time.Time) AccountMeta {
	idStr := strconv.FormatInt(raw.ID, 10)
	name := strings.TrimSpace(raw.Name)
	if name == "" {
		name = "Account #" + idStr
	}
	status := strings.TrimSpace(raw.Status)
	if status == "" {
		status = "active"
	}
	disabled := status != "active"

	meta := AccountMeta{
		ID:          idStr,
		NumericID:   raw.ID,
		Name:        name,
		Platform:    raw.Platform,
		AccountType: raw.AccountType,
		Status:      status,
		Schedulable: raw.Schedulable,
		Disabled:    disabled,
		PlanType:    cached.PlanType,
		Email:       cached.Email,
	}

	if len(raw.Metadata) > 0 {
		var snap hostAccountSnapshot
		if json.Unmarshal(raw.Metadata, &snap) == nil {
			meta.Priority = snap.Priority
			meta.Concurrency = snap.Concurrency
			meta.GroupIDs = snap.GroupIDs
			if plan := extraString(snap.Extra, "plan_type", "chatgpt_plan_type", "subscription_plan"); plan != "" {
				meta.PlanType = strings.ToLower(plan)
			}
			if email := extraString(snap.Extra, "email", "account_email", "chatgpt_email"); email != "" {
				meta.Email = email
			}
			if extraBool(snap.Extra, "custom_base_url_enabled") {
				meta.CustomBaseURL = extraString(snap.Extra, "custom_base_url")
			}

			if !raw.Schedulable && !disabled {
				meta.Unavailable = true
				var reasons []string
				var latest time.Time
				if snap.RateLimitResetAt != nil && snap.RateLimitResetAt.After(now) {
					reasons = append(reasons, "限流冷却中")
					latest = *snap.RateLimitResetAt
				}
				if snap.OverloadUntil != nil && snap.OverloadUntil.After(now) {
					reasons = append(reasons, "上游过载冷却中")
					if snap.OverloadUntil.After(latest) {
						latest = *snap.OverloadUntil
					}
				}
				if snap.TempUnschedulableUntil != nil && snap.TempUnschedulableUntil.After(now) {
					reason := strings.TrimSpace(snap.TempUnschedulableReason)
					if reason == "" {
						reason = "临时暂停调度"
					}
					reasons = append(reasons, reason)
					if snap.TempUnschedulableUntil.After(latest) {
						latest = *snap.TempUnschedulableUntil
					}
				}
				if len(reasons) == 0 && strings.TrimSpace(snap.ErrorMessage) != "" {
					reasons = append(reasons, strings.TrimSpace(snap.ErrorMessage))
				}
				if len(reasons) == 0 {
					reasons = append(reasons, "宿主标记当前不可调度")
				}
				meta.StatusMessage = truncate(strings.Join(reasons, "；"), 200)
				meta.RetryAfter = latest
			}
		}
	}
	if !raw.Schedulable && !disabled && !meta.Unavailable {
		meta.Unavailable = true
		meta.StatusMessage = "宿主标记当前不可调度"
	}
	return meta
}

func extraString(extra map[string]any, keys ...string) string {
	if len(extra) == 0 {
		return ""
	}
	for _, key := range keys {
		if val, ok := extra[key]; ok {
			if s, ok := val.(string); ok && strings.TrimSpace(s) != "" {
				return strings.TrimSpace(s)
			}
		}
	}
	return ""
}

func extraBool(extra map[string]any, key string) bool {
	if len(extra) == 0 {
		return false
	}
	switch val := extra[key].(type) {
	case bool:
		return val
	case string:
		b, _ := strconv.ParseBool(strings.TrimSpace(val))
		return b
	default:
		return false
	}
}

// extractJWTDisplayProfile 从短期 JWT 访问令牌的 payload 段读取非敏感展示声明（chatgpt_plan_type 与 email）。
// 仅用于界面标签展示，绝不校验签名或记录原始 Token。
func extractJWTDisplayProfile(token string) (planType, email string) {
	parts := strings.Split(strings.TrimSpace(token), ".")
	if len(parts) != 3 {
		return "", ""
	}
	payload, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(parts[1], "="))
	if err != nil {
		return "", ""
	}
	var claims struct {
		Email string `json:"email"`
		Auth  struct {
			PlanType string `json:"chatgpt_plan_type"`
		} `json:"https://api.openai.com/auth"`
		Profile struct {
			Email string `json:"email"`
		} `json:"https://api.openai.com/profile"`
	}
	if json.Unmarshal(payload, &claims) != nil {
		return "", ""
	}
	planType = strings.ToLower(strings.TrimSpace(claims.Auth.PlanType))
	email = strings.TrimSpace(claims.Profile.Email)
	if email == "" {
		email = strings.TrimSpace(claims.Email)
	}
	return planType, email
}

func (p *Plugin) listHostAccounts(ctx context.Context) ([]AccountMeta, error) {
	_, _, host := p.current()
	if host == nil {
		return nil, nil
	}
	listCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	rawList, err := host.Accounts().List(listCtx, "openai", "oauth")
	if err != nil {
		return nil, err
	}
	p.stateMu.Lock()
	profiles := make(map[string]AccountProfile, len(p.profiles))
	for k, v := range p.profiles {
		profiles[k] = v
	}
	p.stateMu.Unlock()

	now := time.Now()
	out := make([]AccountMeta, 0, len(rawList))
	for _, item := range rawList {
		if item.IsShadow {
			continue
		}
		idStr := strconv.FormatInt(item.ID, 10)
		out = append(out, mapHostAccount(item, profiles[idStr], now))
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Name == out[j].Name {
			return out[i].NumericID < out[j].NumericID
		}
		return out[i].Name < out[j].Name
	})
	return out, nil
}

func accountSupportsModel(catalog map[string][]string, accountID, model string) (known, supported bool) {
	models, ok := catalog[accountID]
	if !ok || len(models) == 0 {
		return false, false
	}
	base, _ := splitModelEffort(model, "")
	for _, candidate := range models {
		if candidate == model || candidate == base {
			return true, true
		}
	}
	return true, false
}
