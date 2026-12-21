(function () {
  "use strict";

  var DEFAULT_MODEL = "gpt-6.1-sol";
  var DEFAULT_EFFORT = "low";
  var BRIDGE_TIMEOUT_MS = 25000;
  var EFFORT_OPTIONS = [
    ["none", "none (默认)"],
    ["low", "low"],
    ["medium", "medium"],
    ["high", "high"],
    ["xhigh", "xhigh"],
    ["max", "max"]
  ];

  var ICONS = {
    ban: '<circle cx="12" cy="12" r="10"/><path d="M4.929 4.929 19.07 19.071"/>',
    candy: '<path d="M10 7v10.9"/><path d="M14 6.1V17"/><path d="M16 7V3a1 1 0 0 1 1.707-.707 2.5 2.5 0 0 0 2.152.717 1 1 0 0 1 1.131 1.131 2.5 2.5 0 0 0 .717 2.152A1 1 0 0 1 21 8h-4"/><path d="M16.536 7.465a5 5 0 0 0-7.072 0l-2 2a5 5 0 0 0 0 7.07 5 5 0 0 0 7.072 0l2-2a5 5 0 0 0 0-7.07"/><path d="M8 17v4a1 1 0 0 1-1.707.707 2.5 2.5 0 0 0-2.152-.717 1 1 0 0 1-1.131-1.131 2.5 2.5 0 0 0-.717-2.152A1 1 0 0 1 3 16h4"/>',
    "chevron-right": '<path d="m9 18 6-6-6-6"/>',
    copy: '<rect width="14" height="14" x="8" y="8" rx="2" ry="2"/><path d="M4 16c-1.1 0-2-.9-2-2V4c0-1.1.9-2 2-2h10c1.1 0 2 .9 2 2"/>',
    check: '<path d="M20 6 9 17l-5-5"/>',
    clock: '<circle cx="12" cy="12" r="10"/><path d="M12 6v6l4 2"/>',
    "square-arrow-right-enter": '<path d="m10 16 4-4-4-4"/><path d="M3 12h11"/><path d="M3 8V5a2 2 0 0 1 2-2h14a2 2 0 0 1 2 2v14a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-3"/>',
    "square-arrow-right-exit": '<path d="M10 12h11"/><path d="m17 16 4-4-4-4"/><path d="M21 6.344V5a2 2 0 0 0-2-2H5a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h14a2 2 0 0 0 2-2v-1.344"/>',
    brain: '<path d="M12 18V5a3 3 0 0 0-5.997-.125 4 4 0 0 0-2.526 5.77 4 4 0 0 0 .556 6.588A4 4 0 1 0 12 18Z"/><path d="M12 18V5a3 3 0 0 1 5.997-.125 4 4 0 0 1 2.526 5.77 4 4 0 0 1-.556 6.588A4 4 0 1 1 12 18Z"/>',
    layers: '<path d="M12.83 2.18a2 2 0 0 0-1.66 0L2.6 6.08a1 1 0 0 0 0 1.83l8.58 3.91a2 2 0 0 0 1.66 0l8.58-3.9a1 1 0 0 0 0-1.83z"/><path d="M2 12a1 1 0 0 0 .58.91l8.6 3.91a2 2 0 0 0 1.65 0l8.58-3.9A1 1 0 0 0 22 12"/><path d="M2 17a1 1 0 0 0 .58.91l8.6 3.91a2 2 0 0 0 1.65 0l8.58-3.9A1 1 0 0 0 22 17"/>',
    calendar: '<rect x="3" y="5" width="18" height="16" rx="2"/><path d="M16 3v4M8 3v4M3 11h18"/>',
    astroid: '<path d="M12.983 21.186a1 1 0 0 1-1.966 0 10 10 0 0 0-8.203-8.203 1 1 0 0 1 0-1.966 10 10 0 0 0 8.203-8.203 1 1 0 0 1 1.966 0 10 10 0 0 0 8.203 8.203 1 1 0 0 1 0 1.966 10 10 0 0 0-8.203 8.203"/>',
    "rotate-cw": '<path d="M21 12a9 9 0 1 1-9-9c2.52 0 4.93 1 6.74 2.74L21 8"/><path d="M21 3v5h-5"/>',
    repeat: '<path d="m17 2 4 4-4 4"/><path d="M3 11v-1a4 4 0 0 1 4-4h14"/><path d="m7 22-4-4 4-4"/><path d="M21 13v1a4 4 0 0 1-4 4H3"/>',
    "circle-check": '<circle cx="12" cy="12" r="10"/><path d="m16 9-5.5 5.5L8 12"/>',
    "circle-x": '<circle cx="12" cy="12" r="10"/><path d="m15 9-6 6"/><path d="m9 9 6 6"/>',
    "circle-alert": '<circle cx="12" cy="12" r="10"/><line x1="12" x2="12" y1="8" y2="12"/><line x1="12" x2="12.01" y1="16" y2="16"/>',
    shuffle: '<path d="m18 14 4 4-4 4m0-20 4 4-4 4M2 18h2.5c6 0 9-12 15-12H22M2 6h2.5c2 0 3.7 1.3 5.2 3.2M14.3 14.8c1.5 1.9 3.2 3.2 5.2 3.2H22"/>',
    fingerprint: '<path d="M12 11a2 2 0 0 1 2 2c0 4-1 6-2 8M8 16c.4-1 .5-2 .5-3a3.5 3.5 0 0 1 7 0c0 4-1 7-2 9M5 16c.4-1 .5-2 .5-3a6.5 6.5 0 0 1 13 0c0 3-.4 5-1 7M2 12a10 10 0 0 1 20 0M8 20l1-2"/>',
    "circle-pause": '<circle cx="12" cy="12" r="10"/><line x1="10" x2="10" y1="15" y2="9"/><line x1="14" x2="14" y1="15" y2="9"/>',
    x: '<path d="m18 6-12 12M6 6l12 12"/>',
    chart: '<path d="M3 3v18h18M7 14v3m5-8v8m5-12v12"/>',
    "loader-circle": '<path d="M21 12a9 9 0 1 1-6.219-8.56"/>',
    play: '<path d="M5 5a2 2 0 0 1 3.008-1.728l11.997 6.998a2 2 0 0 1 .003 3.458l-12 7A2 2 0 0 1 5 19z"/>',
    eye: '<path d="M2.062 12.348a1 1 0 0 1 0-.696 10.75 10.75 0 0 1 19.876 0 1 1 0 0 1 0 .696 10.75 10.75 0 0 1-19.876 0"/><circle cx="12" cy="12" r="3"/>',
    "eye-off": '<path d="M10.733 5.076a10.744 10.744 0 0 1 11.205 6.575 1 1 0 0 1 0 .696 10.747 10.747 0 0 1-1.444 2.49"/><path d="M14.084 14.158a3 3 0 0 1-4.242-4.242"/><path d="M17.479 17.499a10.75 10.75 0 0 1-15.417-5.151 1 1 0 0 1 0-.696 10.75 10.75 0 0 1 4.446-5.143"/><path d="m2 2 20 20"/>',
    "trash-2": '<path d="M10 11v6"/><path d="M14 11v6"/><path d="M19 6v14a2 2 0 0 1-2 2H7a2 2 0 0 1-2-2V6"/><path d="M3 6h18"/><path d="M8 6V4a2 2 0 0 1 2-2h4a2 2 0 0 1 2 2v2"/>',
    image: '<rect width="18" height="18" x="3" y="3" rx="2" ry="2"/><circle cx="9" cy="9" r="2"/><path d="m21 15-3.086-3.086a2 2 0 0 0-2.828 0L6 21"/>'
  };

  function icon(name, cls) {
    return '<svg class="icon ' + (cls || "") + '" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">' + (ICONS[name] || "") + "</svg>";
  }

  function $(id) { return document.getElementById(id); }

  function esc(s) {
    return String(s == null ? "" : s).replace(/[&<>"']/g, function (c) {
      return { "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c];
    });
  }

  // 按需惰性初始化 Markdown + LaTeX (Temml) 渲染器并缓存渲染结果，避免打开插件或轮询时阻塞主线程。
  var mdRenderer = null;
  var mdHasTex = false;
  var markdownCache = new Map();

  function getMarkdownRenderer() {
    var texReady = typeof window.texmath === "function" && Boolean(window.temml);
    if (mdRenderer && (mdHasTex || !texReady)) return mdRenderer;
    if (typeof window.markdownit === "function") {
      var r = window.markdownit({ breaks: true }).disable(["link", "image", "autolink"]);
      if (typeof window.markdownItCjkFriendly === "function") {
        r.use(window.markdownItCjkFriendly);
      }
      if (texReady) {
        r.use(window.texmath, { engine: window.temml, delimiters: ["dollars", "brackets"] });
      }
      mdRenderer = r;
      mdHasTex = texReady;
      markdownCache.clear();
    }
    return mdRenderer;
  }

  function renderMarkdown(text) {
    if (!text) return "";
    var raw = String(text);
    var renderer = getMarkdownRenderer();
    if (!renderer) {
      return "<pre>" + esc(raw) + "</pre>";
    }
    var cached = markdownCache.get(raw);
    if (cached !== undefined) return cached;
    var rendered;
    try {
      rendered = renderer.render(raw);
    } catch (_) {
      rendered = "<pre>" + esc(raw) + "</pre>";
    }
    if (markdownCache.size >= 200) {
      var oldest = markdownCache.keys().next().value;
      if (oldest !== undefined) markdownCache.delete(oldest);
    }
    markdownCache.set(raw, rendered);
    return rendered;
  }

  // 创建 UI Bridge（超时与宿主 30 秒待答窗口对齐为 25 秒；脱离宿主调试时提供空壳兜底）
  var bridge = null;
  try {
    bridge = window.Sub2ApiPluginBridge.create({ timeoutMs: BRIDGE_TIMEOUT_MS });
  } catch (_) {
    bridge = {
      ready: function () {},
      loadConfig: function () { return Promise.resolve({}); },
      saveConfig: function (c) { return Promise.resolve(c); },
      testConfig: function () { return Promise.resolve({ success: false, message: "未连接宿主 Bridge" }); },
      status: function () { return Promise.resolve({ healthy: false, message: "未在 Sub2API 宿主内运行" }); },
      resize: function () {},
      notify: function () {},
      parseStatusJSON: function () { return null; },
      autoResize: function () { return function () {}; },
      dispose: function () {}
    };
  }

  var lastResizedHeight = 0;
  function ensureResize(height) {
    if (height && height !== lastResizedHeight) {
      lastResizedHeight = height;
      bridge.resize(height);
    }
  }

  // 全局内存状态（sandbox="allow-scripts" 下不可依赖 localStorage）
  var state = {
    activeTab: "candy",
    masked: false,
    schedulableOnly: false,
    planFilter: "all",
    runtimeHealthy: false,
    runtimeMessage: "",
    statusLoaded: false,
    statusData: null,
    accounts: [],
    models: [],
    extraSessionModels: [],
    pelicanVariants: [
      { id: "original", label: "原版（SVG 骑车动画 HTML）", prompt: "" },
      { id: "all-in-one", label: "多合一版（机翼+孙悟空+秦始皇+糖果答案 SVG）", prompt: "" }
    ],
    fingerprintConfig: { requests: 3, aliases: { "gpt-6.1-sol": "gpt-6-astra", "deepseek-flash": "deepseek-v4.1-flash-1214" } },
    savedConfig: {
      proxy_override: "",
      dial_timeout_seconds: 15,
      response_header_timeout_seconds: 0,
      idle_conn_timeout_seconds: 90,
      max_idle_conns_per_host: 32,
      extra_headers: {},
      insecure_skip_verify: false,
      test_url: "https://chatgpt.com/",
      codex_responses_url: "https://chatgpt.com/backend-api/codex/responses",
      codex_models_url: "https://chatgpt.com/backend-api/codex/models",
      custom_models: []
    },
    busyAction: false,
    manualRefreshing: false,
    serverRefreshing: false,
    lastSeenActionID: "",
    selected: {
      candy: new Set(),
      fingerprint: new Set(),
      pelican: new Set()
    },
    expanded: {
      candy: new Set(),
      fingerprint: new Set(),
      pelican: new Set()
    },
    expandedAnswers: new Set(),
    pendingClearTarget: "",
    activePelicanModalHTML: "",
    showingPelicanCode: false
  };

  function hydrateStaticIcons() {
    document.querySelectorAll("[data-icon]").forEach(function (el) {
      el.innerHTML = icon(el.getAttribute("data-icon"), el.getAttribute("data-class") || "");
    });
  }

  function showFlash(level, text) {
    var box = $("flash-box");
    if (!text) {
      box.hidden = true;
      return;
    }
    box.className = "banner " + (level || "");
    $("flash-icon").innerHTML = icon(level === "error" || level === "warning" ? "circle-alert" : "circle-check");
    $("flash-text").textContent = text;
    box.hidden = false;
  }

  function fmtNum(n) { return n ? Number(n).toLocaleString("en-US") : "0"; }
  function fmtSec(ms) { return (Number(ms || 0) / 1000).toFixed(1) + "s"; }
  function fmtPercent(p) {
    return typeof p === "number" && Number.isFinite(p) ? (p * 100).toFixed(1) + "%" : "—";
  }
  function fmtTime(iso, withSec) {
    if (!iso) return "—";
    var d = new Date(iso);
    if (!Number.isFinite(d.getTime())) return "—";
    var pad = function (v) { return String(v).padStart(2, "0"); };
    return pad(d.getMonth() + 1) + "-" + pad(d.getDate()) + " " + pad(d.getHours()) + ":" + pad(d.getMinutes()) +
      (withSec === false ? "" : ":" + pad(d.getSeconds()));
  }

  function metricHTML(iconName, label, val) {
    return '<span class="metric" data-tip="' + esc(label + ": " + val) + '">' + icon(iconName) + '<span class="mono">' + esc(val) + "</span></span>";
  }

  function usageMetricsHTML(r) {
    if (!r || r.status === "skipped") return "";
    var html = metricHTML("clock", "耗时", r.duration_ms != null ? fmtSec(r.duration_ms) : "—") +
      metricHTML("square-arrow-right-enter", "输入 Token", fmtNum(r.input_tokens)) +
      metricHTML("square-arrow-right-exit", "输出 Token", fmtNum(r.output_tokens));
    if (r.reasoning_tokens > 0) {
      html += metricHTML("brain", "推理 Token", fmtNum(r.reasoning_tokens));
    }
    if (r.attempts > 1) {
      html += metricHTML("repeat", "重试", (r.attempts - 1) + " 次");
    }
    return html;
  }

  function modelDisplay(model, effort) {
    if (!effort || effort === "none") return model || "";
    return (model || "") + "(" + effort + ")";
  }

  function planBadgeInfo(planType) {
    var p = String(planType || "").trim().toLowerCase();
    if (!p) return null;
    if (p.indexOf("pro") === 0) return { label: p === "promax" ? "Pro 500" : p === "pro" ? "Pro" : p.toUpperCase(), cls: "plan-pro", group: "pro" };
    if (p === "plus") return { label: "Plus", cls: "plan-plus", group: "plus" };
    if (p === "team" || p.indexOf("business") >= 0 || p.indexOf("enterprise") >= 0) return { label: p === "team" ? "Team" : "Business", cls: "plan-team", group: "team" };
    if (p === "free") return { label: "Free", cls: "", group: "free" };
    return { label: planType, cls: "", group: p };
  }

  function compareModels(a, b) {
    var clean = function (s) { return String(s || "").toLowerCase().split("/").pop(); };
    var la = clean(a), lb = clean(b);
    var group = function (s) { return s.indexOf("gpt-") === 0 ? 0 : s.indexOf("codex") === 0 ? 1 : 2; };
    var ga = group(la), gb = group(lb);
    if (ga !== gb) return ga - gb;
    var gen = /^gpt-(\d+(?:\.\d+)*)(?:-(astra|sol|terra|luna))?/;
    var ma = la.match(gen), mb = lb.match(gen);
    if (ma && mb) {
      var va = ma[1].split(".").map(Number), vb = mb[1].split(".").map(Number);
      for (var i = 0; i < Math.max(va.length, vb.length); i++) {
        var diff = (vb[i] || 0) - (va[i] || 0);
        if (diff) return diff;
      }
      var tiers = ["astra", "sol", "terra", "luna"];
      var ra = ma[2] ? tiers.indexOf(ma[2]) : tiers.length;
      var rb = mb[2] ? tiers.indexOf(mb[2]) : tiers.length;
      if (ra !== rb) return ra - rb;
    }
    return la < lb ? 1 : la > lb ? -1 : 0;
  }

  function fillSelect(selectEl, options, preferred, fallback) {
    if (!selectEl) return;
    var normalized = options.map(function (o) { return Array.isArray(o) ? o : [o, o]; });
    var html = normalized.map(function (pair) {
      return '<option value="' + esc(pair[0]) + '">' + esc(pair[1]) + "</option>";
    }).join("");
    var prev = selectEl.value;
    if (selectEl.innerHTML !== html) {
      selectEl.innerHTML = html;
    }
    var values = normalized.map(function (p) { return p[0]; });
    var target = preferred && values.indexOf(preferred) >= 0 ? preferred :
      prev && values.indexOf(prev) >= 0 ? prev :
      fallback && values.indexOf(fallback) >= 0 ? fallback :
      (values[0] || "");
    if (target) selectEl.value = target;
  }

  function syncModelDropdowns() {
    var set = new Set();
    (state.models || []).forEach(function (m) { if (m) set.add(m); });
    (state.savedConfig.custom_models || []).forEach(function (m) { if (m) set.add(m); });
    (state.extraSessionModels || []).forEach(function (m) { if (m) set.add(m); });
    if (set.size === 0) {
      ["gpt-6.3-astra", "gpt-6.2-astra", "gpt-6.2-sol", "gpt-6.1-sol", "gpt-5.6-sol", "gpt-5.5", "gpt-5.4", "gpt-5.3-codex", "gpt-5.2-codex"].forEach(function (m) { set.add(m); });
    }
    var all = Array.from(set).sort(compareModels);
    var unsuffixed = all.filter(function (m) { return !/[()]/.test(m); });
    fillSelect($("candy-model"), all, $("candy-model").value, DEFAULT_MODEL);
    fillSelect($("fingerprint-model"), unsuffixed, $("fingerprint-model").value, DEFAULT_MODEL);
    fillSelect($("pelican-model"), all, $("pelican-model").value, DEFAULT_MODEL);
  }

  function syncPlanFilterOptions() {
    var groups = new Map();
    state.accounts.forEach(function (a) {
      var info = planBadgeInfo(a.plan_type);
      if (info) groups.set(info.group, info.label);
    });
    var opts = [["all", "全部套餐"]];
    ["pro", "plus", "team", "free"].forEach(function (g) {
      if (groups.has(g)) {
        opts.push([g, g === "pro" ? "Pro 系列" : g === "plus" ? "Plus" : g === "team" ? "Team / Business" : "Free"]);
        groups.delete(g);
      }
    });
    groups.forEach(function (label, g) { opts.push([g, label]); });
    if (!opts.some(function (p) { return p[0] === state.planFilter; })) {
      state.planFilter = "all";
    }
    fillSelect($("filter-plan"), opts, state.planFilter, "all");
  }

  function visibleAccounts() {
    return state.accounts.filter(function (a) {
      if (state.schedulableOnly && (a.disabled || a.unavailable)) return false;
      if (state.planFilter !== "all") {
        var info = planBadgeInfo(a.plan_type);
        if (!info || info.group !== state.planFilter) return false;
      }
      return true;
    });
  }

  function isAccountRunnable(a) {
    return state.runtimeHealthy && !state.busyAction && !a.disabled && !a.unavailable && !a.running;
  }

  function accountBlocker(a) {
    if (!state.runtimeHealthy) return "请先在插件管理页启用插件";
    if (a.disabled) return "账号已停用";
    if (a.unavailable) return a.status_message || "账号当前处于限流或冷却暂停中";
    if (a.running) return "该账号正在执行评测";
    return "";
  }

  function batchTargets(test) {
    var sel = state.selected[test];
    var vis = visibleAccounts().filter(function (a) { return !a.disabled && !a.unavailable && !a.running; });
    if (sel.size > 0) {
      return vis.filter(function (a) { return sel.has(a.id); });
    }
    return vis;
  }

  function buildBatchTargetPayload(test) {
    var targets = batchTargets(test);
    if (!targets.length) return null;
    // “测试全部/测试所选”即对列表中当前每个可测账号发起与单账号按钮完全相同的测试，显式下发账号 ID 列表；
    // 仅当账号数超过单次 ID 上限（2000）且未筛选/勾选时回退为 all: true。
    if (targets.length > 2000 && state.selected[test].size === 0 && !state.schedulableOnly && state.planFilter === "all") {
      return { all: true };
    }
    return { account_ids: targets.map(function (a) { return a.id; }) };
  }

  // ==================== 键值增量 DOM 渲染（参考 CPA renderList，避免轮询整表销毁与 Shadow DOM 重建） ====================
  var renderedLists = new Map();

  function parseRowNode(html) {
    var tpl = document.createElement("template");
    tpl.innerHTML = html;
    return tpl.content.firstElementChild;
  }

  function patchDOMNode(node, next) {
    if (node.nodeName !== next.nodeName) {
      node.replaceWith(next);
      return next;
    }
    if (node.nodeType !== Node.ELEMENT_NODE) {
      if (node.nodeValue !== next.nodeValue) node.nodeValue = next.nodeValue;
      return node;
    }
    // 保留已挂载且内容一致的鹈鹕 Shadow DOM 舞台，避免轮询更新行状态时反复 DOMParser 重建。
    if (node.hasAttribute("data-pelican-stage") &&
        next.hasAttribute("data-pelican-stage") &&
        node.getAttribute("data-pelican-stage") === next.getAttribute("data-pelican-stage") &&
        node.getAttribute("data-pelican-hash") === next.getAttribute("data-pelican-hash")) {
      return node;
    }
    if (node.isEqualNode(next)) return node;

    var oldAttrs = Array.from(node.attributes);
    for (var i = 0; i < oldAttrs.length; i++) {
      var oldName = oldAttrs[i].name;
      if (oldName === "data-mounted-key") continue;
      if (!next.hasAttribute(oldName)) node.removeAttribute(oldName);
    }
    var newAttrs = next.attributes;
    for (var j = 0; j < newAttrs.length; j++) {
      var attr = newAttrs[j];
      if (node.getAttribute(attr.name) !== attr.value) node.setAttribute(attr.name, attr.value);
    }
    if (node instanceof HTMLInputElement) {
      node.checked = next.checked;
      node.disabled = next.disabled;
    } else if (node instanceof HTMLButtonElement) {
      node.disabled = next.disabled;
    }

    var oldChildren = Array.from(node.childNodes);
    var newChildren = Array.from(next.childNodes);
    for (var k = 0; k < newChildren.length; k++) {
      if (oldChildren[k]) patchDOMNode(oldChildren[k], newChildren[k]);
      else node.appendChild(newChildren[k]);
    }
    for (var m = newChildren.length; m < oldChildren.length; m++) {
      oldChildren[m].remove();
    }
    return node;
  }

  function renderKeyedList(container, items, renderRowHTML, emptyText) {
    var prev = renderedLists.get(container) || { rows: new Map(), empty: "" };
    if (!items.length) {
      var emptyHTML = '<div class="empty">' + esc(emptyText) + "</div>";
      if (prev.empty !== emptyHTML) container.innerHTML = emptyHTML;
      renderedLists.set(container, { rows: new Map(), empty: emptyHTML });
      return false;
    }
    var nextRows = new Map();
    for (var i = 0; i < items.length; i++) {
      var item = items[i];
      var html = renderRowHTML(item);
      var existing = prev.rows.get(item.id);
      if (existing && existing.html === html) {
        nextRows.set(item.id, existing);
      } else {
        var freshNode = parseRowNode(html);
        var patched = existing ? patchDOMNode(existing.node, freshNode) : freshNode;
        nextRows.set(item.id, { html: html, node: patched });
      }
    }
    renderedLists.set(container, { rows: nextRows, empty: "" });

    var kept = new Set();
    nextRows.forEach(function (entry) { kept.add(entry.node); });
    var cursor = container.firstChild;
    function dropStale() {
      while (cursor && !kept.has(cursor)) {
        var sibling = cursor.nextSibling;
        cursor.remove();
        cursor = sibling;
      }
    }
    nextRows.forEach(function (entry) {
      dropStale();
      if (entry.node === cursor) cursor = cursor.nextSibling;
      else container.insertBefore(entry.node, cursor);
    });
    dropStale();
    return true;
  }

  function renderAccountCell(a, isOpen) {
    var plan = planBadgeInfo(a.plan_type);
    var tags = '<span class="tag mono">#' + esc(a.id) + "</span>" +
      '<span class="tag mono">P' + esc(a.priority || 0) + "</span>";
    if (plan) {
      tags += '<span class="tag ' + esc(plan.cls) + '">' + esc(plan.label) + "</span>";
    }
    if (a.disabled) {
      tags += '<span class="tag warn">已停用</span>';
    } else if (a.unavailable) {
      var tip = a.status_message || "宿主标记当前不可调度";
      if (a.next_retry_after) tip += "\n预计恢复：" + fmtTime(a.next_retry_after, false);
      tags += '<span class="tag warn" data-tip="' + esc(tip) + '">冷却/不可调度</span>';
    }
    var emailLine = a.email && a.email !== a.name ? '<div class="sub-email mono">' + esc(a.email) + "</div>" : "";
    return '<div class="credential">' +
      '<button class="toggle" type="button" data-toggle-row="' + esc(a.id) + '" aria-expanded="' + Boolean(isOpen) + '">' +
      icon("chevron-right", "chev") + '<span class="name">' + esc(a.name) + "</span></button>" +
      emailLine +
      '<div class="tags">' + tags + "</div></div>";
  }

  function renderActionCell(test, a) {
    if (a.running) {
      var progText = a.running.total > 1 ? (" " + (a.running.done || 0) + "/" + a.running.total) : "";
      if (a.running.test === test) {
        if (a.running.cancelling) {
          return '<button class="btn danger compact" type="button" disabled>' +
            icon("loader-circle", "spin") + '<span class="mono">停止中</span></button>';
        }
        if (a.running.queued) {
          return '<button class="btn queued compact" type="button" data-cancel-acct="' + esc(a.id) + '" ' +
            (state.busyAction ? "disabled" : "") + ' data-tip="等待并发槽位中，点击可取消">' +
            icon("clock") + '<span>排队中</span></button>';
        }
        return '<button class="btn danger compact" type="button" data-cancel-acct="' + esc(a.id) + '" ' +
          (state.busyAction ? "disabled" : "") + ' data-tip="点击中断该账号正在进行的评测">' +
          icon("loader-circle", "spin") + '<span class="mono">停止' + progText + "</span></button>";
      }
      return '<button class="btn ghost compact" type="button" disabled data-tip="正在进行其他测试">' +
        icon("loader-circle", "spin") + "<span>忙碌</span></button>";
    }
    var blocker = accountBlocker(a);
    return '<button class="btn compact" type="button" data-run-acct="' + esc(a.id) + '" data-run-test="' + esc(test) + '" ' +
      (blocker || state.busyAction ? 'disabled data-tip="' + esc(blocker || "操作提交中") + '"' : "") + ">" +
      icon("play") + "<span>测试</span></button>";
  }

  // ==================== 1. 糖果题渲染 ====================
  var CANDY_STATUS = {
    correct: ["ok", "circle-check", "答对"],
    wrong: ["bad", "circle-x", "答错"],
    failed: ["err", "circle-alert", "出错"],
    skipped: ["skip", "ban", "已跳过"]
  };

  function candyVerdictHTML(r) {
    var st = CANDY_STATUS[r && r.status] || CANDY_STATUS.failed;
    return '<span class="verdict ' + st[0] + '">' + icon(st[1]) + st[2] + "</span>";
  }

  function candyScopeMatches(r) {
    var curModel = $("candy-model").value;
    var curEffort = $("candy-effort").value || "none";
    return r.model === curModel && (r.effort || "none") === curEffort;
  }

  function renderCandyRowHTML(a) {
    var recs = a.candies || [];
    var last = recs.length ? recs[recs.length - 1] : null;
    var graded = recs.filter(function (r) { return candyScopeMatches(r) && (r.status === "correct" || r.status === "wrong"); });
    var correctCount = graded.filter(function (r) { return r.status === "correct"; }).length;
    var rateHTML = graded.length
      ? '<div class="rate"><b class="mono">' + Math.round((correctCount / graded.length) * 100) + '%</b><small class="mono">' + correctCount + "/" + graded.length + "</small></div>"
      : '<span class="none">—</span>';

    var marksHTML = '<div class="marks">' + recs.map(function (r) {
      var st = CANDY_STATUS[r.status] || CANDY_STATUS.failed;
      var dim = candyScopeMatches(r) ? "" : " dim";
      return '<button class="mark-hit" type="button" data-candy-tip="1" data-acct="' + esc(a.id) + '" data-rec="' + esc(r.id) + '">' +
        icon(st[1], "mark " + st[0] + dim) + "</button>";
    }).join("") + "</div>";

    var latestHTML = last
      ? '<div class="latest-top">' + candyVerdictHTML(last) + metricHTML("astroid", "模型", modelDisplay(last.model, last.effort)) + "</div>" +
        '<div class="metrics">' + usageMetricsHTML(last) + "</div>"
      : '<span class="none">尚未测试</span>';

    var isOpen = state.expanded.candy.has(a.id);
    var historyHTML = "";
    if (isOpen) {
      var cards = recs.slice().reverse().map(function (r) {
        var ansKey = a.id + ":" + r.id;
        var expanded = state.expandedAnswers.has(ansKey);
        var bodyContent = r.error ? esc(r.error) : renderMarkdown(r.answer || "");
        return '<article class="history-card">' +
          '<div class="history-card-head"><div class="result-meta">' +
            metricHTML("calendar", "时间", fmtTime(r.time)) +
            metricHTML("astroid", "模型", modelDisplay(r.model, r.effort)) +
          '</div><div class="metrics">' + usageMetricsHTML(r) + "</div></div>" +
          '<div class="history-card-body"><div class="answer-box ' + (expanded ? "expanded" : "") + '">' +
            '<div class="answer-head">' + candyVerdictHTML(r) +
              '<button class="answer-toggle" type="button" data-toggle-answer="' + esc(ansKey) + '">' +
                icon("chevron-right", "chev") + "<span>" + (expanded ? "收起回答" : "展开完整回答") + "</span></button>" +
            "</div>" +
            '<div class="answer-content ' + (r.error ? "error" : "markdown") + '">' + bodyContent + "</div>" +
          "</div></div></article>";
      }).join("");
      historyHTML = '<div class="history-panel"><div class="history-title">最近 ' + recs.length + ' 次糖果题记录（点击展开查看完整推导）</div>' +
        '<div class="result-history">' + (cards || '<div class="none">暂无记录</div>') + "</div></div>";
    }

    return '<div class="row ' + (isOpen ? "open" : "") + '">' +
      '<div class="list-row row-main candy-grid" data-row-acct="' + esc(a.id) + '" data-row-test="candy">' +
        '<label class="select-cell"><input type="checkbox" data-select-acct="' + esc(a.id) + '" data-select-test="candy" ' +
          (state.selected.candy.has(a.id) ? "checked " : "") + (isAccountRunnable(a) ? "" : "disabled") + "></label>" +
        renderAccountCell(a, isOpen) +
        '<div class="latest">' + latestHTML + "</div>" +
        "<div>" + rateHTML + "</div>" +
        "<div>" + marksHTML + "</div>" +
        "<div>" + renderActionCell("candy", a) + "</div>" +
      "</div>" + historyHTML + "</div>";
  }

  function renderCandyTab() {
    var curModel = $("candy-model").value;
    var curEffort = $("candy-effort").value || "none";
    $("candy-rate-scope").textContent = "正确率按 " + modelDisplay(curModel, curEffort) + " 统计";

    var vis = visibleAccounts();
    var targets = batchTargets("candy");
    var selCount = state.selected.candy.size;
    $("candy-batch-label").textContent = state.busyAction ? "提交中…" : (selCount > 0 ? "测试所选 (" + targets.length + ")" : "测试全部 (" + targets.length + ")");
    $("candy-run-batch").disabled = !state.runtimeHealthy || state.busyAction || targets.length === 0;
    $("candy-clear-tab").disabled = !state.runtimeHealthy || state.busyAction || !state.accounts.some(function (a) { return (a.candies || []).length > 0; });

    var runnableVis = vis.filter(isAccountRunnable);
    $("candy-select-all").checked = runnableVis.length > 0 && runnableVis.every(function (a) { return state.selected.candy.has(a.id); });
    $("candy-select-all").disabled = runnableVis.length === 0;

    renderKeyedList($("candy-rows"), vis, renderCandyRowHTML, emptyAccountsMessage());
  }

  // ==================== 2. 指纹检测渲染 ====================
  function normFpModel(m) {
    var id = String(m || "").trim().toLowerCase().split("/").pop();
    var aliases = (state.fingerprintConfig && state.fingerprintConfig.aliases) || {};
    return Object.prototype.hasOwnProperty.call(aliases, id) ? aliases[id] : id;
  }

  function fpComparison(r) {
    var a = r && r.attribution;
    if (!a || (r.status !== "completed" && r.status !== "partial")) {
      return { tone: "", symbol: "fingerprint", label: "" };
    }
    if (a.decision === "not_model") {
      return { tone: "warn", symbol: "circle-alert", label: "序列不像语言模型" };
    }
    return normFpModel(r.model) === normFpModel(a.prediction)
      ? { tone: "ok", symbol: "circle-check", label: "与测试模型一致" }
      : { tone: "warn", symbol: "shuffle", label: "与测试模型不一致" };
  }

  function fpOutcomeHTML(r, prog) {
    if (prog && prog.test === "fingerprint") {
      if (prog.queued && !prog.cancelling) {
        return '<div class="outcome"><span class="outcome-icon">' + icon("clock") + '</span>' +
          '<div class="outcome-copy"><div class="outcome-title">排队等待并发槽位…</div>' +
          '<div class="outcome-detail">批量评测按并发上限自动顺序执行</div></div></div>';
      }
      return '<div class="outcome"><span class="outcome-icon">' + icon("loader-circle", "spin") + '</span>' +
        '<div class="outcome-copy"><div class="outcome-title">' + (prog.cancelling ? "正在停止" : "正在采样挑战") +
        ' <span class="mono">' + (prog.done || 0) + "/" + (prog.total || 3) + "</span></div>" +
        '<progress class="collection-progress" value="' + (prog.done || 0) + '" max="' + (prog.total || 3) + '"></progress></div></div>';
    }
    if (!r) {
      return '<span class="none">尚未测试</span>';
    }
    if (r.status === "failed" || r.status === "cancelled" || r.status === "skipped" || !r.attribution) {
      var map = {
        failed: ["bad", "circle-x", "检测失败", r.error || "查看详情"],
        cancelled: ["", "circle-pause", "检测已停止", ""],
        skipped: ["", "ban", "已跳过", r.error || "不支持所选模型"]
      }[r.status] || ["bad", "circle-alert", "无结果", r.error || ""];
      return '<div class="outcome ' + map[0] + '"><span class="outcome-icon">' + icon(map[1]) + '</span>' +
        '<div class="outcome-copy"><div class="outcome-title">' + esc(map[2]) + "</div>" +
        (map[3] ? '<div class="outcome-detail">' + esc(map[3]) + "</div>" : "") + "</div></div>";
    }
    var cmp = fpComparison(r);
    var a = r.attribution;
    if (a.decision === "not_model") {
      return '<div class="outcome warn"><span class="outcome-icon">' + icon("circle-alert") + '</span>' +
        '<div class="outcome-copy"><div class="outcome-title">' + esc(cmp.label) + '</div>' +
        '<div class="outcome-detail">相邻数字步长特征不符合语言模型，未生成归因排名</div></div></div>';
    }
    var probHTML = a.probability != null ? '<span class="verdict ' + cmp.tone + ' mono">' + fmtPercent(a.probability) + "</span>" : "";
    return '<div class="outcome ' + cmp.tone + '"><span class="outcome-icon">' + icon(cmp.symbol) + '</span>' +
      '<div class="outcome-copy"><div class="outcome-title"><span class="mono">' + esc(a.prediction_name || a.prediction) + "</span>" + probHTML + "</div>" +
      '<div class="outcome-detail">' + esc(cmp.label) + " · 家族 " + esc(a.family_prediction_name || "-") +
      (r.status === "partial" ? " · 部分样本有效" : "") + "</div></div></div>";
  }

  function renderFingerprintRowHTML(a) {
    var recs = a.fingerprints || [];
    var last = recs.length ? recs[recs.length - 1] : null;
    var isOpen = state.expanded.fingerprint.has(a.id);
    var historyHTML = "";
    if (isOpen) {
      var cards = recs.slice().reverse().map(function (r) {
        return '<article class="history-card">' +
          '<div class="history-card-head"><div class="result-meta">' +
            metricHTML("calendar", "时间", fmtTime(r.time)) +
            metricHTML("astroid", "模型", modelDisplay(r.model, r.effort)) +
          '</div><div class="metrics">' + usageMetricsHTML(r) + "</div></div>" +
          '<div class="history-card-body">' + fpOutcomeHTML(r, null) +
            '<button class="btn ghost compact" type="button" data-fp-detail="' + esc(r.id) + '" data-fp-acct="' + esc(a.id) + '">' +
              icon("chart") + "<span>详情</span></button>" +
          "</div></article>";
      }).join("");
      historyHTML = '<div class="history-panel"><div class="history-title">历史指纹归因记录</div>' +
        '<div class="result-history">' + (cards || '<div class="none">暂无记录</div>') + "</div></div>";
    }

    var resultCell = fpOutcomeHTML(last, a.running);
    if (last && !a.running) {
      resultCell = '<div style="display:flex;align-items:center;justify-content:space-between;gap:8px;">' +
        resultCell +
        '<button class="btn ghost compact" type="button" data-fp-detail="' + esc(last.id) + '" data-fp-acct="' + esc(a.id) + '">' +
        icon("chart") + "<span>详情</span></button></div>";
    }

    return '<div class="row ' + (isOpen ? "open" : "") + '">' +
      '<div class="list-row row-main fingerprint-grid" data-row-acct="' + esc(a.id) + '" data-row-test="fingerprint">' +
        '<label class="select-cell"><input type="checkbox" data-select-acct="' + esc(a.id) + '" data-select-test="fingerprint" ' +
          (state.selected.fingerprint.has(a.id) ? "checked " : "") + (isAccountRunnable(a) ? "" : "disabled") + "></label>" +
        renderAccountCell(a, isOpen) +
        "<div>" + resultCell + "</div>" +
        '<div class="mono" style="font-size:12px;color:var(--muted);">' + esc((a.running && a.running.model) || (last && modelDisplay(last.model, last.effort)) || "—") + "</div>" +
        '<div class="mono" style="font-size:12px;color:var(--muted);">' + esc(last ? fmtTime(last.time, false) : "—") + "</div>" +
        "<div>" + renderActionCell("fingerprint", a) + "</div>" +
      "</div>" + historyHTML + "</div>";
  }

  function renderFingerprintTab() {
    var vis = visibleAccounts();
    var targets = batchTargets("fingerprint");
    var selCount = state.selected.fingerprint.size;
    var reqCount = (state.fingerprintConfig && state.fingerprintConfig.requests) || 3;
    $("fingerprint-batch-label").textContent = state.busyAction ? "提交中…" : (selCount > 0 ? "测试所选 (" + targets.length + ")" : "测试全部 (" + targets.length + ")");
    $("fingerprint-run-batch").disabled = !state.runtimeHealthy || state.busyAction || targets.length === 0;
    $("fingerprint-clear-tab").disabled = !state.runtimeHealthy || state.busyAction || !state.accounts.some(function (a) { return (a.fingerprints || []).length > 0; });
    $("fingerprint-cost").textContent = "每个账号随机抽取 " + reqCount + " 道数字挑战（预计共 " + (targets.length * reqCount) + " 次请求）";

    var runnableVis = vis.filter(isAccountRunnable);
    $("fingerprint-select-all").checked = runnableVis.length > 0 && runnableVis.every(function (a) { return state.selected.fingerprint.has(a.id); });
    $("fingerprint-select-all").disabled = runnableVis.length === 0;

    renderKeyedList($("fingerprint-rows"), vis, renderFingerprintRowHTML, emptyAccountsMessage());
  }

  function openFingerprintModal(acctID, recID) {
    var acct = state.accounts.find(function (a) { return a.id === acctID; });
    var rec = acct && (acct.fingerprints || []).find(function (r) { return r.id === recID; });
    if (!rec) return;

    var cmp = fpComparison(rec);
    var a = rec.attribution;
    var body = '<div class="result-meta" style="margin-bottom:14px;">' +
      '<span class="tag mono">' + esc(acct.name) + "</span>" +
      metricHTML("astroid", "测试模型", modelDisplay(rec.model, rec.effort)) +
      metricHTML("calendar", "测试时间", fmtTime(rec.time)) +
      usageMetricsHTML(rec) + "</div>";

    if (a && a.decision !== "not_model") {
      body += '<dl class="fingerprint-summary">' +
        "<div><dt>" + icon(cmp.symbol) + esc(cmp.label || "最接近模型") + '</dt><dd class="mono">' + esc(a.prediction_name || a.prediction) +
          (a.probability != null ? ' <small class="verdict ' + cmp.tone + '">' + fmtPercent(a.probability) + "</small>" : "") + "</dd></div>" +
        "<div><dt>预测模型家族</dt><dd>" + esc(a.family_prediction_name || "-") + "</dd></div>" +
        '<div><dt>有效挑战数</dt><dd class="mono">' + esc(a.used_outputs) + " / " + esc((state.fingerprintConfig && state.fingerprintConfig.requests) || 3) + "</dd></div>" +
        "</dl>";

      var candidates = a.results || [];
      if (candidates.length > 0) {
        body += '<h3 style="font-size:13.5px;margin:14px 0 8px;">候选参考库模型排行（Top ' + candidates.length + "）</h3>" +
          '<div class="fingerprint-ranking">' +
          candidates.map(function (c, idx) {
            var pct = c.probability != null ? Math.max(0, Math.min(100, c.probability * 100)) : 0;
            return '<div class="fingerprint-rank">' +
              '<span class="mono" style="color:var(--muted);">' + String(idx + 1).padStart(2, "0") + "</span>" +
              '<span class="mono">' + esc(c.display_name || c.model) + "</span>" +
              '<div class="fingerprint-bar"><span style="width:' + pct.toFixed(1) + '%"></span></div>' +
              '<span class="mono" style="text-align:right;">' + (c.probability != null ? fmtPercent(c.probability) : c.score.toFixed(2)) + "</span>" +
              "</div>";
          }).join("") + "</div>";
      } else {
        body += '<p style="color:var(--muted);font-size:12.5px;margin-top:10px;">该条较早记录为节省快照体积仅保留归因摘要，未内联完整候选排行与样本明细。</p>';
      }
    } else {
      body += fpOutcomeHTML(rec, null);
    }

    if (rec.error) {
      body += '<p style="color:var(--danger-ink);margin-top:10px;">' + esc(rec.error) + "</p>";
    }

    var samples = rec.samples || [];
    if (samples.length > 0) {
      body += '<h3 style="font-size:13.5px;margin:18px 0 8px;">采样挑战明细</h3>' +
        samples.map(function (s, idx) {
          return '<details class="fingerprint-sample">' +
            "<summary>" + icon("chevron-right", "chev") + "挑战 " + (idx + 1) +
            ' <span class="mono" style="color:var(--muted);font-weight:400;">解析到 ' + s.parsed_numbers + " / " + s.expected_count + " 个整数" +
            (s.attempts > 1 ? " · 重试 " + (s.attempts - 1) + " 次" : "") + "</span>" +
            '<span class="verdict ' + (s.accepted ? "ok" : "err") + '">' + (s.accepted ? "有效" : "未计入") + "</span></summary>" +
            (s.instructions ? '<div style="margin-top:8px;font-size:12px;color:var(--muted);">开发者指令：</div><pre>' + esc(s.instructions) + "</pre>" : "") +
            '<div style="margin-top:8px;font-size:12px;color:var(--muted);">提示词：</div><pre>' + esc(s.prompt || "") + "</pre>" +
            (s.text ? '<div style="margin-top:8px;font-size:12px;color:var(--muted);">模型输出序列：</div><pre class="mono">' + esc(s.text) + "</pre>" : "") +
            (s.error ? '<p style="color:var(--danger-ink);font-size:12px;">' + esc(s.error) + "</p>" : "") +
            "</details>";
        }).join("");
    }

    $("dialog-fingerprint-body").innerHTML = body;
    $("dialog-fingerprint").showModal();
  }

  // ==================== 3. 画鹈鹕与安全 Shadow DOM 舞台渲染 ====================
  var PELICAN_STATUS = {
    completed: ["ok", "circle-check", "已生成"],
    failed: ["err", "circle-alert", "未生成"],
    skipped: ["skip", "ban", "已跳过"]
  };

  function pelicanVerdictHTML(r) {
    var st = PELICAN_STATUS[r && r.status] || PELICAN_STATUS.failed;
    return '<span class="verdict ' + st[0] + '">' + icon(st[1]) + st[2] + "</span>";
  }

  function variantLabel(id) {
    var found = state.pelicanVariants.find(function (v) { return v.id === id; });
    return found ? found.label : (id || "-");
  }

  function hashText(str) {
    var h = 2166136261;
    for (var i = 0; i < str.length; i++) {
      h ^= str.charCodeAt(i);
      h = Math.imul(h, 16777619);
    }
    return (h >>> 0).toString(36) + "-" + str.length;
  }

  // 在隔离 ShadowRoot 内安全挂载模型生成的 HTML/SVG（剥离一切脚本、事件属性与外部网络资源，完全符合宿主 CSP default-src 'none'）
  function mountPelicanShadowStage(hostEl, rawHTML, freeze) {
    if (!hostEl || !rawHTML) return;
    var key = hashText(rawHTML) + (freeze ? ":frozen" : ":live");
    if (hostEl.dataset.mountedKey === key && hostEl.shadowRoot) return;
    hostEl.dataset.mountedKey = key;

    var parser = new DOMParser();
    var doc = parser.parseFromString(rawHTML, "text/html");

    var forbiddenTags = ["script", "iframe", "frame", "frameset", "object", "embed", "applet", "base", "meta", "link", "form"];
    forbiddenTags.forEach(function (tag) {
      doc.querySelectorAll(tag).forEach(function (el) { el.remove(); });
    });

    var styles = [];
    doc.querySelectorAll("style").forEach(function (styleEl) {
      var css = String(styleEl.textContent || "")
        .replace(/@import\b[^;]+;?/gi, "")
        .replace(/url\s*\(\s*['"]?\s*(?:https?:|\/\/)[^)]*\)/gi, "none")
        .replace(/\b(html|body)\b/g, ".pelican-root");
      styles.push(css);
      styleEl.remove();
    });

    doc.querySelectorAll("*").forEach(function (el) {
      Array.from(el.attributes).forEach(function (attr) {
        var name = attr.name.toLowerCase();
        var val = String(attr.value || "").trim();
        if (name.indexOf("on") === 0) {
          el.removeAttribute(attr.name);
          return;
        }
        if ((name === "src" || name === "href" || name === "xlink:href") &&
            val && !val.startsWith("#") && !val.startsWith("data:")) {
          el.removeAttribute(attr.name);
        }
      });
    });

    var shadow = hostEl.shadowRoot || hostEl.attachShadow({ mode: "open" });
    var baseCSS = ":host { display:block; width:800px; height:600px; overflow:hidden; background:#ffffff; color:#0f172a; position:relative; }\n" +
      ".pelican-root { width:800px; height:600px; margin:0; padding:0; overflow:hidden; position:relative; display:flex; align-items:center; justify-content:center; }\n" +
      ".pelican-root > svg { max-width:100%; max-height:100%; width:100%; height:100%; display:block; }\n";
    if (freeze) {
      baseCSS += "*, *::before, *::after { animation-play-state: paused !important; animation-delay: -1s !important; transition: none !important; }\n";
    }

    shadow.innerHTML = "";
    var styleNode = document.createElement("style");
    styleNode.textContent = baseCSS + styles.join("\n");
    shadow.appendChild(styleNode);

    var rootDiv = document.createElement("div");
    rootDiv.className = "pelican-root";
    if (doc.body && doc.body.childNodes.length > 0) {
      Array.from(doc.body.childNodes).forEach(function (n) {
        rootDiv.appendChild(n.cloneNode(true));
      });
    } else if (doc.documentElement) {
      rootDiv.appendChild(doc.documentElement.cloneNode(true));
    }
    shadow.appendChild(rootDiv);

    if (freeze) {
      shadow.querySelectorAll("svg").forEach(function (svg) {
        try {
          if (typeof svg.setCurrentTime === "function") svg.setCurrentTime(1);
          if (typeof svg.pauseAnimations === "function") svg.pauseAnimations();
        } catch (_) {}
      });
    }
  }

  function hydratePelicanStages(root) {
    var recordMap = new Map();
    state.accounts.forEach(function (a) {
      (a.pelicans || []).forEach(function (r) {
        if (r.html) recordMap.set(a.id + ":" + r.id, r.html);
      });
    });
    (root || document).querySelectorAll("[data-pelican-stage]").forEach(function (el) {
      var key = el.getAttribute("data-pelican-stage");
      var freeze = el.getAttribute("data-pelican-freeze") === "1";
      var html = recordMap.get(key);
      if (html) mountPelicanShadowStage(el, html, freeze);
    });
  }

  function pelicanPreviewBoxHTML(acctID, r) {
    if (!r) return '<span class="none">—</span>';
    if (r.error || !r.html) {
      var tip = r.error || (r.has_html ? "历史记录较大，缩略图已省略" : "无画面");
      var st = PELICAN_STATUS[r.status] || PELICAN_STATUS.failed;
      return '<div class="preview" data-tip="' + esc(tip) + '">' + icon(st[1]) + "</div>";
    }
    var stageKey = acctID + ":" + r.id;
    return '<div class="preview">' +
      '<div class="pelican-shadow-host" data-pelican-stage="' + esc(stageKey) + '" data-pelican-hash="' + esc(hashText(r.html)) + '" data-pelican-freeze="1"></div>' +
      '<button class="preview-open" type="button" data-open-pelican="' + esc(r.id) + '" data-pelican-acct="' + esc(acctID) + '" aria-label="点击放大播放鹈鹕动画"></button>' +
      "</div>";
  }

  function renderPelicanRowHTML(a) {
    var recs = a.pelicans || [];
    var last = recs.length ? recs[recs.length - 1] : null;
    var latestHTML = last
      ? '<div class="latest-top">' + pelicanVerdictHTML(last) +
          metricHTML("astroid", "模型", modelDisplay(last.model, last.effort)) +
          metricHTML("layers", "版本", last.variant === "all-in-one" ? "多合一版" : "原版") + "</div>" +
        '<div class="metrics">' + usageMetricsHTML(last) + "</div>" +
        (last.error ? '<div style="color:var(--danger-ink);font-size:11.5px;margin-top:3px;">' + esc(last.error) + "</div>" : "")
      : '<span class="none">尚未测试</span>';

    var isOpen = state.expanded.pelican.has(a.id);
    var historyHTML = "";
    if (isOpen) {
      var cards = recs.slice().reverse().map(function (r) {
        return '<article class="history-card">' +
          '<div class="history-card-head"><div class="result-meta">' +
            metricHTML("calendar", "时间", fmtTime(r.time)) +
            metricHTML("astroid", "模型", modelDisplay(r.model, r.effort)) +
            metricHTML("layers", "版本", r.variant === "all-in-one" ? "多合一版" : "原版") +
          '</div><div class="metrics">' + usageMetricsHTML(r) + "</div></div>" +
          '<div class="history-card-body">' +
            (r.error ? '<div>' + pelicanVerdictHTML(r) + '<p style="color:var(--danger-ink);font-size:12px;margin:6px 0 0;">' + esc(r.error) + "</p></div>" : pelicanPreviewBoxHTML(a.id, r)) +
          "</div></article>";
      }).join("");
      historyHTML = '<div class="history-panel"><div class="history-title">画鹈鹕历史作品集（点击缩略图放大播放动画）</div>' +
        '<div class="result-history">' + (cards || '<div class="none">暂无记录</div>') + "</div></div>";
    }

    return '<div class="row ' + (isOpen ? "open" : "") + '">' +
      '<div class="list-row row-main pelican-grid" data-row-acct="' + esc(a.id) + '" data-row-test="pelican">' +
        '<label class="select-cell"><input type="checkbox" data-select-acct="' + esc(a.id) + '" data-select-test="pelican" ' +
          (state.selected.pelican.has(a.id) ? "checked " : "") + (isAccountRunnable(a) ? "" : "disabled") + "></label>" +
        renderAccountCell(a, isOpen) +
        '<div class="latest">' + latestHTML + "</div>" +
        "<div>" + pelicanPreviewBoxHTML(a.id, last) + "</div>" +
        "<div>" + renderActionCell("pelican", a) + "</div>" +
      "</div>" + historyHTML + "</div>";
  }

  function renderPelicanTab() {
    var vis = visibleAccounts();
    var targets = batchTargets("pelican");
    var selCount = state.selected.pelican.size;
    $("pelican-batch-label").textContent = state.busyAction ? "提交中…" : (selCount > 0 ? "测试所选 (" + targets.length + ")" : "测试全部 (" + targets.length + ")");
    $("pelican-run-batch").disabled = !state.runtimeHealthy || state.busyAction || targets.length === 0;
    $("pelican-clear-tab").disabled = !state.runtimeHealthy || state.busyAction || !state.accounts.some(function (a) { return (a.pelicans || []).length > 0; });

    var runnableVis = vis.filter(isAccountRunnable);
    $("pelican-select-all").checked = runnableVis.length > 0 && runnableVis.every(function (a) { return state.selected.pelican.has(a.id); });
    $("pelican-select-all").disabled = runnableVis.length === 0;

    var container = $("pelican-rows");
    if (renderKeyedList(container, vis, renderPelicanRowHTML, emptyAccountsMessage())) {
      hydratePelicanStages(container);
    }
  }

  function openPelicanModal(acctID, recID) {
    var acct = state.accounts.find(function (a) { return a.id === acctID; });
    var rec = acct && (acct.pelicans || []).find(function (r) { return r.id === recID; });
    if (!rec || !rec.html) return;

    state.activePelicanModalHTML = rec.html;
    state.showingPelicanCode = false;
    $("dialog-pelican-toggle-code").querySelector("span:last-child").textContent = "查看源码";

    var scale = Math.min(0.95, Math.max(0.35, (Math.min(window.innerWidth - 64, 820)) / 800));
    var bodyEl = $("dialog-pelican-body");
    bodyEl.innerHTML =
      '<div class="result-meta" style="margin-bottom:12px;">' +
        '<span class="tag mono">' + esc(acct.name) + "</span>" +
        metricHTML("astroid", "模型", modelDisplay(rec.model, rec.effort)) +
        metricHTML("layers", "版本", variantLabel(rec.variant)) +
        metricHTML("calendar", "时间", fmtTime(rec.time)) +
        usageMetricsHTML(rec) +
      "</div>" +
      '<div id="pelican-live-wrap" class="pelican-modal-stage" style="--preview-scale:' + scale.toFixed(3) + ';">' +
        '<div id="pelican-live-host" class="pelican-shadow-host"></div>' +
      "</div>" +
      '<pre id="pelican-code-pre" class="pelican-code-view mono" hidden>' + esc(rec.html) + "</pre>";

    $("dialog-pelican").showModal();
    mountPelicanShadowStage($("pelican-live-host"), rec.html, false);
  }

  // ==================== 4. 传输与设置面板 ====================
  function headersToText(h) {
    return Object.keys(h || {}).sort().map(function (k) { return k + ": " + h[k]; }).join("\n");
  }

  function textToHeaders(text) {
    var out = {};
    String(text || "").split("\n").forEach(function (line) {
      line = line.trim();
      if (!line) return;
      var idx = line.indexOf(":");
      if (idx <= 0) throw new Error('附加请求头格式应为 "Name: value"：' + line);
      out[line.slice(0, idx).trim()] = line.slice(idx + 1).trim();
    });
    return out;
  }

  function parseCustomModelsText(text) {
    return String(text || "").split(/[\n,]+/).map(function (s) { return s.trim(); }).filter(Boolean);
  }

  function fillConfigForm(cfg) {
    state.savedConfig = Object.assign({}, state.savedConfig, cfg || {});
    var form = $("config-form");
    form.proxy_override.value = state.savedConfig.proxy_override || "";
    form.dial_timeout_seconds.value = state.savedConfig.dial_timeout_seconds ?? 15;
    form.response_header_timeout_seconds.value = state.savedConfig.response_header_timeout_seconds ?? 0;
    form.idle_conn_timeout_seconds.value = state.savedConfig.idle_conn_timeout_seconds ?? 90;
    form.max_idle_conns_per_host.value = state.savedConfig.max_idle_conns_per_host ?? 32;
    form.codex_responses_url.value = state.savedConfig.codex_responses_url || "https://chatgpt.com/backend-api/codex/responses";
    form.codex_models_url.value = state.savedConfig.codex_models_url || "https://chatgpt.com/backend-api/codex/models";
    form.custom_models.value = (state.savedConfig.custom_models || []).join(", ");
    form.extra_headers.value = headersToText(state.savedConfig.extra_headers);
    form.test_url.value = state.savedConfig.test_url || "https://chatgpt.com/";
    form.insecure_skip_verify.checked = Boolean(state.savedConfig.insecure_skip_verify);
    $("dirty-badge").hidden = true;
    syncModelDropdowns();
  }

  function collectBaseConfigFromSaved() {
    return {
      proxy_override: state.savedConfig.proxy_override || "",
      dial_timeout_seconds: Number(state.savedConfig.dial_timeout_seconds || 15),
      response_header_timeout_seconds: Number(state.savedConfig.response_header_timeout_seconds || 0),
      idle_conn_timeout_seconds: Number(state.savedConfig.idle_conn_timeout_seconds || 90),
      max_idle_conns_per_host: Number(state.savedConfig.max_idle_conns_per_host || 32),
      extra_headers: state.savedConfig.extra_headers || {},
      insecure_skip_verify: Boolean(state.savedConfig.insecure_skip_verify),
      test_url: state.savedConfig.test_url || "https://chatgpt.com/",
      codex_responses_url: state.savedConfig.codex_responses_url || "https://chatgpt.com/backend-api/codex/responses",
      codex_models_url: state.savedConfig.codex_models_url || "https://chatgpt.com/backend-api/codex/models",
      custom_models: state.savedConfig.custom_models || []
    };
  }

  function collectConfigFromForm() {
    var form = $("config-form");
    return {
      proxy_override: form.proxy_override.value.trim(),
      dial_timeout_seconds: Number(form.dial_timeout_seconds.value),
      response_header_timeout_seconds: Number(form.response_header_timeout_seconds.value),
      idle_conn_timeout_seconds: Number(form.idle_conn_timeout_seconds.value),
      max_idle_conns_per_host: Number(form.max_idle_conns_per_host.value),
      codex_responses_url: form.codex_responses_url.value.trim(),
      codex_models_url: form.codex_models_url.value.trim(),
      custom_models: parseCustomModelsText(form.custom_models.value),
      extra_headers: textToHeaders(form.extra_headers.value),
      test_url: form.test_url.value.trim(),
      insecure_skip_verify: form.insecure_skip_verify.checked
    };
  }

  function renderRuntimeStats() {
    var d = state.statusData || {};
    var fpCfg = d.fingerprint_config || {};
    var fpRev = fpCfg.revision ? String(fpCfg.revision).slice(0, 19) + "…" : "—";
    var fpSummary = fpCfg.models_count
      ? (fpCfg.models_count + " 模型" + (fpCfg.built_at ? " · " + String(fpCfg.built_at).slice(0, 10) : "") + " (" + fpRev + ")")
      : fpRev;
    var items = [
      ["插件进程状态", state.runtimeHealthy ? "运行中 (Healthy)" : (state.runtimeMessage || "未运行")],
      ["HostServices v2", d.host_services ? "已连接" : "未连接"],
      ["宿主持久化 KV", d.kv_available ? "已连接 (Redis)" : "内存模式"],
      ["可评测 OAuth 账号", String(state.accounts.length) + " 个"],
      ["网关转发请求数", fmtNum(d.requests || 0) + " (失败 " + fmtNum(d.failures || 0) + ")"],
      ["活跃代理连接池", String(d.transports || 0) + " 个"],
      ["运行时长", d.uptime_seconds != null ? d.uptime_seconds + " 秒" : "—"],
      ["Dubias 指纹参考库", fpSummary]
    ];
    $("runtime-stats-dl").innerHTML = items.map(function (pair) {
      return '<div class="stat-item"><dt>' + esc(pair[0]) + '</dt><dd class="mono">' + esc(pair[1]) + "</dd></div>";
    }).join("");
  }

  function showSettingsMsg(kind, text) {
    var el = $("settings-msg");
    el.textContent = text || "";
    el.className = "settings-msg" + (kind ? " " + kind : "");
    el.hidden = !text;
  }

  // ==================== 状态同步与指令下发 ====================
  function emptyAccountsMessage() {
    if (!state.statusLoaded) {
      return "正在加载账号与评测记录…";
    }
    if (!state.runtimeHealthy) {
      return "插件进程未启动：请先在 Sub2API 插件管理页面启用本插件，启用后此处会自动展示全部 OpenAI OAuth 账号。";
    }
    if (state.statusData && state.statusData.accounts_error) {
      return "读取账号目录出错：" + state.statusData.accounts_error;
    }
    if (state.accounts.length === 0) {
      return "当前 Sub2API 中还没有处于启用状态的 OpenAI OAuth (Codex) 账号。";
    }
    return "没有符合当前筛选条件（可调度/套餐）的账号。";
  }

  function nextActionID(prefix) {
    return prefix + "-" + Date.now().toString(36) + "-" + Math.random().toString(36).slice(2, 8);
  }

  function sendAction(actionPayload) {
    if (state.busyAction) return Promise.resolve();
    if (!state.runtimeHealthy) {
      showFlash("warning", "请先在插件管理卡片点击「启用」启动插件进程后再执行评测。");
      return Promise.resolve();
    }

    var fullCfg;
    try {
      state.busyAction = true;
      renderVisible();
      var action = Object.assign({
        id: nextActionID(actionPayload.type || "cmd"),
        issued_at_ms: Date.now()
      }, actionPayload);
      fullCfg = Object.assign(collectBaseConfigFromSaved(), { action: action });
    } catch (syncErr) {
      state.busyAction = false;
      renderVisible();
      showFlash("error", "构造操作指令失败：" + (syncErr && syncErr.message ? syncErr.message : String(syncErr)));
      return Promise.resolve();
    }

    return bridge.saveConfig(fullCfg, BRIDGE_TIMEOUT_MS)
      .then(function (normalized) {
        if (normalized) {
          state.savedConfig = Object.assign({}, state.savedConfig, normalized);
        }
        state.busyAction = false;
        renderVisible();
        return refreshStatus({ force: true }).then(function () {
          // 异步冷启动补拉账号或防抖快照合并时，短延迟再拉一次以确保界面立刻看到任务状态。
          if (!anyAccountRunning() && actionPayload.type && actionPayload.type.indexOf("run_") === 0) {
            window.setTimeout(function () { refreshStatus(); }, 450);
          }
        });
      })
      .catch(function (err) {
        state.busyAction = false;
        renderVisible();
        if (window.Sub2ApiPluginBridge && err instanceof window.Sub2ApiPluginBridge.BridgeTimeoutError) {
          showFlash("warning", "等待宿主响应超时（若正在完成二次验证，请完成后点击右上角刷新同步最新状态）。");
          loadSavedConfig();
          return refreshStatus({ force: true });
        }
        showFlash("error", "操作提交失败：" + (err && err.message ? err.message : String(err)));
      });
  }

  var pollTimer = 0;
  var statusSeq = 0;
  var statusInFlight = null;

  function anyAccountRunning() {
    return state.accounts.some(function (a) { return Boolean(a.running); });
  }

  function refreshStatus(options) {
    options = options || {};
    var isManual = Boolean(options.manual);
    var isForce = Boolean(options.force) || isManual;

    if (statusInFlight && !isForce) {
      return statusInFlight;
    }

    window.clearTimeout(pollTimer);
    var seq = ++statusSeq;
    if (isManual) {
      state.manualRefreshing = true;
      renderHeaderAndGlobalControls();
    }

    var req = bridge.status()
      .then(function (res) {
        if (seq !== statusSeq) return;
        state.statusLoaded = true;
        state.runtimeHealthy = Boolean(res && res.healthy);
        state.runtimeMessage = (res && res.message) || "";
        var detail = bridge.parseStatusJSON(res && res.status_json);
        if (detail) {
          state.statusData = detail;
          state.serverRefreshing = Boolean(detail.refreshing);
          state.accounts = Array.isArray(detail.accounts) ? detail.accounts : [];
          if (Array.isArray(detail.models) && detail.models.length > 0) {
            state.models = detail.models;
          }
          if (detail.version) {
            $("plugin-version-badge").textContent = "v" + detail.version;
          }
          if (detail.candy_prompt) {
            $("candy-prompt-text").textContent = detail.candy_prompt.trim();
          }
          if (Array.isArray(detail.pelican_variants) && detail.pelican_variants.length > 0) {
            state.pelicanVariants = detail.pelican_variants;
          }
          if (detail.fingerprint_config) {
            state.fingerprintConfig = detail.fingerprint_config;
          }
          if (detail.last_action && detail.last_action.id && detail.last_action.id !== state.lastSeenActionID) {
            state.lastSeenActionID = detail.last_action.id;
            showFlash(detail.last_action.ok ? "success" : "warning", detail.last_action.message);
          }
          if (detail.storage_error) {
            showFlash("warning", detail.storage_error);
          }
        } else {
          state.statusData = null;
          state.serverRefreshing = false;
          state.accounts = [];
        }

        // 清理已失效的选中账号
        var validIDs = new Set(state.accounts.map(function (a) { return a.id; }));
        ["candy", "fingerprint", "pelican"].forEach(function (t) {
          Array.from(state.selected[t]).forEach(function (id) {
            if (!validIDs.has(id)) state.selected[t].delete(id);
          });
        });

        syncModelDropdowns();
        syncPlanFilterOptions();
        syncPelicanVariantSelect();
        renderVisible();
        scheduleNextPoll();
      })
      .catch(function (err) {
        if (seq !== statusSeq) return;
        state.statusLoaded = true;
        state.runtimeHealthy = false;
        state.serverRefreshing = false;
        state.runtimeMessage = err && err.message ? err.message : "状态查询失败";
        renderVisible();
        scheduleNextPoll();
      })
      .finally(function () {
        if (statusInFlight === req) statusInFlight = null;
        if (isManual) {
          state.manualRefreshing = false;
          renderHeaderAndGlobalControls();
        }
      });

    statusInFlight = req;
    return req;
  }

  function scheduleNextPoll() {
    window.clearTimeout(pollTimer);
    var delay = (anyAccountRunning() || state.serverRefreshing) ? 1500 : 10000;
    pollTimer = window.setTimeout(function () {
      if (document.visibilityState === "visible") {
        refreshStatus();
      } else {
        scheduleNextPoll();
      }
    }, delay);
  }

  function syncPelicanVariantSelect() {
    var opts = state.pelicanVariants.map(function (v) { return [v.id, v.label]; });
    fillSelect($("pelican-variant"), opts, $("pelican-variant").value, "original");
    updatePelicanPromptText();
  }

  function updatePelicanPromptText() {
    var cur = $("pelican-variant").value;
    var found = state.pelicanVariants.find(function (v) { return v.id === cur; }) || state.pelicanVariants[0];
    $("pelican-prompt-text").textContent = (found && found.prompt ? found.prompt : "").trim();
  }

  function renderHeaderAndGlobalControls() {
    var pill = $("runtime-pill");
    if (!state.statusLoaded) {
      pill.className = "verdict";
      pill.innerHTML = icon("loader-circle", "spin") + "加载中…";
      $("inactive-banner").hidden = true;
    } else if (state.runtimeHealthy) {
      var runningCount = 0;
      var queuedCount = 0;
      state.accounts.forEach(function (a) {
        if (a.running) {
          runningCount++;
          if (a.running.queued) queuedCount++;
        }
      });
      pill.className = "verdict ok";
      if (runningCount > 0) {
        var activeCount = runningCount - queuedCount;
        pill.innerHTML = icon("loader-circle", "spin") + (queuedCount > 0
          ? "评测中 (" + activeCount + " 运行 / " + queuedCount + " 排队)"
          : "评测中 (" + runningCount + ")");
      } else if (state.serverRefreshing) {
        pill.innerHTML = icon("loader-circle", "spin") + "同步中…";
      } else {
        pill.innerHTML = icon("circle-check") + "运行中";
      }
      $("inactive-banner").hidden = true;
    } else {
      pill.className = "verdict warn";
      pill.innerHTML = icon("circle-alert") + "未启用";
      $("inactive-banner").hidden = false;
    }

    $("account-count-badge").textContent = visibleAccounts().length + " / " + state.accounts.length;
    $("btn-stop-all").hidden = !anyAccountRunning();
    $("btn-stop-all").disabled = state.busyAction;

    var hasAnyRecord = state.accounts.some(function (a) {
      return (a.candies && a.candies.length) || (a.fingerprints && a.fingerprints.length) || (a.pelicans && a.pelicans.length);
    });
    $("btn-clear-all").disabled = !state.runtimeHealthy || state.busyAction || !hasAnyRecord;

    // 顶部刷新按钮始终走只读 bridge.status()，不因 busyAction 锁死。
    var refreshBtn = $("btn-refresh");
    refreshBtn.disabled = state.manualRefreshing;
    refreshBtn.setAttribute("aria-busy", String(state.manualRefreshing));

    var syncBtn = $("btn-sync-accounts");
    if (syncBtn) {
      var syncing = state.serverRefreshing;
      syncBtn.disabled = !state.runtimeHealthy || state.busyAction || syncing;
      syncBtn.setAttribute("aria-busy", String(syncing));
      syncBtn.querySelector("span:last-child").textContent = syncing ? "同步中…" : "同步账号/模型";
    }
  }

  // 仅渲染当前可见标签页，隐藏标签页在切换时即时渲染，彻底消除轮询期多标签页与隐藏 Shadow DOM 的无效重绘。
  function renderVisible() {
    renderHeaderAndGlobalControls();
    switch (state.activeTab) {
      case "candy":
        renderCandyTab();
        break;
      case "fingerprint":
        renderFingerprintTab();
        break;
      case "pelican":
        renderPelicanTab();
        break;
      case "settings":
        renderRuntimeStats();
        break;
    }
    ensureResize(880);
  }

  function switchTab(tabName) {
    state.activeTab = tabName;
    ["candy", "fingerprint", "pelican", "settings"].forEach(function (t) {
      var active = t === tabName;
      $("tab-" + t).setAttribute("aria-selected", String(active));
      $("panel-" + t).hidden = !active;
    });
    $("filter-bar").hidden = tabName === "settings";
    hideTip();
    renderVisible();
  }

  // ==================== 悬浮提示 (Tooltip & Candy Rich Tip) ====================
  var tipEl = $("tip");
  function showTipFor(target) {
    if (!target) return hideTip();
    if (target.hasAttribute("data-candy-tip")) {
      var acct = state.accounts.find(function (a) { return a.id === target.getAttribute("data-acct"); });
      var rec = acct && (acct.candies || []).find(function (r) { return r.id === target.getAttribute("data-rec"); });
      if (!rec) return hideTip();
      tipEl.className = "tip rich";
      tipEl.innerHTML = '<div class="result-meta">' + candyVerdictHTML(rec) +
        metricHTML("calendar", "时间", fmtTime(rec.time)) +
        metricHTML("astroid", "模型", modelDisplay(rec.model, rec.effort)) + "</div>" +
        '<div class="metrics">' + usageMetricsHTML(rec) + "</div>" +
        '<div style="margin-top:6px;padding-top:6px;border-top:1px solid var(--line);font-size:12px;max-height:90px;overflow:hidden;">' +
        (rec.error ? '<span style="color:var(--danger-ink);">' + esc(rec.error) + "</span>" : renderMarkdown(rec.answer || "")) + "</div>";
    } else {
      var text = target.getAttribute("data-tip");
      if (!text) return hideTip();
      tipEl.className = "tip";
      tipEl.textContent = text;
    }
    tipEl.hidden = false;
    var rect = target.getBoundingClientRect();
    var tipRect = tipEl.getBoundingClientRect();
    var left = Math.min(Math.max(8, rect.left + rect.width / 2 - tipRect.width / 2), window.innerWidth - tipRect.width - 8);
    var top = rect.top - tipRect.height - 8 >= 8 ? rect.top - tipRect.height - 8 : Math.min(window.innerHeight - tipRect.height - 8, rect.bottom + 8);
    tipEl.style.left = left + "px";
    tipEl.style.top = top + "px";
  }

  function hideTip() {
    tipEl.hidden = true;
  }

  // ==================== 事件绑定 ====================
  function bindEvents() {
    ["candy", "fingerprint", "pelican", "settings"].forEach(function (t) {
      $("tab-" + t).addEventListener("click", function () { switchTab(t); });
    });

    $("flash-close").addEventListener("click", function () { showFlash("", ""); });

    $("btn-mask").addEventListener("click", function () {
      state.masked = !state.masked;
      document.body.classList.toggle("masked", state.masked);
      $("btn-mask").innerHTML = icon(state.masked ? "eye" : "eye-off");
    });

    // 顶部刷新：直接读取只读状态快照（免二次验证、不写库、不卡顿）
    $("btn-refresh").addEventListener("click", function () {
      refreshStatus({ manual: true });
    });

    // 主动触发宿主账号全量同步与上游模型目录探测
    var syncBtn = $("btn-sync-accounts");
    if (syncBtn) {
      syncBtn.addEventListener("click", function () {
        sendAction({ type: "refresh_accounts" });
      });
    }

    $("btn-stop-all").addEventListener("click", function () {
      sendAction({ type: "cancel_runs", all: true });
    });

    $("filter-schedulable-only").addEventListener("change", function (e) {
      state.schedulableOnly = e.target.checked;
      renderVisible();
    });

    $("filter-plan").addEventListener("change", function (e) {
      state.planFilter = e.target.value;
      renderVisible();
    });

    $("custom-model-quick").addEventListener("keydown", function (e) {
      if (e.key !== "Enter") return;
      e.preventDefault();
      var val = e.target.value.trim();
      if (!val) return;
      state.extraSessionModels.push(val);
      e.target.value = "";
      syncModelDropdowns();
      if (state.activeTab === "candy") $("candy-model").value = val;
      if (state.activeTab === "pelican") $("pelican-model").value = val;
      if (state.activeTab === "fingerprint" && !/[()]/.test(val)) $("fingerprint-model").value = val;
      renderVisible();
      showFlash("success", "已添加临时测试模型 " + val + "（如需长期保留可在「传输与设置」中保存）");
    });

    // 复制按钮
    document.querySelectorAll(".copy-btn").forEach(function (btn) {
      btn.addEventListener("click", function () {
        var targetEl = $(btn.getAttribute("data-copy-target"));
        var text = targetEl ? targetEl.textContent : "";
        copyText(text, function () {
          btn.innerHTML = icon("check");
          setTimeout(function () { btn.innerHTML = icon("copy"); }, 1400);
        });
      });
    });

    // 清空记录弹窗
    function askClear(target, title) {
      state.pendingClearTarget = target;
      $("confirm-clear-title").textContent = title;
      $("dialog-confirm-clear").returnValue = "";
      $("dialog-confirm-clear").showModal();
    }
    $("btn-clear-all").addEventListener("click", function () { askClear("all", "清空全部三类测试记录？"); });
    $("candy-clear-tab").addEventListener("click", function () { askClear("candy", "清空全部糖果题测试记录？"); });
    $("fingerprint-clear-tab").addEventListener("click", function () { askClear("fingerprint", "清空全部指纹检测记录？"); });
    $("pelican-clear-tab").addEventListener("click", function () { askClear("pelican", "清空全部画鹈鹕记录？"); });

    // 宿主 iframe 为 sandbox="allow-scripts"（无 allow-forms），任何表单提交（含 method="dialog"）都会被浏览器静默拦截且不触发 submit 事件，
    // 因此所有按钮一律使用 type="button" + click 事件。
    document.querySelectorAll("#dialog-confirm-clear [data-dialog-close]").forEach(function (btn) {
      btn.addEventListener("click", function () {
        $("dialog-confirm-clear").close(btn.getAttribute("data-dialog-close"));
      });
    });
    $("dialog-confirm-clear").addEventListener("close", function () {
      if ($("dialog-confirm-clear").returnValue === "confirm" && state.pendingClearTarget) {
        sendAction({ type: "clear_records", target_test: state.pendingClearTarget });
      }
    });

    // 全选框
    ["candy", "fingerprint", "pelican"].forEach(function (t) {
      $(t + "-select-all").addEventListener("change", function (e) {
        visibleAccounts().forEach(function (a) {
          if (e.target.checked && isAccountRunnable(a)) state.selected[t].add(a.id);
          else state.selected[t].delete(a.id);
        });
        renderVisible();
      });
    });

    // 表单批量提交
    $("candy-model").addEventListener("change", renderCandyTab);
    $("candy-effort").addEventListener("change", renderCandyTab);
    ["candy-toolbar", "fingerprint-toolbar", "pelican-toolbar", "config-form"].forEach(function (id) {
      $(id).addEventListener("submit", function (e) { e.preventDefault(); });
    });
    $("candy-run-batch").addEventListener("click", function () {
      var target = buildBatchTargetPayload("candy");
      if (!target) return;
      sendAction(Object.assign({
        type: "run_candy",
        model: $("candy-model").value,
        effort: $("candy-effort").value,
        runs: Math.min(10, Math.max(1, parseInt($("candy-runs").value, 10) || 1))
      }, target));
    });

    $("fingerprint-run-batch").addEventListener("click", function () {
      var target = buildBatchTargetPayload("fingerprint");
      if (!target) return;
      sendAction(Object.assign({
        type: "run_fingerprint",
        model: $("fingerprint-model").value,
        effort: $("fingerprint-effort").value,
        concurrency: Math.min(3, Math.max(1, parseInt($("fingerprint-concurrency").value, 10) || 3))
      }, target));
    });

    $("pelican-variant").addEventListener("change", updatePelicanPromptText);
    $("pelican-run-batch").addEventListener("click", function () {
      var target = buildBatchTargetPayload("pelican");
      if (!target) return;
      sendAction(Object.assign({
        type: "run_pelican",
        model: $("pelican-model").value,
        effort: $("pelican-effort").value,
        variant: $("pelican-variant").value
      }, target));
    });

    // 列表委托事件（单账号测试、取消、展开历史、查看详情、勾选）
    document.addEventListener("change", function (e) {
      var cb = e.target.closest("[data-select-acct]");
      if (!cb) return;
      var id = cb.getAttribute("data-select-acct");
      var test = cb.getAttribute("data-select-test");
      if (cb.checked) state.selected[test].add(id);
      else state.selected[test].delete(id);
      renderVisible();
    });

    document.addEventListener("click", function (e) {
      if (e.target.closest("label.select-cell")) return;

      var runBtn = e.target.closest("[data-run-acct]");
      if (runBtn) {
        var acctID = runBtn.getAttribute("data-run-acct");
        var test = runBtn.getAttribute("data-run-test");
        if (test === "candy") {
          sendAction({
            type: "run_candy",
            account_ids: [acctID],
            model: $("candy-model").value,
            effort: $("candy-effort").value,
            runs: Math.min(10, Math.max(1, parseInt($("candy-runs").value, 10) || 1))
          });
        } else if (test === "fingerprint") {
          sendAction({
            type: "run_fingerprint",
            account_ids: [acctID],
            model: $("fingerprint-model").value,
            effort: $("fingerprint-effort").value,
            concurrency: Math.min(3, Math.max(1, parseInt($("fingerprint-concurrency").value, 10) || 3))
          });
        } else if (test === "pelican") {
          sendAction({
            type: "run_pelican",
            account_ids: [acctID],
            model: $("pelican-model").value,
            effort: $("pelican-effort").value,
            variant: $("pelican-variant").value
          });
        }
        return;
      }

      var cancelBtn = e.target.closest("[data-cancel-acct]");
      if (cancelBtn) {
        sendAction({ type: "cancel_runs", account_ids: [cancelBtn.getAttribute("data-cancel-acct")] });
        return;
      }

      var ansBtn = e.target.closest("[data-toggle-answer]");
      if (ansBtn) {
        var key = ansBtn.getAttribute("data-toggle-answer");
        if (state.expandedAnswers.has(key)) state.expandedAnswers.delete(key);
        else state.expandedAnswers.add(key);
        renderCandyTab();
        return;
      }

      var fpBtn = e.target.closest("[data-fp-detail]");
      if (fpBtn) {
        openFingerprintModal(fpBtn.getAttribute("data-fp-acct"), fpBtn.getAttribute("data-fp-detail"));
        return;
      }

      var pelBtn = e.target.closest("[data-open-pelican]");
      if (pelBtn) {
        openPelicanModal(pelBtn.getAttribute("data-pelican-acct"), pelBtn.getAttribute("data-open-pelican"));
        return;
      }

      if (e.target.closest("[data-candy-tip]")) return;

      var rowMain = e.target.closest("[data-row-acct]");
      if (rowMain) {
        var rAcct = rowMain.getAttribute("data-row-acct");
        var rTest = rowMain.getAttribute("data-row-test");
        if (state.expanded[rTest].has(rAcct)) state.expanded[rTest].delete(rAcct);
        else state.expanded[rTest].add(rAcct);
        renderVisible();
      }
    });

    // 弹窗控制
    $("dialog-fingerprint-close").addEventListener("click", function () { $("dialog-fingerprint").close(); });
    $("dialog-pelican-close").addEventListener("click", function () { $("dialog-pelican").close(); });
    $("dialog-pelican").addEventListener("close", function () { $("dialog-pelican-body").innerHTML = ""; });
    $("dialog-pelican-toggle-code").addEventListener("click", function () {
      var pre = $("pelican-code-pre");
      var stage = $("pelican-live-wrap");
      if (!pre || !stage) return;
      state.showingPelicanCode = !state.showingPelicanCode;
      pre.hidden = !state.showingPelicanCode;
      stage.hidden = state.showingPelicanCode;
      $("dialog-pelican-toggle-code").querySelector("span:last-child").textContent = state.showingPelicanCode ? "返回画面并复制源码" : "查看源码";
      if (!state.showingPelicanCode && state.activePelicanModalHTML) {
        copyText(state.activePelicanModalHTML, function () {
          showFlash("success", "已复制鹈鹕 SVG/HTML 源码到剪贴板");
        });
      }
    });

    // 传输配置保存与测试
    var cfgForm = $("config-form");
    cfgForm.addEventListener("input", function () { $("dirty-badge").hidden = false; });
    $("btn-save-config").addEventListener("click", function () {
      if (typeof cfgForm.reportValidity === "function" && !cfgForm.reportValidity()) return;
      saveSettingsOnly();
    });
    $("btn-save-and-test").addEventListener("click", function () {
      saveSettingsOnly().then(function (ok) {
        if (!ok) return;
        showSettingsMsg("", "正在执行出站连通性测试…");
        return bridge.testConfig(BRIDGE_TIMEOUT_MS).then(function (res) {
          var txt = (res.success ? "连通正常：" : "连通失败：") + (res.message || "");
          showSettingsMsg(res.success ? "success" : "error", txt);
          bridge.notify(res.success ? "success" : "error", txt);
          return refreshStatus({ force: true });
        });
      }).catch(function (err) {
        showSettingsMsg("error", "测试失败：" + (err && err.message ? err.message : String(err)));
      });
    });
    $("btn-reload-config").addEventListener("click", function () {
      loadSavedConfig();
    });

    // 页面从后台切回可见时立刻同步一次状态
    document.addEventListener("visibilitychange", function () {
      if (document.visibilityState === "visible") {
        refreshStatus();
      }
    });

    // Tooltip 悬停
    document.addEventListener("mouseover", function (e) {
      var t = e.target.closest("[data-tip], [data-candy-tip]");
      if (t) showTipFor(t);
      else hideTip();
    });
    document.addEventListener("scroll", hideTip, true);

    window.addEventListener("beforeunload", function () {
      window.clearTimeout(pollTimer);
      bridge.dispose();
    });
  }

  function saveSettingsOnly() {
    var cfg;
    try {
      cfg = collectConfigFromForm();
    } catch (err) {
      showSettingsMsg("error", err.message);
      return Promise.resolve(false);
    }
    state.busyAction = true;
    renderHeaderAndGlobalControls();
    showSettingsMsg("", "正在保存并应用配置…");
    return bridge.saveConfig(cfg, BRIDGE_TIMEOUT_MS)
      .then(function (normalized) {
        fillConfigForm(normalized || cfg);
        showSettingsMsg("success", "配置已保存并生效。");
        return true;
      })
      .catch(function (err) {
        if (window.Sub2ApiPluginBridge && err instanceof window.Sub2ApiPluginBridge.BridgeTimeoutError) {
          showSettingsMsg("error", "保存结果未在限时内返回（可能在等待二次验证），已重新读取当前配置以核对。");
          loadSavedConfig();
          return false;
        }
        showSettingsMsg("error", "保存失败：" + (err && err.message ? err.message : String(err)));
        return false;
      })
      .finally(function () {
        state.busyAction = false;
        renderVisible();
      });
  }

  function loadSavedConfig() {
    return bridge.loadConfig()
      .then(function (cfg) {
        fillConfigForm(cfg || {});
        showSettingsMsg("", "");
      })
      .catch(function (err) {
        showSettingsMsg("error", "读取配置失败：" + (err && err.message ? err.message : String(err)));
      });
  }

  function copyText(text, onDone) {
    if (!text) return;
    if (navigator.clipboard && navigator.clipboard.writeText) {
      navigator.clipboard.writeText(text).then(onDone).catch(function () { fallbackCopy(text, onDone); });
    } else {
      fallbackCopy(text, onDone);
    }
  }

  function fallbackCopy(text, onDone) {
    var ta = document.createElement("textarea");
    ta.value = text;
    ta.style.position = "fixed";
    ta.style.opacity = "0";
    document.body.appendChild(ta);
    ta.select();
    try { document.execCommand("copy"); if (onDone) onDone(); } catch (_) {}
    ta.remove();
  }

  // ==================== 启动初始化 ====================
  hydrateStaticIcons();
  fillSelect($("candy-effort"), EFFORT_OPTIONS, DEFAULT_EFFORT, DEFAULT_EFFORT);
  fillSelect($("fingerprint-effort"), [["", "默认（不指定）"]].concat(EFFORT_OPTIONS), "", "");
  fillSelect($("pelican-effort"), EFFORT_OPTIONS, DEFAULT_EFFORT, DEFAULT_EFFORT);
  $("candy-prompt-text").textContent =
    "不使用任何外部工具回答以下问题：\n\n" +
    "在一个黑色的袋子里放有三种口味的糖果，每种糖果有两种不同的形状（圆形和五角星形，不同的形状靠手感可以分辨）。现已知不同口味的糖和不同形状的数量统计如下表。参赛者需要在活动前决定摸出的糖果数目，那么，最少取出多少个糖果才能保证手中同时拥有不同形状的苹果味和桃子味的糖？（同时手中有圆形苹果味匹配五角星桃子味糖果，或者有圆形桃子味匹配五角星苹果味糖果都满足要求）\n\n" +
    "        苹果味  桃子味  西瓜味\n圆形       7      9      8\n五角星形   7      6      4";
  syncModelDropdowns();
  syncPelicanVariantSelect();
  bindEvents();

  // 立即通知宿主隐藏加载遮罩，并并行拉取配置与运行状态（不再串行阻塞）。
  bridge.ready();
  ensureResize(880);
  loadSavedConfig();
  refreshStatus({ force: true });
})();
