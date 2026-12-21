# Sub2API Codex 降智测试插件 (`sub2api-plugin-codex-candy-eval`)

将 CLIProxyAPI (CPA) 生态广受欢迎的 **[cpa-plugin-codex-candy-eval](https://github.com/haowang02/cpa-plugin-codex-candy-eval)** 核心能力原生移植到 **[Sub2API](https://github.com/Wei-Shaw/sub2api)**（`>= 0.2.8`）`.s2plugin` 插件体系。

在 Sub2API「系统设置 → 插件管理」中无需修改宿主源码即可上传运行，直接对网关内的 **OpenAI OAuth (Codex)** 账号进行：

1. **糖果题降智测试（Candy Eval）**：
   - 使用完整的 Codex CLI 会话上下文（约 1.4 万输入 Token）请求经典抽屉原理糖果应用题，独立答出 **`21`** 判定为正常，快速筛查账号降智或推理截断。
   - 支持单账号/批量勾选测试、推理强度（`none` / `low` / `medium` / `high` / `xhigh` / `max`）与每账号多轮测试（`1–10` 次），按模型与强度统计正确率，内嵌 Markdown + LaTeX (Temml) 渲染完整解题过程。
2. **模型数字指纹检测（Model Fingerprinting）**：
   - 离线内嵌 [Dubias (Ikaleio/dubias)](https://github.com/Ikaleio/dubias)（`sdk/go` v0.4.0，参考库 `2026-12-18`）的 11 语言动态随机挑战生成器（期望 292–332 个整数）与 **84 模型**参考指纹库（MIT，支持 `gpt-6.3-astra`、`gpt-6.2-astra`、`gemini-helium`、`deepseek-v4.1-flash-1214` 等，采用 gzip 嵌入与 `sync.Once` 惰性解压）。
   - 每次生成 3 道随机挑战并行采样（支持按需指定推理强度），先进行 LDA + 最近邻 + 位置勒让德特征联合初排，再执行 **Top-4 候选 Shortlist 二次重排**（含跨题序列转移特征与 TransitionTau 校准），输出归因概率与一致度判定（自动映射 `gpt-6.1-sol` ↔ `gpt-6-astra/6.1-sol`、`deepseek-flash` ↔ `deepseek-v4.1-flash-1214`）。
3. **画鹈鹕测试（Pelican Drawing）**：
   - **原版**：让模型生成用 SVG 绘制鹈鹕骑自行车 2D 动画的 HTML 页面。
   - **多合一版**：让模型绘制鹈鹕在孙悟空驾驶的大型飞机机翼上骑车、翅膀托着秦始皇骑北极熊打螺丝并喊出糖果题答案的精细 SVG。
   - 适配 Sub2API 严格的沙箱 CSP（`default-src 'none'`），采用无脚本注入的 **Shadow DOM 隔离矢量舞台**：列表内展示冻结在 `1.0s` 时刻的零 CPU 开销静态缩略图，点击放大弹窗自动播放 CSS `@keyframes` 与 SMIL 矢量动画，并支持一键查看/复制源码。
4. **标准 OpenAI OAuth 出站传输兼容**：
   - 完整实现 `openai.oauth.outbound_transport.v1` 协议契约与 `sdk/transport.Pool` 连接池管理，启用插件评测时命中的网关常规流量无损流式转发，支持配置全局代理覆盖、超时与附加请求头。
   - 通过 `HostServices v2` 自动发现宿主 OpenAI OAuth 账号、签发短期访问凭据、拉取上游 `/backend-api/codex/models` 模型清单，并使用分片 KV（单键严格 `< 256 KiB`）在 Redis 中持久化最近 20 次评测历史。

---

## 安装与部署

### 0. 下载预编译插件包（无需编译）

前往 [Releases](https://github.com/Yanderbo/sub2api-plugin-codex-candy-eval/releases/latest) 下载：

| 文件 | 说明 |
| --- | --- |
| `sub2api-codex-candy-eval.s2plugin` | **推荐**，已签名，内置 `linux-amd64` / `linux-arm64` / `darwin-amd64` / `darwin-arm64` / `windows-amd64` 五平台二进制 |
| `sub2api-codex-candy-eval-unsigned.s2plugin` | 未签名版本，仅用于 `allow_unsigned: true` 的测试环境 |
| `publisher.public` / `checksums.txt` | 发布者公钥与 SHA-256 校验和 |

`.s2plugin` 是一个完整安装包，Sub2API 会根据宿主平台自动选择其中对应的二进制，**直接上传即可，无需解压或单独放置可执行文件**。

### 1. 配置 Sub2API 信任插件签名

插件由 Ed25519 私钥签名（包内附带 `signature.json`）。在 Sub2API 的 `config.yaml`（Docker 部署通常为挂载数据目录下的 `config.yaml`）中添加发布者公钥，然后**重启 Sub2API**：

```yaml
plugins:
  allow_unsigned: false
  trusted_publishers:
    sub2api-codex-candy-eval-v1: "ZQBXEbuTdVtE+crbgc5yRRha4Mr1wwAHtDFQMy/wm0c="
```

> 若在本地测试环境希望直接使用未签名包（`dist/sub2api-codex-candy-eval-unsigned.s2plugin`），可在测试期间临时设置 `plugins.allow_unsigned: true`。

### 2. 上传并启用插件

1. 登录 Sub2API 管理后台，进入 **系统设置 → 插件管理**。
2. 点击右上角 **上传插件**，选择 `dist/sub2api-codex-candy-eval.s2plugin`（已内置 `linux-amd64`、`linux-arm64`、`darwin-arm64`、`darwin-amd64`、`windows-amd64` 五平台二进制）。
3. 在插件卡片上可将灰度比例滑块设为 `1%`（或 `100%`），点击 **启用** 启动插件后台进程。
4. 点击插件卡片右上角的 **配置** 按钮，即可打开完整的 **Codex 降智测试** 交互面板。

---

## 本地构建与测试

### Windows (PowerShell)

```powershell
./build.ps1
```

### Linux / macOS (Bash / Make)

```bash
chmod +x build.sh
./build.sh
# 或使用 Makefile：
make keygen all
```

构建脚本会依次执行：
1. `node --check` 校验前端桥接与交互脚本语法；
2. `go vet ./...` 与 `go test ./... -count=1`（含 `sub2api-plugin-framework/plugintest` 宿主契约一致性测试套件、三类评测端到端流水线测试与 KV 重启持久化测试）；
3. `CGO_ENABLED=0` 交叉编译 5 个主流操作系统/架构运行时二进制；
4. 调用 `s2plugin pack` 与 `s2plugin verify` 生成并验签 `.s2plugin` 安装包。

---

## 目录结构

```text
sub2api-plugin-codex-candy-eval/
├── cmd/plugin/main.go             # 插件 gRPC 进程入口
├── internal/
│   ├── fingerprint/               # Dubias (sdk/go v0.4.0) 特征提取、Shortlist 重排与离线参考库
│   └── plugin/
│       ├── accounts.go            # HostServices v2 账号目录映射与 JWT 展示标签提取
│       ├── codex.go               # Codex CLI 0.163.0 完整上下文请求构造
│       ├── config.go              # 严格配置校验与幂等 UI 动作指令编解码
│       ├── eval_candy.go          # 糖果题评测与独立数字 21 判定
│       ├── eval_fingerprint.go    # 多语言数字挑战并发采集与 Dubias 指纹归因
│       ├── eval_pelican.go        # 画鹈鹕双版本提示词与 HTML/SVG 代码块提取
│       ├── plugin.go              # TransportPlugin 实现、无锁状态快照与后台同步
│       ├── plugin_test.go         # 契约一致性测试与端到端评测/KV 恢复测试
│       ├── store.go               # 宿主分片 KV (≤256 KiB) 持久化与清理
│       └── upstream.go            # Codex Responses SSE 流式解析与模型目录拉取
├── ui/
│   ├── index.html                 # 插件管理内嵌评测与配置主界面
│   └── assets/
│       ├── app.css                # 自适应明暗主题样式
│       ├── app.js                 # UI Bridge 交互逻辑与 Shadow DOM 安全矢量舞台
│       ├── bridge-v1.js           # Sub2API UI Bridge v1 客户端
│       └── vendor/                # 本地离线 Markdown + Temml 数学公式渲染依赖
├── manifest.go                    # 嵌入 manifest.source.json
├── manifest.source.json           # 插件元数据、协议要求与版本兼容范围
├── Makefile / build.ps1 / build.sh
└── LICENSE                        # MIT License
```

## 致谢

- [haowang02/cpa-plugin-codex-candy-eval](https://github.com/haowang02/cpa-plugin-codex-candy-eval)（MIT）
- [Ikaleio/dubias](https://github.com/Ikaleio/dubias)（原 `lm-detector`，MIT）
- [Wei-Shaw/sub2api](https://github.com/Wei-Shaw/sub2api) & [feeeei/sub2api-plugin-framework](https://github.com/feeeei/sub2api-plugin-framework)
