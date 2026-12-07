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

const actionFreshnessWindow = 3 * time.Minute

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

	fpSlots chan struct{}

	runRootCtx    context.Context
	runRootCancel context.CancelFunc

	stateMu             sync.Mutex
	cachedAccounts      []AccountMeta
	accountsError       string
	discoveredModels    []string
	accountModels       map[string][]string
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

	statusSnapshot atomic.Value // []byte
	refreshing     atomic.Bool
	bgStarted      atomic.Bool
}

// New 创建插件实例。
func New(info sdk.Info) *Plugin {
	rootCtx, rootCancel := context.WithCancel(context.Background())
	p := &Plugin{
		info:            info,
		startedAt:       time.Now(),
		fpSlots:         make(chan struct{}, fingerprintGlobalConcurrency),
		runRootCtx:      rootCtx,
		runRootCancel:   rootCancel,
		accountModels:   make(map[string][]string),
		profiles:        make(map[string]AccountProfile),
		running:         make(map[string]*RunProgress),
		candies:         make(map[string][]CandyRecord),
		fingerprints:    make(map[string][]FingerprintRecord),
		pelicans:        make(map[string][]PelicanRecord),
		executedActions: make(map[string]struct{}),
	}
	p.rebuildStatusSnapshot()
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

// ValidateConfig 严格校验并规范化配置 JSON。
func (p *Plugin) ValidateConfig(_ context.Context, raw []byte) ([]byte, error) {
	return Codec.Normalize(raw)
}

// ApplyConfig 原子应用传输配置，并在检测到新的幂等前端操作指令时异步分派执行。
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

	if cfg.Action != nil && cfg.Action.ID != "" {
		p.maybeExecuteAction(cfg.Action)
	} else {
		p.rebuildStatusSnapshot()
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

// Health 无锁返回预构建的只读状态 JSON，满足宿主每秒健康巡检与前端轮询的零副作用要求。
func (p *Plugin) Health(context.Context) sdk.Health {
	raw, _ := p.statusSnapshot.Load().([]byte)
	if len(raw) == 0 {
		p.rebuildStatusSnapshot()
		raw, _ = p.statusSnapshot.Load().([]byte)
	}
	// 动态刷新 uptime_seconds 而不修改其余快照结构：直接返回预序列化快照即可，每次快照变更均更新 uptime。
	return sdk.Health{
		Healthy:    true,
		Message:    "ok",
		StatusJSON: raw,
	}
}

// SetHostServices 接收宿主反向服务（KV 与账号目录），恢复历史记录并启动轻量后台账号同步。
func (p *Plugin) SetHostServices(client *hostsvc.Client) {
	p.mu.Lock()
	p.host = client
	p.mu.Unlock()
	p.rebuildStatusSnapshot()

	go func() {
		initCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		_ = client.KV().Set(initCtx, "runtime", "last_init_unix", []byte(strconv.FormatInt(time.Now().Unix(), 10)), 0)
		p.loadStateFromKV(initCtx, client)
		cancel()

		p.refreshAccountsAndModels(false)
		p.rebuildStatusSnapshot()

		if p.bgStarted.CompareAndSwap(false, true) {
			p.runBackgroundAccountSync()
		}
	}()
}

func (p *Plugin) runBackgroundAccountSync() {
	ticker := time.NewTicker(20 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-p.runRootCtx.Done():
			return
		case <-ticker.C:
			p.refreshAccountsAndModels(false)
		}
	}
}

func (p *Plugin) maybeExecuteAction(cmd *ActionCommand) {
	if cmd == nil || cmd.ID == "" {
		return
	}
	p.stateMu.Lock()
	if _, seen := p.executedActions[cmd.ID]; seen {
		p.stateMu.Unlock()
		p.rebuildStatusSnapshot()
		return
	}
	p.rememberActionIDLocked(cmd.ID)
	actionHistory := append([]string(nil), p.executedActionOrder...)

	// 冷启动防重放：宿主重启时重新应用数据库中保存的旧配置，超过新鲜窗口的历史指令静默忽略。
	stale := false
	if cmd.IssuedAtMS > 0 {
		issuedAt := time.UnixMilli(cmd.IssuedAtMS)
		if time.Since(issuedAt) > actionFreshnessWindow {
			stale = true
		}
	}
	p.stateMu.Unlock()

	p.persistAccountJSONAsync(kvNamespaceMeta, kvKeyExecutedActions, actionHistory)
	if stale {
		p.rebuildStatusSnapshot()
		return
	}

	res := p.dispatchAction(cmd)
	res.ID = cmd.ID
	res.Type = cmd.Type
	if res.UpdatedAt == 0 {
		res.UpdatedAt = time.Now().UnixMilli()
	}

	p.stateMu.Lock()
	p.lastActionResult = &res
	p.stateMu.Unlock()
	p.rebuildStatusSnapshot()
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
		go p.refreshAccountsAndModels(true)
		return ActionResult{
			OK:      true,
			Message: "正在后台刷新账号列表与模型目录…",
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

	accts, err := p.listHostAccounts(context.Background())
	if err != nil {
		p.stateMu.Lock()
		p.accountsError = truncate(err.Error(), 240)
		p.stateMu.Unlock()
		return ActionResult{
			OK:      false,
			Message: "读取宿主账号列表失败：" + truncate(err.Error(), 200),
		}
	}
	p.stateMu.Lock()
	p.cachedAccounts = accts
	p.accountsError = ""
	catalogCopy := make(map[string][]string, len(p.accountModels))
	maps.Copy(catalogCopy, p.accountModels)
	p.stateMu.Unlock()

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
		p.running[acct.ID] = prog
		accountCopy := acct
		go func() {
			defer func() {
				cancel()
				p.stateMu.Lock()
				delete(p.running, accountCopy.ID)
				p.stateMu.Unlock()
				p.rebuildStatusSnapshot()
			}()
			runFn(ctx, accountCopy, prog)
		}()
	}
	p.stateMu.Unlock()

	for _, sid := range skippedIDs {
		skipFn(sid)
	}

	var parts []string
	parts = append(parts, fmt.Sprintf("已为 %d 个账号启动测试", res.Started))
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
			prog.Cancelling = true
			if prog.cancel != nil {
				prog.cancel()
			}
			cancelled++
		}
	}
	p.stateMu.Unlock()
	return ActionResult{
		OK:      true,
		Message: fmt.Sprintf("已停止 %d 个账号的测试任务", cancelled),
	}
}

