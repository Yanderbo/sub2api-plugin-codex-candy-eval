package plugin

import (
	"cmp"
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/feeeei/sub2api-plugin-framework/sdk"
	"github.com/feeeei/sub2api-plugin-framework/sdk/hostsvc"
	"github.com/feeeei/sub2api-plugin-framework/sdk/transport"
	"github.com/sub2api-plugins/sub2api-plugin-codex-candy-eval/internal/fingerprint"
)

const (
	actionFreshnessWindow = 3 * time.Minute

	// 全局评测并发上限：避免批量「测试全部」时同时打爆宿主账号凭据解析、代理连接池或上游限流。
	evalGlobalConcurrency = 6

	// 账号目录轻量同步与上游模型探测的频率/上限控制（参考 CPA catalog 5 分钟缓存策略）。
	accountSyncInterval     = 12 * time.Second
	modelProbeCacheTTL      = 5 * time.Minute
	modelProbeFailBackoff   = 60 * time.Second
	autoProbeMaxAccounts    = 3
	manualProbeMaxAccounts  = 12
	manualProbeConcurrency  = 6
	manualProbeTotalTimeout = 20 * time.Second

	snapshotCoalesceWindow = 50 * time.Millisecond
)

// AccountView 是向前端 UI 暴露的单个账号完整状态（含运行进度与三类评测历史记录）。
type AccountView struct {
	AccountMeta
	Running      *RunProgress        `json:"running,omitempty"`
	Candies      []CandyRecord       `json:"candies"`
	Fingerprints []FingerprintRecord `json:"fingerprints"`
	Pelicans     []PelicanRecord     `json:"pelicans"`
}

// Plugin 实现 Sub2API 插件接口（出站传输 + 配置管理 + 健康快照 + 宿主服务联动 + Codex 降智评测套件）。
type Plugin struct {
	info      sdk.Info
	startedAt time.Time

	mu   sync.RWMutex
	cfg  *Config
	pool *transport.Pool
	host *hostsvc.Client

	requests atomic.Int64
	failures atomic.Int64

	evalSlots chan struct{}
	fpSlots   chan struct{}

	runRootCtx    context.Context
	runRootCancel context.CancelFunc

	metaReady     chan struct{}
	metaReadyOnce sync.Once

	snapshotNotify chan struct{}
	kvMu           sync.Mutex
	kvPending      map[kvTarget]kvOp
	kvNotify       chan struct{}

	stateMu             sync.Mutex
	hasAppliedConfig    bool
	cachedAccounts      []AccountMeta
	lastAccountsSyncAt  time.Time
	accountsError       string
	discoveredModels    []string
	accountModels       map[string][]string
	modelProbedAt       map[string]time.Time
	modelProbeFailedAt  map[string]time.Time
	profiles            map[string]AccountProfile
	running             map[string]*RunProgress
	candies             map[string][]CandyRecord
	fingerprints        map[string][]FingerprintRecord
	pelicans            map[string][]PelicanRecord
	executedActions     map[string]struct{}
	executedActionOrder []string
	lastActionResult    *ActionResult
	kvAvailable         bool
	storageError        string
	refreshingState     bool

	statusSnapshot atomic.Value // []byte
	accountSyncing atomic.Bool
	modelProbing   atomic.Bool
	bgStarted      atomic.Bool
}

// New 创建插件实例。
func New(info sdk.Info) *Plugin {
	rootCtx, rootCancel := context.WithCancel(context.Background())
	p := &Plugin{
		info:               info,
		startedAt:          time.Now(),
		evalSlots:          make(chan struct{}, evalGlobalConcurrency),
		fpSlots:            make(chan struct{}, fingerprintGlobalConcurrency),
		runRootCtx:         rootCtx,
		runRootCancel:      rootCancel,
		metaReady:          make(chan struct{}),
		snapshotNotify:     make(chan struct{}, 1),
		kvPending:          make(map[kvTarget]kvOp),
		kvNotify:           make(chan struct{}, 1),
		accountModels:      make(map[string][]string),
		modelProbedAt:      make(map[string]time.Time),
		modelProbeFailedAt: make(map[string]time.Time),
		profiles:           make(map[string]AccountProfile),
		running:            make(map[string]*RunProgress),
		candies:            make(map[string][]CandyRecord),
		fingerprints:       make(map[string][]FingerprintRecord),
		pelicans:           make(map[string][]PelicanRecord),
		executedActions:    make(map[string]struct{}),
	}
	p.rebuildStatusSnapshotNow()
	go p.runSnapshotBuilder()
	go p.runKVWriter()
	return p
}

// Info 返回与 manifest.source.json 完全一致的插件身份。
func (p *Plugin) Info() sdk.Info { return p.info }

// Close 停止后台巡检协程并释放连接池（主要供单元测试清理）。
func (p *Plugin) Close() {
	if p.runRootCancel != nil {
		p.runRootCancel()
	}
	p.mu.Lock()
	oldPool := p.pool
	p.pool = nil
	p.mu.Unlock()
	if oldPool != nil {
		oldPool.Close()
	}
}

