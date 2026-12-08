package plugin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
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

	// 控制单次 Health status_json 中各类大字段的内联预算，并施加 3 MiB 硬上限，
	// 保证多账号大量历史记录下始终安全低于 gRPC 4 MiB 默认帧上限，避免宿主健康检查反复杀进程。
	statusPelicanHTMLBudget       = 900 * 1024
	statusCandyAnswerBudget       = 600 * 1024
	statusFingerprintDetailBudget = 450 * 1024
	statusSnapshotHardLimit       = 3 * 1024 * 1024

	kvHydrateConcurrency = 6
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
	Test             string `json:"test"`
	Model            string `json:"model"`
	Done             int    `json:"done"`
	Total            int    `json:"total"`
	Queued           bool   `json:"queued,omitempty"`
	Cancelling       bool   `json:"cancelling,omitempty"`
	doneAtomic       atomic.Int32
	queuedAtomic     atomic.Bool
	cancellingAtomic atomic.Bool
	cancel           context.CancelFunc
}

func (rp *RunProgress) DoneCount() int {
	return int(rp.doneAtomic.Load())
}

func (rp *RunProgress) IsQueued() bool {
	return rp.queuedAtomic.Load()
}

func (rp *RunProgress) SetQueued(v bool) {
	rp.queuedAtomic.Store(v)
}

func (rp *RunProgress) IsCancelling() bool {
	return rp.cancellingAtomic.Load()
}