// refreshAccountsAndModels 同步宿主 OpenAI OAuth 账号列表；当 probeModels=true（或首次尚未探测任何模型）时，
// 抽样探测可用账号的 /backend-api/codex/models 清单与 JWT 套餐标签。
func (p *Plugin) refreshAccountsAndModels(probeModels bool) {
	if !p.refreshing.CompareAndSwap(false, true) {
		return
	}
	defer p.refreshing.Store(false)

	cfg, pool, host := p.current()
	if host == nil {
		return
	}
	accts, err := p.listHostAccounts(context.Background())
	p.stateMu.Lock()
	if err != nil {
		p.accountsError = truncate(err.Error(), 240)
		p.stateMu.Unlock()
		p.rebuildStatusSnapshot()
		return
	}
	p.cachedAccounts = accts
	p.accountsError = ""
	needProbe := probeModels || (len(p.discoveredModels) == 0 && len(accts) > 0 && pool != nil && cfg != nil)
	p.stateMu.Unlock()
	p.rebuildStatusSnapshot()

	if !needProbe || cfg == nil || pool == nil {
		return
	}

	// 并发抽样探测可用账号（最多 4 并发）以补齐套餐类型标签与模型列表。
	sem := make(chan struct{}, 4)
	var wg sync.WaitGroup
	var mu sync.Mutex
	discovered := make(map[string]struct{})
	perAccount := make(map[string][]string)

	for _, acct := range accts {
		if acct.Disabled || acct.Unavailable {
			continue
		}
		// 非强制刷新时，仅探测前 3 个可用账号获取全局模型列表即可，避免大量账号场景产生多余请求。
		if !probeModels && len(perAccount) >= 3 {
			break
		}
		accountCopy := acct
		wg.Add(1)
		go func() {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
			case <-p.runRootCtx.Done():
				return
			}
			defer func() { <-sem }()

			idCtx, cancel := context.WithTimeout(p.runRootCtx, 8*time.Second)
			identity, err := host.Accounts().ResolveIdentity(idCtx, accountCopy.NumericID)
			cancel()
			if err != nil || identity == nil || strings.TrimSpace(identity.Token) == "" {
				return
			}
			if plan, email := extractJWTDisplayProfile(identity.Token); plan != "" || email != "" {
				p.recordAccountProfile(accountCopy.ID, plan, email)
			}
			models, err := fetchAccountCodexModels(p.runRootCtx, identity, cfg.CodexModelsURL, accountCopy.CustomBaseURL, pool, cfg.ProxyOverride)
			if err != nil || len(models) == 0 {
				return
			}
			mu.Lock()
			perAccount[accountCopy.ID] = models
			for _, m := range models {
				discovered[m] = struct{}{}
			}
			mu.Unlock()
		}()
	}
	wg.Wait()

	if len(discovered) > 0 || len(perAccount) > 0 {
		p.stateMu.Lock()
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
		savedCatalog := map[string]any{
			"models":         p.discoveredModels,
			"account_models": p.accountModels,
		}
		p.stateMu.Unlock()

		p.persistAccountJSONAsync(kvNamespaceMeta, kvKeyModelCatalog, savedCatalog)
		p.rebuildStatusSnapshot()
	}
}