func (p *Plugin) markMetaReady() {
	p.metaReadyOnce.Do(func() {
		close(p.metaReady)
	})
}

func (p *Plugin) isMetaReady() bool {
	select {
	case <-p.metaReady:
		return true
	default:
		return false
	}
}

// ValidateConfig 严格校验并规范化配置 JSON。
func (p *Plugin) ValidateConfig(_ context.Context, raw []byte) ([]byte, error) {
	return Codec.Normalize(raw)
}

// ApplyConfig 原子应用传输配置，并以非阻塞方式分派新的幂等前端操作指令（确保毫秒级返回，不阻塞宿主 operationMu）。
func (p *Plugin) ApplyConfig(_ context.Context, raw []byte) error {
	cfg, err := Codec.Decode(raw)
	if err != nil {
		return err
	}

	p.mu.Lock()
	needNewPool := p.pool == nil || !sameTransportSettings(p.cfg, &cfg)
	var oldPool *transport.Pool
	if needNewPool {
		oldPool = p.pool
		p.pool = newPool(cfg)
	}
	p.cfg = &cfg
	p.mu.Unlock()

	if oldPool != nil {
		oldPool.Close()
	}

	p.stateMu.Lock()
	isFirstApply := !p.hasAppliedConfig
	p.hasAppliedConfig = true
	needInitialProbe := isFirstApply && len(p.discoveredModels) == 0 && len(p.cachedAccounts) > 0
	p.stateMu.Unlock()

	if cfg.Action != nil && cfg.Action.ID != "" {
		actionCopy := *cfg.Action
		actionCopy.AccountIDs = append([]string(nil), cfg.Action.AccountIDs...)
		p.handleActionCommand(&actionCopy, isFirstApply)
	} else {
		p.scheduleSnapshotRebuild()
	}
	if needInitialProbe {
		go p.probeAccountModels(false)
	}
	return nil
}

func sameTransportSettings(a, b *Config) bool {
	if a == nil || b == nil {
		return false
	}
	return a.ProxyOverride == b.ProxyOverride &&
		a.DialTimeoutSeconds == b.DialTimeoutSeconds &&
		a.ResponseHeaderTimeoutSeconds == b.ResponseHeaderTimeoutSeconds &&
		a.IdleConnTimeoutSeconds == b.IdleConnTimeoutSeconds &&
		a.MaxIdleConnsPerHost == b.MaxIdleConnsPerHost &&
		a.InsecureSkipVerify == b.InsecureSkipVerify
}

func newPool(cfg Config) *transport.Pool {
	return transport.NewPool(transport.PoolOptions{
		DialTimeout:           time.Duration(cfg.DialTimeoutSeconds) * time.Second,
		ResponseHeaderTimeout: time.Duration(cfg.ResponseHeaderTimeoutSeconds) * time.Second,
		IdleConnTimeout:       time.Duration(cfg.IdleConnTimeoutSeconds) * time.Second,
		MaxIdleConnsPerHost:   cfg.MaxIdleConnsPerHost,
		TLSClientConfig: &tls.Config{
			MinVersion:         tls.VersionTLS12,
			InsecureSkipVerify: cfg.InsecureSkipVerify, //nolint:gosec // 仅在管理员显式启用调试时生效
		},
	})
}

func (p *Plugin) current() (*Config, *transport.Pool, *hostsvc.Client) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.cfg, p.pool, p.host
}

// RoundTrip 履行宿主 OpenAI OAuth 出站传输职责，确保启用本插件时网关常规流量无损转发。
func (p *Plugin) RoundTrip(req *http.Request, meta *sdk.RequestMeta) (*http.Response, error) {
	cfg, pool, _ := p.current()
	if cfg == nil || pool == nil {
		return nil, transport.NotSent(transport.CodeNotConfigured, "插件配置尚未应用")
	}
	proxy := meta.ProxyURL
	if cfg.ProxyOverride != "" {
		proxy = cfg.ProxyOverride
	}
	for key, value := range cfg.ExtraHeaders {
		if _, exists := req.Header[key]; !exists {
			req.Header.Set(key, value)
		}
	}
	p.requests.Add(1)
	resp, err := pool.RoundTrip(req, proxy)
	if err != nil {
		p.failures.Add(1)
	}
	return resp, err
}

