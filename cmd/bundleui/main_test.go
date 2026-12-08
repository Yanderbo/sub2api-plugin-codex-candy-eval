package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestBundleUISingleFile(t *testing.T) {
	outDir := filepath.Join(t.TempDir(), "ui-dist")
	if err := bundle(filepath.Join("..", "..", "ui"), outDir); err != nil {
		t.Fatalf("bundle failed: %v", err)
	}
	entries, err := os.ReadDir(outDir)
	if err != nil {
		t.Fatalf("read outDir: %v", err)
	}
	if len(entries) != 1 || entries[0].Name() != "index.html" {
		t.Fatalf("expected single index.html in outDir, got %d entries", len(entries))
	}
	raw, err := os.ReadFile(filepath.Join(outDir, "index.html"))
	if err != nil {
		t.Fatalf("read bundled index.html: %v", err)
	}
	html := string(raw)
	if linkPattern.MatchString(html) || scriptPattern.MatchString(html) {
		t.Fatal("bundled index.html still contains uninlined local asset tags")
	}
	headEnd := strings.Index(html, "</head>")
	appIdx := strings.Index(html, "Sub2ApiPluginBridge")
	vendorIdx := strings.Index(html, "markdownit")
	if headEnd <= 0 || appIdx <= headEnd {
		t.Fatal("expected inline bridge/app scripts after </head>")
	}
	if vendorIdx <= 0 || appIdx >= vendorIdx {
		t.Fatal("expected core bridge/app scripts to appear before heavy vendor scripts")
	}
}

func TestUISandboxNoFormSubmit(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "ui", "index.html"))
	if err != nil {
		t.Fatalf("read ui/index.html: %v", err)
	}
	html := string(raw)
	if strings.Contains(strings.ToLower(html), `method="dialog"`) {
		t.Fatal(`ui/index.html must not use method="dialog" (blocked in sandbox="allow-scripts" iframe)`)
	}
	btnRe := regexp.MustCompile(`<button\b[^>]*>`)
	for _, tag := range btnRe.FindAllString(html, -1) {
		lower := strings.ToLower(tag)
		if !strings.Contains(lower, `type="button"`) {
			t.Fatalf("button in ui/index.html must explicitly use type=\"button\" (sandbox iframe blocks form submit): %s", tag)
		}
	}
}
