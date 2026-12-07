package plugin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/feeeei/sub2api-plugin-framework/sdk/hostsvc"
)

const (
	historyLimit = 20

	kvNamespaceCandy       = "candy"
	kvNamespaceFingerprint = "fingerprint"
	kvNamespacePelican     = "pelican"
	kvNamespaceMeta        = "meta"

	kvKeyExecutedActions = "executed_actions"
	kvKeyAccountProfiles = "account_profiles"
	kvKeyModelCatalog    = "model_catalog"

	// statusPelicanHTMLBudget 限制单次 Health status_json 中内联的鹈鹕 HTML 总字节（1.4 MiB），
	// 保证在多账号大量历史记录下仍远低于 gRPC 4 MiB 默认帧上限。
	statusPelicanHTMLBudget = 1400 * 1024
)

// BaseRecord 是三类评测记录共享的头部元数据。
type BaseRecord struct {
	ID         string    `json:"id"`
	Time       time.Time `json:"time"`
	Model      string    `json:"model"`
	Status     string    `json:"status"`
	Error      string    `json:"error,omitempty"`
	DurationMS int64     `json:"duration_ms"`
	Usage
}

func newBaseRecord(model string, at time.Time) BaseRecord {
	return BaseRecord{
		ID:    fmt.Sprintf("%d", at.UnixNano()),
		Time:  at.UTC(),
		Model: model,
	}
}

func newSkippedRecord(model string) BaseRecord {
	rec := newBaseRecord(model, time.Now())
	rec.Status = "skipped"
	rec.Error = "已跳过：此账号模型清单不包含所选模型"
	return rec
}

// RunProgress 追踪单个账号正在执行的评测进度。
type RunProgress struct {
	Test       string `json:"test"`
	Model      string `json:"model"`
	Done       int    `json:"done"`
	Total      int    `json:"total"`
	Cancelling bool   `json:"cancelling,omitempty"`
	doneAtomic atomic.Int32
	cancel     context.CancelFunc
}

func (rp *RunProgress) DoneCount() int {
	return int(rp.doneAtomic.Load())
}

// ActionResult 反馈最近一次前端指令的执行摘要。
type ActionResult struct {
	ID        string `json:"id"`
	Type      string `json:"type"`
	OK        bool   `json:"ok"`
	Message   string `json:"message"`
	Started   int    `json:"started,omitempty"`
	Busy      int    `json:"busy,omitempty"`
	Skipped   int    `json:"skipped,omitempty"`
	Unchecked int    `json:"unchecked,omitempty"`
	UpdatedAt int64  `json:"updated_at_ms"`
}

func truncate(text string, limit int) string {
	runes := []rune(strings.TrimSpace(text))
	if len(runes) <= limit {
		return string(runes)
	}
	return string(runes[:limit]) + "…"
}