// TestConfig 测试插件出站连通性并返回摘要。
func (p *Plugin) TestConfig(ctx context.Context, raw []byte) (*sdk.TestResult, error) {
	cfg, err := Codec.Decode(raw)
	if err != nil {
		return nil, err
	}
	pool := newPool(cfg)
	defer pool.Close()

	reqCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, cfg.TestURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "")
	started := time.Now()
	resp, err := pool.RoundTrip(req, cfg.ProxyOverride)
	latency := time.Since(started)
	if err != nil {
		return &sdk.TestResult{
			Success: false,
			Message: "连接失败: " + transport.SanitizeMessage(err.Error()),
			Latency: latency,
		}, nil
	}
	defer func() { _ = resp.Body.Close() }()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64*1024))

	status, _ := json.Marshal(map[string]any{
		"status_code": resp.StatusCode,
		"proto":       resp.Proto,
		"latency_ms":  latency.Milliseconds(),
		"proxy":       redactProxy(cfg.ProxyOverride),
		"test_url":    cfg.TestURL,
	})
	return &sdk.TestResult{
		Success:    true,
		Message:    fmt.Sprintf("%s → HTTP %d (%s)", cfg.TestURL, resp.StatusCode, latency.Round(time.Millisecond)),
		Latency:    latency,
		StatusJSON: status,
	}, nil
}

// Health 无锁返回预构建的只读状态 JSON，满足宿主每秒健康巡检与前端轮询的零副作用与微秒级返回要求。
func (p *Plugin) Health(context.Context) sdk.Health {
	raw, _ := p.statusSnapshot.Load().([]byte)
	if len(raw) == 0 {
		p.rebuildStatusSnapshotNow()
		raw, _ = p.statusSnapshot.Load().([]byte)
	}
	return sdk.Health{
		Healthy:    true,
		Message:    "ok",
		StatusJSON: raw,
	}
}

// SetHostServices 接收宿主反向服务（KV 与账号目录）：先并发拉取账号列表与元数据确保界面秒开，再异步水合历史记录并启动后台同步。
func (p *Plugin) SetHostServices(client *hostsvc.Client) {
	p.mu.Lock()
	p.host = client
	p.mu.Unlock()
	p.scheduleSnapshotRebuild()

	go func() {
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			metaCtx, cancel := context.WithTimeout(p.runRootCtx, 4*time.Second)
			defer cancel()
			_ = client.KV().Set(metaCtx, "runtime", "last_init_unix", []byte(strconv.FormatInt(time.Now().Unix(), 10)), 0)
			p.loadMetaFromKV(metaCtx, client)
			p.markMetaReady()
		}()
		go func() {
			defer wg.Done()
			p.syncAccountList()
		}()
		wg.Wait()
		p.scheduleSnapshotRebuild()

		go func() {
			histCtx, cancel := context.WithTimeout(p.runRootCtx, 15*time.Second)
			defer cancel()
			p.loadHistoryFromKV(histCtx, client)
			p.scheduleSnapshotRebuild()
		}()

		go p.probeAccountModels(false)

		if p.bgStarted.CompareAndSwap(false, true) {
			p.runBackgroundAccountSync()
		}
	}()
}

func (p *Plugin) runBackgroundAccountSync() {
	ticker := time.NewTicker(accountSyncInterval)
	defer ticker.Stop()
	for {
		select {
		case <-p.runRootCtx.Done():
			return
		case <-ticker.C:
			p.syncAccountList()
			p.stateMu.Lock()
			needInitialProbe := len(p.discoveredModels) == 0 && len(p.cachedAccounts) > 0
			p.stateMu.Unlock()
			if needInitialProbe {
				go p.probeAccountModels(false)
			}
		}
	}
}

func (p *Plugin) handleActionCommand(cmd *ActionCommand, isFirstApply bool) {
	if cmd == nil || cmd.ID == "" {
		return
	}

	// 冷启动首次 ApplyConfig 且宿主已注入但 KV 元数据尚未读完时，放到后台短暂等待去重表就绪再判定，
	// 既不阻塞 ApplyConfig 毫秒级返回，又避免重启窗口内重复执行数据库残留的旧指令。
	_, _, host := p.current()
	if isFirstApply && host != nil && !p.isMetaReady() {
		go func() {
			timer := time.NewTimer(2 * time.Second)
			select {
			case <-p.metaReady:
				timer.Stop()
			case <-timer.C:
			case <-p.runRootCtx.Done():
				timer.Stop()
				return
			}
			p.executeActionCommand(cmd, true)
		}()
		return
	}

	p.executeActionCommand(cmd, isFirstApply)
}

func (p *Plugin) executeActionCommand(cmd *ActionCommand, isFirstApply bool) {
	if cmd == nil || cmd.ID == "" {
		return
	}
	p.stateMu.Lock()
	if _, seen := p.executedActions[cmd.ID]; seen {
		p.stateMu.Unlock()
		p.scheduleSnapshotRebuild()
		return
	}
	p.rememberActionIDLocked(cmd.ID)
	actionHistory := append([]string(nil), p.executedActionOrder...)

	// 仅在进程冷启动首次应用数据库旧配置时按新鲜窗口拦截历史残留指令；
	// 运行期由前端实时发起的新指令只按唯一 ID 去重，彻底避免客户端与服务器时钟偏差导致操作被静默忽略。
	stale := false
	if isFirstApply && cmd.IssuedAtMS > 0 {
		issuedAt := time.UnixMilli(cmd.IssuedAtMS)
		if time.Since(issuedAt) > actionFreshnessWindow {
			stale = true
		}
	}
	p.stateMu.Unlock()

	p.persistAccountJSONAsync(kvNamespaceMeta, kvKeyExecutedActions, actionHistory)
	if stale {
		p.scheduleSnapshotRebuild()
		return
	}

	res := p.dispatchAction(cmd)
	p.setLastActionResult(cmd.ID, cmd.Type, res)
}