func (rp *RunProgress) MarkCancelling() {
	rp.cancellingAtomic.Store(true)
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

type kvTarget struct {
	namespace string
	key       string
}

type kvOp struct {
	delete bool
	data   []byte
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

// marshalCappedSlice 序列化记录切片；若超出单键 256 KiB 上限，按最旧记录逐步裁剪直到符合护栏。
func marshalCappedSlice[T any](list []T, maxBytes int) ([]byte, bool) {
	for start := 0; start < len(list); start++ {
		data, err := json.Marshal(list[start:])
		if err != nil {
			return nil, false
		}
		if len(data) <= maxBytes {
			return data, true
		}
	}
	return nil, false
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

	if data, ok := marshalCappedSlice(snapshot, hostsvc.MaxValueBytes); ok {
		p.enqueueKVSet(kvNamespaceCandy, safeKVAccountKey("acct.", accountID), data)
	}
	p.scheduleSnapshotRebuild()
}

func (p *Plugin) appendCandyRecordAndAdvance(accountID string, rec CandyRecord, prog *RunProgress) {
	prog.doneAtomic.Add(1)
	p.appendCandyRecord(accountID, rec)
}

func (p *Plugin) advanceProgress(prog *RunProgress) {
	prog.doneAtomic.Add(1)
	p.scheduleSnapshotRebuild()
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

	if data, ok := marshalCappedSlice(snapshot, hostsvc.MaxValueBytes); ok {
		p.enqueueKVSet(kvNamespaceFingerprint, safeKVAccountKey("acct.", accountID), data)
	}
	p.scheduleSnapshotRebuild()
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

	if htmlCopy != "" && len(htmlCopy) <= pelicanMaxCode {
		p.enqueueKVSet(kvNamespacePelican, safeKVAccountKey("html."+accountID+".", recID), []byte(htmlCopy))
	}
	if data, ok := marshalCappedSlice(metas, hostsvc.MaxValueBytes); ok {
		p.enqueueKVSet(kvNamespacePelican, safeKVAccountKey("meta.", accountID), data)
	}
	for _, oldID := range evicted {
		p.enqueueKVDelete(kvNamespacePelican, safeKVAccountKey("html."+accountID+".", oldID))
	}
	p.scheduleSnapshotRebuild()
}

func (p *Plugin) appendPelicanRecordAndAdvance(accountID string, rec PelicanRecord, prog *RunProgress) {
	prog.doneAtomic.Add(1)
	p.appendPelicanRecord(accountID, rec)
}

func (p *Plugin) recordAccountProfile(accountID, planType, email string) {
	if accountID == "" || (planType == "" && email == "") {
		return
	}
	p.recordAccountProfilesBatch(map[string]AccountProfile{
		accountID: {PlanType: planType, Email: email},
	})
}

func (p *Plugin) recordAccountProfilesBatch(updates map[string]AccountProfile) {
	if len(updates) == 0 {
		return
	}
	p.stateMu.Lock()
	changed := false
	for accountID, upd := range updates {
		cur := p.profiles[accountID]
		itemChanged := false
		if upd.PlanType != "" && cur.PlanType != upd.PlanType {
			cur.PlanType = upd.PlanType
			itemChanged = true
		}
		if upd.Email != "" && cur.Email != upd.Email {
			cur.Email = upd.Email
			itemChanged = true
		}
		if itemChanged {
			p.profiles[accountID] = cur
			changed = true
		}
	}
	if !changed {
		p.stateMu.Unlock()
		return
	}
	for i := range p.cachedAccounts {
		if cur, ok := p.profiles[p.cachedAccounts[i].ID]; ok {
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
	p.scheduleSnapshotRebuild()
}

func (p *Plugin) persistAccountJSONAsync(namespace, key string, value any) {
	data, err := json.Marshal(value)
	if err != nil || len(data) > hostsvc.MaxValueBytes {
		return
	}
	p.enqueueKVSet(namespace, key, data)
}

func (p *Plugin) enqueueKVSet(namespace, key string, data []byte) {
	if len(data) > hostsvc.MaxValueBytes {
		return
	}
	p.kvMu.Lock()
	p.kvPending[kvTarget{namespace: namespace, key: key}] = kvOp{data: data}
	p.kvMu.Unlock()
	p.signalKVWriter()
}

func (p *Plugin) enqueueKVDelete(namespace, key string) {
	p.kvMu.Lock()
	p.kvPending[kvTarget{namespace: namespace, key: key}] = kvOp{delete: true}
	p.kvMu.Unlock()
	p.signalKVWriter()
}

func (p *Plugin) signalKVWriter() {
	select {
	case p.kvNotify <- struct{}{}:
	default:
	}
}

// runKVWriter 串行合并同类键的异步写入，既避免并发写覆盖新状态，也消除批量评测时的 goroutine 风暴。
func (p *Plugin) runKVWriter() {
	for {
		select {
		case <-p.runRootCtx.Done():
			return
		case <-p.kvNotify:
		}
		// 短暂合并窗口，将同一批高频更新（如多账号共享的 account_profiles / executed_actions）折叠为一次写入。
		timer := time.NewTimer(25 * time.Millisecond)
		select {
		case <-p.runRootCtx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		p.flushPendingKV()
	}
}

func (p *Plugin) flushPendingKV() {
	_, _, host := p.current()
	if host == nil {
		return
	}
	p.kvMu.Lock()
	if len(p.kvPending) == 0 {
		p.kvMu.Unlock()
		return
	}
	batch := p.kvPending
	p.kvPending = make(map[kvTarget]kvOp)
	p.kvMu.Unlock()

	for target, op := range batch {
		if p.runRootCtx.Err() != nil {
			return
		}
		ctx, cancel := context.WithTimeout(p.runRootCtx, 6*time.Second)
		var err error
		if op.delete {
			err = host.KV().Delete(ctx, target.namespace, target.key)
		} else {
			err = host.KV().Set(ctx, target.namespace, target.key, op.data, 0)
		}
		cancel()
		if err != nil {
			p.handleKVError(err)
		} else if !op.delete {
			p.markKVHealthy()
		}
	}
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

// loadMetaFromKV 快速加载轻量的元数据键（去重动作集、账号标签、模型目录），保证启动瞬间可用。
func (p *Plugin) loadMetaFromKV(ctx context.Context, client *hostsvc.Client) bool {
	if client == nil {
		return false
	}
	kv := client.KV()

	if raw, found, err := kv.Get(ctx, kvNamespaceMeta, kvKeyExecutedActions); err != nil {
		if errors.Is(err, hostsvc.ErrUnavailable) {
			p.handleKVError(err)
			return false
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
				if existing, ok := p.profiles[k]; ok {
					if existing.PlanType == "" {
						existing.PlanType = v.PlanType
					}
					if existing.Email == "" {
						existing.Email = v.Email
					}
					p.profiles[k] = existing
				} else {
					p.profiles[k] = v
				}
			}
			for i := range p.cachedAccounts {
				if cur, ok := p.profiles[p.cachedAccounts[i].ID]; ok {
					if p.cachedAccounts[i].PlanType == "" && cur.PlanType != "" {
						p.cachedAccounts[i].PlanType = cur.PlanType
					}
					if p.cachedAccounts[i].Email == "" && cur.Email != "" {
						p.cachedAccounts[i].Email = cur.Email
					}
				}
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
			if len(savedCatalog.Models) > 0 && len(p.discoveredModels) == 0 {
				p.discoveredModels = savedCatalog.Models
			}
			for k, v := range savedCatalog.AccountModels {
				if _, exists := p.accountModels[k]; !exists {
					p.accountModels[k] = v
				}
			}
			p.stateMu.Unlock()
		}
	}
	return true
}

// loadHistoryFromKV 并发有界水合三类评测历史记录；鹈鹕 HTML 按最新时间优先并在预算内加载，避免冷启动串行拖慢。
func (p *Plugin) loadHistoryFromKV(ctx context.Context, client *hostsvc.Client) {
	if client == nil {
		return
	}
	kv := client.KV()
	sem := make(chan struct{}, kvHydrateConcurrency)

	runBounded := func(keys []string, fn func(key string)) {
		if len(keys) == 0 {
			return
		}
		var wg sync.WaitGroup
		for _, key := range keys {
			if ctx.Err() != nil {
				break
			}
			k := key
			wg.Add(1)
			go func() {
				defer wg.Done()
				select {
				case sem <- struct{}{}:
				case <-ctx.Done():
					return
				}
				defer func() { <-sem }()
				fn(k)
			}()
		}
		wg.Wait()
	}

	if keys, err := kv.List(ctx, kvNamespaceCandy, "acct.", 500); err == nil {
		runBounded(keys, func(key string) {
			accountID := strings.TrimPrefix(key, "acct.")
			if raw, found, err := kv.Get(ctx, kvNamespaceCandy, key); err == nil && found {
				var list []CandyRecord
				if json.Unmarshal(raw, &list) == nil && len(list) > 0 {
					trimmed := list[max(0, len(list)-historyLimit):]
					p.stateMu.Lock()
					if len(p.candies[accountID]) == 0 {
						p.candies[accountID] = trimmed
					}
					p.stateMu.Unlock()
				}
			}
		})
	}

	if keys, err := kv.List(ctx, kvNamespaceFingerprint, "acct.", 500); err == nil {
		runBounded(keys, func(key string) {
			accountID := strings.TrimPrefix(key, "acct.")
			if raw, found, err := kv.Get(ctx, kvNamespaceFingerprint, key); err == nil && found {
				var list []FingerprintRecord
				if json.Unmarshal(raw, &list) == nil && len(list) > 0 {
					trimmed := list[max(0, len(list)-historyLimit):]
					p.stateMu.Lock()
					if len(p.fingerprints[accountID]) == 0 {
						p.fingerprints[accountID] = trimmed
					}
					p.stateMu.Unlock()
				}
			}
		})
	}

	if keys, err := kv.List(ctx, kvNamespacePelican, "meta.", 500); err == nil && len(keys) > 0 {
		type htmlJob struct {
			accountID string
			recID     string
			at        time.Time
		}
		var (
			metaMu   sync.Mutex
			pelMetas = make(map[string][]PelicanRecord, len(keys))
			htmlJobs []htmlJob
		)
		runBounded(keys, func(key string) {
			accountID := strings.TrimPrefix(key, "meta.")
			raw, found, err := kv.Get(ctx, kvNamespacePelican, key)
			if err != nil || !found {
				return
			}
			var list []PelicanRecord
			if json.Unmarshal(raw, &list) != nil || len(list) == 0 {
				return
			}
			list = list[max(0, len(list)-historyLimit):]
			metaMu.Lock()
			pelMetas[accountID] = list
			for _, item := range list {
				if item.HasHTML && item.HTML == "" {
					htmlJobs = append(htmlJobs, htmlJob{accountID: accountID, recID: item.ID, at: item.Time})
				}
			}
			metaMu.Unlock()
		})

		// 按最新时间倒序，仅水合预计能展示的最新一批鹈鹕 HTML，避免数百条老旧大 HTML 拖垮重启。
		slices.SortFunc(htmlJobs, func(a, b htmlJob) int { return b.at.Compare(a.at) })
		const maxStartupPelicanHTML = 48
		if len(htmlJobs) > maxStartupPelicanHTML {
			htmlJobs = htmlJobs[:maxStartupPelicanHTML]
		}
		var (
			htmlMu    sync.Mutex
			loaded    = make(map[string]string, len(htmlJobs))
			totalSize atomic.Int64
		)
		var wg sync.WaitGroup
		for _, job := range htmlJobs {
			if ctx.Err() != nil || totalSize.Load() > statusPelicanHTMLBudget*2 {
				break
			}
			j := job
			wg.Add(1)
			go func() {
				defer wg.Done()
				select {
				case sem <- struct{}{}:
				case <-ctx.Done():
					return
				}
				defer func() { <-sem }()
				if totalSize.Load() > statusPelicanHTMLBudget*2 {
					return
				}
				htmlKey := safeKVAccountKey("html."+j.accountID+".", j.recID)
				if htmlRaw, ok, herr := kv.Get(ctx, kvNamespacePelican, htmlKey); herr == nil && ok {
					totalSize.Add(int64(len(htmlRaw)))
					htmlMu.Lock()
					loaded[j.accountID+":"+j.recID] = string(htmlRaw)
					htmlMu.Unlock()
				}
			}()
		}
		wg.Wait()

		p.stateMu.Lock()
		for accountID, list := range pelMetas {
			if len(p.pelicans[accountID]) > 0 {
				continue
			}
			for i := range list {
				if h, ok := loaded[accountID+":"+list[i].ID]; ok {
					list[i].HTML = h
				}
			}
			p.pelicans[accountID] = list
		}
		p.stateMu.Unlock()
	}
}

func (p *Plugin) clearRecordsAction(targetTest string) ActionResult {
	var namespaces []string
	p.stateMu.Lock()
	switch targetTest {
	case "candy":
		p.candies = make(map[string][]CandyRecord)
		namespaces = []string{kvNamespaceCandy}
	case "fingerprint":
		p.fingerprints = make(map[string][]FingerprintRecord)
		namespaces = []string{kvNamespaceFingerprint}
	case "pelican":
		p.pelicans = make(map[string][]PelicanRecord)
		namespaces = []string{kvNamespacePelican}
	case "all":
		p.candies = make(map[string][]CandyRecord)
		p.fingerprints = make(map[string][]FingerprintRecord)
		p.pelicans = make(map[string][]PelicanRecord)
		namespaces = []string{kvNamespaceCandy, kvNamespaceFingerprint, kvNamespacePelican}
	}
	p.stateMu.Unlock()

	// 取消待落盘队列中对应命名空间的未刷盘写入，避免刚清空又被延迟队列写回。
	p.kvMu.Lock()
	for target := range p.kvPending {
		if slices.Contains(namespaces, target.namespace) {
			delete(p.kvPending, target)
		}
	}
	p.kvMu.Unlock()

	go func() {
		_, _, host := p.current()
		if host == nil {
			return
		}
		ctx, cancel := context.WithTimeout(p.runRootCtx, 12*time.Second)
		defer cancel()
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
