package main

import (
	"os"
	"path/filepath"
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