func (p *Plugin) setLastActionResult(id, actionType string, res ActionResult) {
	res.ID = id
	res.Type = actionType
	if res.UpdatedAt == 0 {
		res.UpdatedAt = time.Now().UnixMilli()
	}
	p.stateMu.Lock()
	p.lastActionResult = &res
	p.stateMu.Unlock()
	p.scheduleSnapshotRebuild()
}

func (p *Plugin) dispatchAction(cmd *ActionCommand) ActionResult {
	switch cmd.Type {
	case "run_candy":
		return p.startCandyAction(cmd)
	case "run_fingerprint":
		return p.startFingerprintAction(cmd)
	case "run_pelican":
		return p.startPelicanAction(cmd)
	case "cancel_runs":
		return p.cancelRunsAction(cmd)
	case "clear_records":
		return p.clearRecordsAction(cmd.TargetTest)
	case "refresh_accounts":
		p.stateMu.Lock()
		p.refreshingState = true
		p.stateMu.Unlock()
		go p.triggerManualRefresh(cmd.ID)
		return ActionResult{
			OK:      true,
			Message: "正在同步宿主账号列表并探测模型目录…",
		}
	default:
		return ActionResult{
			OK:      false,
			Message: "未知操作类型：" + cmd.Type,
		}
	}
}

func (p *Plugin) startAccountRuns(
	testName string,
	accountIDs []string,
	all bool,
	model string,
	totalSteps int,
	skipFn func(accountID string),
	runFn func(ctx context.Context, acct AccountMeta, prog *RunProgress),
) ActionResult {
	_, _, host := p.current()
	if host == nil {
		return ActionResult{
			OK:      false,
			Message: "宿主未提供 HostServices v2 账号目录，请确认 Sub2API 版本 ≥ 0.2.8 且插件处于已启用状态",
		}
	}

	p.stateMu.Lock()
	cached := append([]AccountMeta(nil), p.cachedAccounts...)
	catalogCopy := make(map[string][]string, len(p.accountModels))
	maps.Copy(catalogCopy, p.accountModels)
	p.stateMu.Unlock()

	// 绝大多数交互场景下 cachedAccounts 已由后台热缓存就绪：纯内存微秒级启动任务，绝不在 ApplyConfig 内做阻塞 gRPC 回查。
	if len(cached) > 0 {
		return p.startRunsWithAccounts(cached, catalogCopy, testName, accountIDs, all, model, totalSteps, skipFn, runFn)
	}

	// 冷启动瞬间账号尚未拉回时，在后台协程补拉后再启动，保持 ApplyConfig 立即返回。
	idsCopy := append([]string(nil), accountIDs...)
	go func() {
		accts, err := p.listHostAccounts(p.runRootCtx)
		if err != nil {
			p.stateMu.Lock()
			p.accountsError = truncate(err.Error(), 240)
			p.stateMu.Unlock()
			p.setLastActionResult(fmt.Sprintf("async-err-%d", time.Now().UnixNano()), "run_"+testName, ActionResult{
				OK:      false,
				Message: "读取宿主账号列表失败：" + truncate(err.Error(), 200),
			})
			return
		}
		p.stateMu.Lock()
		p.cachedAccounts = accts
		p.lastAccountsSyncAt = time.Now()
		p.accountsError = ""
		cat := make(map[string][]string, len(p.accountModels))
		maps.Copy(cat, p.accountModels)
		p.stateMu.Unlock()

		res := p.startRunsWithAccounts(accts, cat, testName, idsCopy, all, model, totalSteps, skipFn, runFn)
		p.setLastActionResult(fmt.Sprintf("async-run-%d", time.Now().UnixNano()), "run_"+testName, res)
	}()

	return ActionResult{
		OK:      true,
		Message: "正在同步账号目录并启动评测…",
	}
}