func (p *Plugin) rebuildStatusSnapshot() {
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

	// 按最新时间优先分配鹈鹕 HTML 预算，确保最新生成的缩略图与放大画面在前端立即可看。
	type pelicanRef struct {
		acctID string
		recIdx int
		at     time.Time
		size   int
	}
	var refs []pelicanRef
	for acctID, list := range p.pelicans {
		for idx, rec := range list {
			if len(rec.HTML) > 0 {
				refs = append(refs, pelicanRef{acctID: acctID, recIdx: idx, at: rec.Time, size: len(rec.HTML)})
			}
		}
	}
	slices.SortFunc(refs, func(a, b pelicanRef) int {
		return b.at.Compare(a.at)
	})
	includeHTML := make(map[string]bool, len(refs))
	usedBudget := 0
	for _, ref := range refs {
		if usedBudget+ref.size > statusPelicanHTMLBudget {
			continue
		}
		usedBudget += ref.size
		includeHTML[ref.acctID+":"+strconv.Itoa(ref.recIdx)] = true
	}

	views := make([]AccountView, 0, len(p.cachedAccounts))
	for _, acct := range p.cachedAccounts {
		var progView *RunProgress
		if rp := p.running[acct.ID]; rp != nil {
			progCopy := &RunProgress{
				Test:       rp.Test,
				Model:      rp.Model,
				Done:       rp.DoneCount(),
				Total:      rp.Total,
				Cancelling: rp.Cancelling,
			}
			progView = progCopy
		}
		candies := append([]CandyRecord{}, p.candies[acct.ID]...)
		fps := append([]FingerprintRecord{}, p.fingerprints[acct.ID]...)
		rawPelicans := p.pelicans[acct.ID]
		pelicans := make([]PelicanRecord, len(rawPelicans))
		for i, pr := range rawPelicans {
			pr.HasHTML = pr.HasHTML || pr.HTML != ""
			if !includeHTML[acct.ID+":"+strconv.Itoa(i)] {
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

	// 按名称与 ID 稳定排序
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
	p.stateMu.Unlock()

	payload := map[string]any{
		"configured":       cfg != nil,
		"version":          p.info.Version,
		"uptime_seconds":   int64(time.Since(p.startedAt).Seconds()),
		"host_services":    host != nil,
		"kv_available":     kvAvail,
		"storage_error":    storageErr,
		"accounts_error":   acctsErr,
		"requests":         p.requests.Load(),
		"failures":         p.failures.Load(),
		"transports":       transports,
		"proxy_override":   proxy,
		"models":           allModels,
		"candy_prompt":     CandyPrompt,
		"pelican_variants": PelicanVariants,
		"fingerprint_config": map[string]any{
			"requests": fingerprint.ChallengeCount,
			"revision": fingerprint.Revision,
			"aliases":  FingerprintAliases,
		},
		"last_action": lastAction,
		"accounts":    views,
	}
	if data, err := json.Marshal(payload); err == nil {
		p.statusSnapshot.Store(data)
	}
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