func safeKVAccountKey(prefix, accountID string) string {
	var b strings.Builder
	b.WriteString(prefix)
	for _, r := range accountID {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '_' || r == '-' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	out := b.String()
	if len(out) > hostsvc.MaxKeyLen {
		out = out[:hostsvc.MaxKeyLen]
	}
	return out
}

func (p *Plugin) appendCandyRecord(accountID string, rec CandyRecord) {
	p.stateMu.Lock()
	list := append(p.candies[accountID], rec)
	if len(list) > historyLimit {
		list = append([]CandyRecord(nil), list[len(list)-historyLimit:]...)
	}
	p.candies[accountID] = list
	snapshot := append([]CandyRecord(nil), list...)
	p.stateMu.Unlock()

	p.persistAccountJSONAsync(kvNamespaceCandy, safeKVAccountKey("acct.", accountID), snapshot)
	p.rebuildStatusSnapshot()
}

func (p *Plugin) appendCandyRecordAndAdvance(accountID string, rec CandyRecord, prog *RunProgress) {
	prog.doneAtomic.Add(1)
	p.appendCandyRecord(accountID, rec)
}

func (p *Plugin) advanceProgress(prog *RunProgress) {
	prog.doneAtomic.Add(1)
	p.rebuildStatusSnapshot()
}

func (p *Plugin) appendFingerprintRecord(accountID string, rec FingerprintRecord) {
	p.stateMu.Lock()
	list := append(p.fingerprints[accountID], rec)
	if len(list) > historyLimit {
		list = append([]FingerprintRecord(nil), list[len(list)-historyLimit:]...)
	}
	p.fingerprints[accountID] = list
	snapshot := append([]FingerprintRecord(nil), list...)
	p.stateMu.Unlock()

	p.persistAccountJSONAsync(kvNamespaceFingerprint, safeKVAccountKey("acct.", accountID), snapshot)
	p.rebuildStatusSnapshot()
}

func (p *Plugin) appendPelicanRecord(accountID string, rec PelicanRecord) {
	var evicted []string
	p.stateMu.Lock()
	list := append(p.pelicans[accountID], rec)
	if len(list) > historyLimit {
		for _, old := range list[:len(list)-historyLimit] {
			if old.HTML != "" || old.HasHTML {
				evicted = append(evicted, old.ID)
			}
		}
		list = append([]PelicanRecord(nil), list[len(list)-historyLimit:]...)
	}
	p.pelicans[accountID] = list
	metas := make([]PelicanRecord, len(list))
	for i, item := range list {
		metas[i] = item.withoutHTML()
	}
	htmlCopy := rec.HTML
	recID := rec.ID
	p.stateMu.Unlock()

	go func() {
		_, _, host := p.current()
		if host == nil {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		if htmlCopy != "" && len(htmlCopy) <= pelicanMaxCode {
			htmlKey := safeKVAccountKey("html."+accountID+".", recID)
			if err := host.KV().Set(ctx, kvNamespacePelican, htmlKey, []byte(htmlCopy), 0); err != nil {
				p.handleKVError(err)
			}
		}
		if data, err := json.Marshal(metas); err == nil && len(data) <= hostsvc.MaxValueBytes {
			if err := host.KV().Set(ctx, kvNamespacePelican, safeKVAccountKey("meta.", accountID), data, 0); err != nil {
				p.handleKVError(err)
			}
		}
		for _, oldID := range evicted {
			_ = host.KV().Delete(ctx, kvNamespacePelican, safeKVAccountKey("html."+accountID+".", oldID))
		}
	}()
	p.rebuildStatusSnapshot()
}

func (p *Plugin) appendPelicanRecordAndAdvance(accountID string, rec PelicanRecord, prog *RunProgress) {
	prog.doneAtomic.Add(1)
	p.appendPelicanRecord(accountID, rec)
}

func (p *Plugin) recordAccountProfile(accountID, planType, email string) {
	p.stateMu.Lock()
	cur := p.profiles[accountID]
	changed := false
	if planType != "" && cur.PlanType != planType {
		cur.PlanType = planType
		changed = true
	}
	if email != "" && cur.Email != email {
		cur.Email = email
		changed = true
	}
	if !changed {
		p.stateMu.Unlock()
		return
	}
	p.profiles[accountID] = cur
	for i := range p.cachedAccounts {
		if p.cachedAccounts[i].ID == accountID {
			if p.cachedAccounts[i].PlanType == "" && cur.PlanType != "" {
				p.cachedAccounts[i].PlanType = cur.PlanType
			}
			if p.cachedAccounts[i].Email == "" && cur.Email != "" {
				p.cachedAccounts[i].Email = cur.Email
			}
		}
	}
	snapshot := make(map[string]AccountProfile, len(p.profiles))
	for k, v := range p.profiles {
		snapshot[k] = v
	}
	p.stateMu.Unlock()

	p.persistAccountJSONAsync(kvNamespaceMeta, kvKeyAccountProfiles, snapshot)
	p.rebuildStatusSnapshot()
}

func (p *Plugin) persistAccountJSONAsync(namespace, key string, value any) {
	data, err := json.Marshal(value)
	if err != nil {
		return
	}
	// 若超出单键 256 KiB 护栏，按最旧记录裁剪后再尝试序列化。
	if len(data) > hostsvc.MaxValueBytes {
		return
	}
	go func() {
		_, _, host := p.current()
		if host == nil {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		defer cancel()
		if err := host.KV().Set(ctx, namespace, key, data, 0); err != nil {
			p.handleKVError(err)
		} else {
			p.markKVHealthy()
		}
	}()
}

func (p *Plugin) handleKVError(err error) {
	if err == nil {
		return
	}
	p.stateMu.Lock()
	if errors.Is(err, hostsvc.ErrUnavailable) {
		p.kvAvailable = false
		p.storageError = ""
	} else {
		p.storageError = "持久化记录写入异常：" + truncate(err.Error(), 180)
	}
	p.stateMu.Unlock()
}

func (p *Plugin) markKVHealthy() {
	p.stateMu.Lock()
	p.kvAvailable = true
	p.storageError = ""
	p.stateMu.Unlock()
}

// loadStateFromKV 在收到宿主 HostServices 客户端后加载持久化的评测记录与历史幂等动作集。
func (p *Plugin) loadStateFromKV(ctx context.Context, client *hostsvc.Client) {
	if client == nil {
		return
	}
	kv := client.KV()

	if raw, found, err := kv.Get(ctx, kvNamespaceMeta, kvKeyExecutedActions); err != nil {
		if errors.Is(err, hostsvc.ErrUnavailable) {
			p.handleKVError(err)
			return
		}
	} else {
		p.markKVHealthy()
		if found {
			var ids []string
			if json.Unmarshal(raw, &ids) == nil {
				p.stateMu.Lock()
				for _, id := range ids {
					p.rememberActionIDLocked(id)
				}
				p.stateMu.Unlock()
			}
		}
	}

	if raw, found, err := kv.Get(ctx, kvNamespaceMeta, kvKeyAccountProfiles); err == nil && found {
		var profiles map[string]AccountProfile
		if json.Unmarshal(raw, &profiles) == nil {
			p.stateMu.Lock()
			for k, v := range profiles {
				p.profiles[k] = v
			}
			p.stateMu.Unlock()
		}
	}

	if raw, found, err := kv.Get(ctx, kvNamespaceMeta, kvKeyModelCatalog); err == nil && found {
		var savedCatalog struct {
			Models        []string            `json:"models"`
			AccountModels map[string][]string `json:"account_models"`
		}
		if json.Unmarshal(raw, &savedCatalog) == nil {
			p.stateMu.Lock()
			if len(savedCatalog.Models) > 0 {
				p.discoveredModels = savedCatalog.Models
			}
			for k, v := range savedCatalog.AccountModels {
				p.accountModels[k] = v
			}
			p.stateMu.Unlock()
		}
	}

	if keys, err := kv.List(ctx, kvNamespaceCandy, "acct.", 500); err == nil {
		for _, key := range keys {
			accountID := strings.TrimPrefix(key, "acct.")
			if raw, found, err := kv.Get(ctx, kvNamespaceCandy, key); err == nil && found {
				var list []CandyRecord
				if json.Unmarshal(raw, &list) == nil && len(list) > 0 {
					p.stateMu.Lock()
					if len(p.candies[accountID]) == 0 {
						p.candies[accountID] = list[max(0, len(list)-historyLimit):]
					}
					p.stateMu.Unlock()
				}
			}
		}
	}

	if keys, err := kv.List(ctx, kvNamespaceFingerprint, "acct.", 500); err == nil {
		for _, key := range keys {
			accountID := strings.TrimPrefix(key, "acct.")
			if raw, found, err := kv.Get(ctx, kvNamespaceFingerprint, key); err == nil && found {
				var list []FingerprintRecord
				if json.Unmarshal(raw, &list) == nil && len(list) > 0 {
					p.stateMu.Lock()
					if len(p.fingerprints[accountID]) == 0 {
						p.fingerprints[accountID] = list[max(0, len(list)-historyLimit):]
					}
					p.stateMu.Unlock()
				}
			}
		}
	}

	if keys, err := kv.List(ctx, kvNamespacePelican, "meta.", 500); err == nil {
		for _, key := range keys {
			accountID := strings.TrimPrefix(key, "meta.")
			raw, found, err := kv.Get(ctx, kvNamespacePelican, key)
			if err != nil || !found {
				continue
			}
			var list []PelicanRecord
			if json.Unmarshal(raw, &list) != nil || len(list) == 0 {
				continue
			}
			list = list[max(0, len(list)-historyLimit):]
			for i := range list {
				if list[i].HasHTML && list[i].HTML == "" {
					htmlKey := safeKVAccountKey("html."+accountID+".", list[i].ID)
					if htmlRaw, ok, herr := kv.Get(ctx, kvNamespacePelican, htmlKey); herr == nil && ok {
						list[i].HTML = string(htmlRaw)
					}
				}
			}
			p.stateMu.Lock()
			if len(p.pelicans[accountID]) == 0 {
				p.pelicans[accountID] = list
			}
			p.stateMu.Unlock()
		}
	}
}

func (p *Plugin) clearRecordsAction(targetTest string) ActionResult {
	p.stateMu.Lock()
	switch targetTest {
	case "candy":
		p.candies = make(map[string][]CandyRecord)
	case "fingerprint":
		p.fingerprints = make(map[string][]FingerprintRecord)
	case "pelican":
		p.pelicans = make(map[string][]PelicanRecord)
	case "all":
		p.candies = make(map[string][]CandyRecord)
		p.fingerprints = make(map[string][]FingerprintRecord)
		p.pelicans = make(map[string][]PelicanRecord)
	}
	p.stateMu.Unlock()

	go func() {
		_, _, host := p.current()
		if host == nil {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		defer cancel()
		namespaces := []string{}
		switch targetTest {
		case "candy":
			namespaces = []string{kvNamespaceCandy}
		case "fingerprint":
			namespaces = []string{kvNamespaceFingerprint}
		case "pelican":
			namespaces = []string{kvNamespacePelican}
		case "all":
			namespaces = []string{kvNamespaceCandy, kvNamespaceFingerprint, kvNamespacePelican}
		}
		for _, ns := range namespaces {
			if keys, err := host.KV().List(ctx, ns, "", 1000); err == nil {
				for _, k := range keys {
					_ = host.KV().Delete(ctx, ns, k)
				}
			}
		}
	}()

	label := map[string]string{
		"candy":       "糖果题",
		"fingerprint": "指纹检测",
		"pelican":     "画鹈鹕",
		"all":         "全部",
	}[targetTest]
	return ActionResult{
		OK:        true,
		Message:   fmt.Sprintf("已清空%s测试记录", label),
		UpdatedAt: time.Now().UnixMilli(),
	}
}

func (p *Plugin) rememberActionIDLocked(id string) {
	if id == "" || slices.Contains(p.executedActionOrder, id) {
		return
	}
	p.executedActions[id] = struct{}{}
	p.executedActionOrder = append(p.executedActionOrder, id)
	if len(p.executedActionOrder) > 256 {
		evict := p.executedActionOrder[0]
		p.executedActionOrder = p.executedActionOrder[1:]
		delete(p.executedActions, evict)
	}
}