func (p *Plugin) startRunsWithAccounts(
	accts []AccountMeta,
	catalogCopy map[string][]string,
	testName string,
	accountIDs []string,
	all bool,
	model string,
	totalSteps int,
	skipFn func(accountID string),
	runFn func(ctx context.Context, acct AccountMeta, prog *RunProgress),
) ActionResult {
	wanted := make(map[string]bool, len(accountIDs))
	for _, id := range accountIDs {
		wanted[id] = true
	}
	var selected []AccountMeta
	for _, acct := range accts {
		if !acct.Disabled && !acct.Unavailable && (all || wanted[acct.ID]) {
			selected = append(selected, acct)
		}
	}
	if len(selected) == 0 {
		return ActionResult{
			OK:      false,
			Message: "没有可测试的可用账号（所选账号可能处于冷却/限流状态或已停用）",
		}
	}

	var res ActionResult
	res.OK = true
	var skippedIDs []string

	p.stateMu.Lock()
	for _, acct := range selected {
		if p.running[acct.ID] != nil {
			res.Busy++
			continue
		}
		if known, supported := accountSupportsModel(catalogCopy, acct.ID, model); known && !supported {
			skippedIDs = append(skippedIDs, acct.ID)
			res.Skipped++
			continue
		} else if !known {
			res.Unchecked++
		}

		res.Started++
		ctx, cancel := context.WithCancel(p.runRootCtx)
		prog := &RunProgress{
			Test:   testName,
			Model:  model,
			Total:  totalSteps,
			cancel: cancel,
		}
		prog.SetQueued(true)
		p.running[acct.ID] = prog
		accountCopy := acct
		go func() {
			defer func() {
				cancel()
				p.stateMu.Lock()
				delete(p.running, accountCopy.ID)
				p.stateMu.Unlock()
				p.scheduleSnapshotRebuild()
			}()

			// 通过全局评测并发槽位（默认 6）平滑限流：批量点击「测试全部」时先全部排队占位，避免瞬间打爆代理或宿主。
			select {
			case p.evalSlots <- struct{}{}:
			case <-ctx.Done():
				return
			}
			defer func() { <-p.evalSlots }()

			if testName != "fingerprint" {
				prog.SetQueued(false)
				p.scheduleSnapshotRebuild()
			}
			runFn(ctx, accountCopy, prog)
		}()
	}
	p.stateMu.Unlock()

	for _, sid := range skippedIDs {
		skipFn(sid)
	}
	p.scheduleSnapshotRebuild()

	var parts []string
	parts = append(parts, fmt.Sprintf("已为 %d 个账号启动测试", res.Started))
	if res.Started > evalGlobalConcurrency {
		parts = append(parts, fmt.Sprintf("并发上限 %d（其余排队执行）", evalGlobalConcurrency))
	}
	if res.Skipped > 0 {
		parts = append(parts, fmt.Sprintf("%d 个账号不支持所选模型已跳过", res.Skipped))
	}
	if res.Busy > 0 {
		parts = append(parts, fmt.Sprintf("%d 个账号正在测试中已跳过", res.Busy))
	}
	res.Message = strings.Join(parts, "；")
	return res
}

func (p *Plugin) cancelRunsAction(cmd *ActionCommand) ActionResult {
	wanted := make(map[string]bool, len(cmd.AccountIDs))
	for _, id := range cmd.AccountIDs {
		wanted[id] = true
	}
	cancelled := 0
	p.stateMu.Lock()
	for id, prog := range p.running {
		if cmd.All || wanted[id] {
			prog.MarkCancelling()
			if prog.cancel != nil {
				prog.cancel()
			}
			cancelled++
		}
	}
	p.stateMu.Unlock()
	p.scheduleSnapshotRebuild()
	return ActionResult{
		OK:      true,
		Message: fmt.Sprintf("已停止 %d 个账号的测试任务", cancelled),
	}
}

// syncAccountList 轻量同步宿主 OpenAI OAuth 账号列表（纯本地 gRPC 元数据查询，不触发上游网络探测）。
func (p *Plugin) syncAccountList() ([]AccountMeta, error) {
	if !p.accountSyncing.CompareAndSwap(false, true) {
		p.stateMu.Lock()
		accts := append([]AccountMeta(nil), p.cachedAccounts...)
		p.stateMu.Unlock()
		return accts, nil
	}
	defer p.accountSyncing.Store(false)

	_, _, host := p.current()
	if host == nil {
		return nil, nil
	}
	accts, err := p.listHostAccounts(p.runRootCtx)
	p.stateMu.Lock()
	if err != nil {
		p.accountsError = truncate(err.Error(), 240)
		p.stateMu.Unlock()
		p.scheduleSnapshotRebuild()
		return nil, err
	}
	p.cachedAccounts = accts
	p.lastAccountsSyncAt = time.Now()
	p.accountsError = ""
	p.stateMu.Unlock()
	p.scheduleSnapshotRebuild()
	return accts, nil
}

func (p *Plugin) triggerManualRefresh(actionID string) {
	accts, err := p.syncAccountList()
	if err != nil {
		p.stateMu.Lock()
		p.refreshingState = false
		p.stateMu.Unlock()
		p.setLastActionResult(actionID+"-done", "refresh_accounts", ActionResult{
			OK:      false,
			Message: "同步宿主账号失败：" + truncate(err.Error(), 180),
		})
		return
	}
	probed, discoveredCount := p.probeAccountModels(true)
	p.stateMu.Lock()
	p.refreshingState = false
	totalModels := len(p.discoveredModels)
	p.stateMu.Unlock()

	msg := fmt.Sprintf("已同步 %d 个账号", len(accts))
	if probed > 0 {
		msg += fmt.Sprintf("（探测 %d 个账号，模型目录共 %d 个）", probed, max(totalModels, discoveredCount))
	} else if totalModels > 0 {
		msg += fmt.Sprintf("（沿用近期缓存的模型目录，共 %d 个）", totalModels)
	}
	p.setLastActionResult(actionID+"-done", "refresh_accounts", ActionResult{
		OK:      true,
		Message: msg,
	})
}

