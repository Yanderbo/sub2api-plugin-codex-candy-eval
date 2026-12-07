// 插件进程入口：身份来自嵌入的 manifest.source.json，核心逻辑在 internal/plugin。
package main

import (
	"github.com/feeeei/sub2api-plugin-framework/sdk"

	pluginroot "github.com/sub2api-plugins/sub2api-plugin-codex-candy-eval"
	"github.com/sub2api-plugins/sub2api-plugin-codex-candy-eval/internal/plugin"
)

func main() {
	info := sdk.MustInfoFromManifestSource(pluginroot.ManifestSource)
	sdk.Serve(plugin.New(info))
}
