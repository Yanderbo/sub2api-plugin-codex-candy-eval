// bundleui 将 ui/ 目录下的样式与脚本内联打包为单个自包含 ui/index.html。
//
// Sub2API 宿主在 ServeUIAsset/ReadUIAsset 中对每个静态资源请求都会获取全局 operationMu 并校验插件二进制 SHA-256，
// 且响应 Cache-Control: no-store；将 9 个独立资源合并为 1 个 HTML 文件可消除 8/9 的宿主串行开销，显著加快打开插件速度。
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var (
	linkPattern   = regexp.MustCompile(`<link\s+rel="stylesheet"\s+href="(assets/[^"]+)"\s*/?>`)
	scriptPattern = regexp.MustCompile(`<script(?:\s+defer)?\s+src="(assets/[^"]+)"\s*></script>`)
	closeScriptRe = regexp.MustCompile(`(?i)</script`)
	closeStyleRe  = regexp.MustCompile(`(?i)</style`)
)

func main() {
	srcDir := flag.String("src", "ui", "source UI directory")
	outDir := flag.String("out", "build/ui-dist", "bundled UI output directory")
	flag.Parse()

	if err := bundle(*srcDir, *outDir); err != nil {
		fmt.Fprintf(os.Stderr, "bundleui: %v\n", err)
		os.Exit(1)
	}
}

func bundle(srcDir, outDir string) error {
	indexPath := filepath.Join(srcDir, "index.html")
	rawHTML, err := os.ReadFile(indexPath)
	if err != nil {
		return fmt.Errorf("read %s: %w", indexPath, err)
	}
	html := string(rawHTML)

	inlinedCount := 0
	var deferredStyles []string

	readAsset := func(rel string) (string, error) {
		clean := filepath.Clean(filepath.FromSlash(rel))
		if strings.HasPrefix(clean, "..") || filepath.IsAbs(clean) {
			return "", fmt.Errorf("unsafe asset path: %s", rel)
		}
		data, err := os.ReadFile(filepath.Join(srcDir, clean))
		if err != nil {
			return "", fmt.Errorf("read asset %s: %w", rel, err)
		}
		inlinedCount++
		return string(data), nil
	}

	var firstErr error
	html = linkPattern.ReplaceAllStringFunc(html, func(match string) string {
		if firstErr != nil {
			return match
		}
		sub := linkPattern.FindStringSubmatch(match)
		rel := sub[1]
		css, err := readAsset(rel)
		if err != nil {
			firstErr = err
			return match
		}
		safeCSS := closeStyleRe.ReplaceAllString(css, `<\/style`)
		tag := "<style>\n" + safeCSS + "\n</style>"
		if strings.HasPrefix(rel, "assets/vendor/") {
			deferredStyles = append(deferredStyles, tag)
			return ""
		}
		return tag
	})
	if firstErr != nil {
		return firstErr
	}

	html = scriptPattern.ReplaceAllStringFunc(html, func(match string) string {
		if firstErr != nil {
			return match
		}
		sub := scriptPattern.FindStringSubmatch(match)
		rel := sub[1]
		js, err := readAsset(rel)
		if err != nil {
			firstErr = err
			return match
		}
		safeJS := closeScriptRe.ReplaceAllString(js, `<\/script`)
		return "<script>\n" + safeJS + "\n</script>"
	})
	if firstErr != nil {
		return firstErr
	}

	if len(deferredStyles) > 0 {
		inject := strings.Join(deferredStyles, "\n") + "\n</body>"
		if !strings.Contains(html, "</body>") {
			return fmt.Errorf("missing </body> in %s", indexPath)
		}
		html = strings.Replace(html, "</body>", inject, 1)
	}

	if linkPattern.MatchString(html) || scriptPattern.MatchString(html) {
		return fmt.Errorf("unresolved local asset references remain in bundled HTML")
	}

	if err := os.RemoveAll(outDir); err != nil {
		return fmt.Errorf("clean %s: %w", outDir, err)
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return fmt.Errorf("mkdir %s: %w", outDir, err)
	}
	outIndex := filepath.Join(outDir, "index.html")
	if err := os.WriteFile(outIndex, []byte(html), 0o644); err != nil {
		return fmt.Errorf("write %s: %w", outIndex, err)
	}

	fmt.Printf("Bundled %d assets into single file %s (%d bytes)\n", inlinedCount, outIndex, len(html))
	return nil
}