// probeAccountModels 有界并发探测账号的上游 /backend-api/codex/models 清单与 JWT 套餐标签：
// 1. 先在锁内确定严格限量的待测候选集合，彻底消除 map 并发读写竞态与无限探测；
// 2. 遵循 5 分钟模型缓存与 60 秒失败退避，避免坏代理或海量账号拖垮刷新；
// 3. 绑定 20 秒总截止时间，确保后台探测必然在有限时间内收敛。
func (p *Plugin) probeAccountModels(force bool) (probedCount int, discoveredCount int) {
	if !p.modelProbing.CompareAndSwap(false, true) {
		return 0, 0
	}
	defer p.modelProbing.Store(false)

	cfg, pool, host := p.current()
	if host == nil || cfg == nil || pool == nil {
		return 0, 0
	}

	now := time.Now()
	p.stateMu.Lock()
	if !force && len(p.discoveredModels) > 0 {
		p.stateMu.Unlock()
		return 0, len(p.discoveredModels)
	}
	limit := autoProbeMaxAccounts
	if force {
		limit = manualProbeMaxAccounts
	}

	var priorityCandidates []AccountMeta
	var fallbackCandidates []AccountMeta
	for _, acct := range p.cachedAccounts {
		if acct.Disabled || acct.Unavailable {
			continue
		}
		if !force {
			if failAt, ok := p.modelProbeFailedAt[acct.ID]; ok && now.Sub(failAt) < modelProbeFailBackoff {
				continue
			}
		}
		probedAt, hasProbed := p.modelProbedAt[acct.ID]
		_, hasModels := p.accountModels[acct.ID]
		fresh := hasProbed && now.Sub(probedAt) < modelProbeCacheTTL

		if !hasModels || acct.PlanType == "" {
			if !fresh || force {
				priorityCandidates = append(priorityCandidates, acct)
			}
		} else if force && !fresh {
			fallbackCandidates = append(fallbackCandidates, acct)
		}
	}
	candidates := append(priorityCandidates, fallbackCandidates...)
	if len(candidates) > limit {
		candidates = candidates[:limit]
	}
	p.stateMu.Unlock()

	if len(candidates) == 0 {
		return 0, 0
	}

	probeCtx, cancel := context.WithTimeout(p.runRootCtx, manualProbeTotalTimeout)
	defer cancel()

	sem := make(chan struct{}, manualProbeConcurrency)
	var wg sync.WaitGroup
	var mu sync.Mutex
	discovered := make(map[string]struct{})
	perAccount := make(map[string][]string, len(candidates))
	profileUpdates := make(map[string]AccountProfile)
	failedIDs := make([]string, 0)
	succeededIDs := make([]string, 0, len(candidates))

	for _, acct := range candidates {
		accountCopy := acct
		wg.Add(1)
		go func() {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
			case <-probeCtx.Done():
				return
			}
			defer func() { <-sem }()

			idCtx, idCancel := context.WithTimeout(probeCtx, 5*time.Second)
			identity, err := host.Accounts().ResolveIdentity(idCtx, accountCopy.NumericID)
			idCancel()
			if err != nil || identity == nil || strings.TrimSpace(identity.Token) == "" {
				mu.Lock()
				failedIDs = append(failedIDs, accountCopy.ID)
				mu.Unlock()
				return
			}
			if plan, email := extractJWTDisplayProfile(identity.Token); plan != "" || email != "" {
				mu.Lock()
				profileUpdates[accountCopy.ID] = AccountProfile{PlanType: plan, Email: email}
				mu.Unlock()
			}
			models, err := fetchAccountCodexModels(probeCtx, identity, cfg.CodexModelsURL, accountCopy.CustomBaseURL, pool, cfg.ProxyOverride)
			if err != nil || len(models) == 0 {
				mu.Lock()
				failedIDs = append(failedIDs, accountCopy.ID)
				mu.Unlock()
				return
			}
			mu.Lock()
			succeededIDs = append(succeededIDs, accountCopy.ID)
			perAccount[accountCopy.ID] = models
			for _, m := range models {
				discovered[m] = struct{}{}
			}
			mu.Unlock()
		}()
	}
	wg.Wait()

	if len(profileUpdates) > 0 {
		p.recordAccountProfilesBatch(profileUpdates)
	}

	doneAt := time.Now()
	p.stateMu.Lock()
	for _, id := range failedIDs {
		p.modelProbeFailedAt[id] = doneAt
	}
	for _, id := range succeededIDs {
		p.modelProbedAt[id] = doneAt
		delete(p.modelProbeFailedAt, id)
	}
	var savedCatalog map[string]any
	if len(discovered) > 0 || len(perAccount) > 0 {
		mergedSet := make(map[string]struct{}, len(p.discoveredModels)+len(discovered))
		for _, m := range p.discoveredModels {
			mergedSet[m] = struct{}{}
		}
		for m := range discovered {
			mergedSet[m] = struct{}{}
		}
		merged := make([]string, 0, len(mergedSet))
		for m := range mergedSet {
			merged = append(merged, m)
		}
		slices.Sort(merged)
		p.discoveredModels = merged
		maps.Copy(p.accountModels, perAccount)
		savedCatalog = map[string]any{
			"models":         p.discoveredModels,
			"account_models": p.accountModels,
		}
	}
	p.stateMu.Unlock()

	if savedCatalog != nil {
		p.persistAccountJSONAsync(kvNamespaceMeta, kvKeyModelCatalog, savedCatalog)
		p.scheduleSnapshotRebuild()
	}
	return len(succeededIDs), len(discovered)
}

func (p *Plugin) scheduleSnapshotRebuild() {
	select {
	case p.snapshotNotify <- struct{}{}:
	default:
	}
}

// runSnapshotBuilder 使用前缘立即响应 + 50ms 后缘合并的策略构建只读快照，
// 既保证单次点击立即生效，又在批量评测高频更新时把数十次 json.Marshal 折叠为 1 次。
func (p *Plugin) runSnapshotBuilder() {
	var lastBuild time.Time
	for {
		select {
		case <-p.runRootCtx.Done():
			return
		case <-p.snapshotNotify:
		}
		if elapsed := time.Since(lastBuild); elapsed < snapshotCoalesceWindow {
			timer := time.NewTimer(snapshotCoalesceWindow - elapsed)
			select {
			case <-p.runRootCtx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
			// 消耗等待期间累加的重复通知，避免紧接着多构建一次。
			select {
			case <-p.snapshotNotify:
			default:
			}
		}
		p.rebuildStatusSnapshotNow()
		lastBuild = time.Now()
	}
}

func (p *Plugin) rebuildStatusSnapshotNow() {
	cfg, pool, host := p.current()
	transports := 0
	if pool != nil {
		transports = pool.Len()
	}
	proxy := ""
	var customModels []string
	if cfg != nil {
		proxy = redactProxy(cfg.ProxyOverride)
		customModels = cfg.CustomModels
	}

	p.stateMu.Lock()
	modelSet := make(map[string]struct{})
	var allModels []string
	addModel := func(m string) {
		m = strings.TrimSpace(m)
		if m == "" {
			return
		}
		if _, ok := modelSet[m]; !ok {
			modelSet[m] = struct{}{}
			allModels = append(allModels, m)
		}
	}
	for _, m := range p.discoveredModels {
		addModel(m)
	}
	for _, m := range customModels {
		addModel(m)
	}
	for _, m := range BuiltinCodexModels {
		addModel(m)
	}

	type recordBudgetRef struct {
		acctID string
		recIdx int
		at     time.Time
		size   int
	}
	allocateBudget := func(refs []recordBudgetRef, budget int) map[string]bool {
		slices.SortFunc(refs, func(a, b recordBudgetRef) int {
			return b.at.Compare(a.at)
		})
		included := make(map[string]bool, len(refs))
		used := 0
		for _, ref := range refs {
			if used+ref.size > budget {
				continue
			}
			used += ref.size
			included[ref.acctID+":"+strconv.Itoa(ref.recIdx)] = true
		}
		return included
	}

	// 1. 鹈鹕 HTML 预算（按最新时间优先）
	var pelRefs []recordBudgetRef
	for acctID, list := range p.pelicans {
		for idx, rec := range list {
			if len(rec.HTML) > 0 {
				pelRefs = append(pelRefs, recordBudgetRef{acctID: acctID, recIdx: idx, at: rec.Time, size: len(rec.HTML)})
			}
		}
	}
	includePelicanHTML := allocateBudget(pelRefs, statusPelicanHTMLBudget)

	// 2. 糖果题完整回答预算（按最新时间优先；超预算的较旧记录截断为简短预览，保证多账号不撑爆 gRPC 4 MiB）
	var candyRefs []recordBudgetRef
	for acctID, list := range p.candies {
		for idx, rec := range list {
			if len(rec.Answer) > 0 {
				candyRefs = append(candyRefs, recordBudgetRef{acctID: acctID, recIdx: idx, at: rec.Time, size: len(rec.Answer)})
			}
		}
	}
	includeCandyAnswer := allocateBudget(candyRefs, statusCandyAnswerBudget)

	// 3. 指纹完整样本与候选排行预算（按最新时间优先；超预算的较旧记录退化为紧凑 summary）
	var fpRefs []recordBudgetRef
	for acctID, list := range p.fingerprints {
		for idx, rec := range list {
			est := 512
			for _, s := range rec.Samples {
				est += len(s.Text) + len(s.Prompt) + len(s.Instructions) + 64
			}
			if rec.Attribution != nil {
				est += len(rec.Attribution.Results) * 160
			}
			fpRefs = append(fpRefs, recordBudgetRef{acctID: acctID, recIdx: idx, at: rec.Time, size: est})
		}
	}
	includeFPDetails := allocateBudget(fpRefs, statusFingerprintDetailBudget)

	views := make([]AccountView, 0, len(p.cachedAccounts))
	for _, acct := range p.cachedAccounts {
		var progView *RunProgress
		if rp := p.running[acct.ID]; rp != nil {
			progView = &RunProgress{
				Test:       rp.Test,
				Model:      rp.Model,
				Done:       rp.DoneCount(),
				Total:      rp.Total,
				Queued:     rp.IsQueued(),
				Cancelling: rp.IsCancelling(),
			}
		}

		rawCandies := p.candies[acct.ID]
		candies := make([]CandyRecord, len(rawCandies))
		for i, cr := range rawCandies {
			if len(cr.Answer) > 0 && !includeCandyAnswer[acct.ID+":"+strconv.Itoa(i)] {
				cr.Answer = truncate(cr.Answer, 140)
			}
			candies[i] = cr
		}

		rawFPs := p.fingerprints[acct.ID]
		fps := make([]FingerprintRecord, len(rawFPs))
		for i, fr := range rawFPs {
			if !includeFPDetails[acct.ID+":"+strconv.Itoa(i)] {
				fr = fr.summary()
			}
			fps[i] = fr
		}

		rawPelicans := p.pelicans[acct.ID]
		pelicans := make([]PelicanRecord, len(rawPelicans))
		for i, pr := range rawPelicans {
			pr.HasHTML = pr.HasHTML || pr.HTML != ""
			if !includePelicanHTML[acct.ID+":"+strconv.Itoa(i)] {
				pr.HTML = ""
			}
			pelicans[i] = pr
		}

		views = append(views, AccountView{
			AccountMeta:  acct,
			Running:      progView,
			Candies:      candies,
			Fingerprints: fps,
			Pelicans:     pelicans,
		})
	}

	slices.SortFunc(views, func(a, b AccountView) int {
		if c := cmp.Compare(a.Name, b.Name); c != 0 {
			return c
		}
		return cmp.Compare(a.NumericID, b.NumericID)
	})

	var lastAction *ActionResult
	if p.lastActionResult != nil {
		copyRes := *p.lastActionResult
		lastAction = &copyRes
	}
	kvAvail := p.kvAvailable
	storageErr := p.storageError
	acctsErr := p.accountsError
	isRefreshing := p.refreshingState || p.modelProbing.Load()
	var lastSyncMS int64
	if !p.lastAccountsSyncAt.IsZero() {
		lastSyncMS = p.lastAccountsSyncAt.UnixMilli()
	}
	p.stateMu.Unlock()

	buildPayload := func(v []AccountView) map[string]any {
		return map[string]any{
			"configured":       cfg != nil,
			"version":          p.info.Version,
			"uptime_seconds":   int64(time.Since(p.startedAt).Seconds()),
			"host_services":    host != nil,
			"kv_available":     kvAvail,
			"storage_error":    storageErr,
			"accounts_error":   acctsErr,
			"refreshing":       isRefreshing,
			"last_sync_ms":     lastSyncMS,
			"requests":         p.requests.Load(),
			"failures":         p.failures.Load(),
			"transports":       transports,
			"proxy_override":   proxy,
			"models":           allModels,
			"candy_prompt":     CandyPrompt,
			"pelican_variants": PelicanVariants,
			"fingerprint_config": map[string]any{
				"requests":     fingerprint.ChallengeCount,
				"revision":     fingerprint.Revision,
				"built_at":     fingerprint.BuiltAt,
				"models_count": fingerprint.ModelCount,
				"aliases":      FingerprintAliases,
			},
			"last_action": lastAction,
			"accounts":    v,
		}
	}

	data, err := json.Marshal(buildPayload(views))
	if err != nil {
		return
	}
	// 硬护栏：极端多账号场景下若序列化后仍超过 3 MiB，自动剥离内联大字段重编，绝不触发 gRPC 4 MiB 上限导致宿主误杀进程。
	if len(data) > statusSnapshotHardLimit {
		for i := range views {
			for j := range views[i].Pelicans {
				views[i].Pelicans[j].HTML = ""
			}
			for j := range views[i].Fingerprints {
				views[i].Fingerprints[j] = views[i].Fingerprints[j].summary()
			}
			for j := range views[i].Candies {
				views[i].Candies[j].Answer = ""
			}
		}
		if compact, cerr := json.Marshal(buildPayload(views)); cerr == nil {
			data = compact
		}
	}
	p.statusSnapshot.Store(data)
}

func redactProxy(raw string) string {
	if raw == "" {
		return ""
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return "<invalid>"
	}
	parsed.User = nil
	return parsed.String()
}
