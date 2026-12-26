package app

import (
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestMarkdownPreviewBadgesLinksAndHTML(t *testing.T) {
	const badgeSVG = `<svg xmlns="http://www.w3.org/2000/svg" width="84" height="20" viewBox="0 0 84 20"><rect width="84" height="20" rx="3" fill="#4F6EF7"/><text x="42" y="14" text-anchor="middle" fill="#fff" font-size="11">MTE</text></svg>`
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/badge/mte", "/badge/go", "/badge/license":
			hits.Add(1)
			w.Header().Set("Content-Type", "image/svg+xml")
			_, _ = w.Write([]byte(badgeSVG))
		case "/pixel.png":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write([]byte(previewPNG(t, 24, 16)))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	root := t.TempDir()
	write(t, root, "mygo.json", `{"name":"MTE"}`)
	write(t, root, "LICENSE", "GPL-3.0")
	write(t, root, "other.md", "# English Doc\n")
	write(t, root, "README.md", fmt.Sprintf(`---
title: Demo
---

<p align="center">
  <a href="other.md">English</a> · <strong>简体中文</strong>
</p>

<p align="center">
  <a href="mygo.json"><img src="%s/badge/mte" alt="MTE 0.1.0"></a>
  <a href="LICENSE"><img src="%s/badge/go" alt="Go 1.27"></a>
  <a href="other.md"><img src="%s/badge/license" alt="GPL v3"></a>
</p>

[![Pixel](%s/pixel.png)](LICENSE) [![Data](data:image/svg+xml,%s)](mygo.json)

<details>
<summary>更多说明</summary>

展开后的**细节内容**

</details>

<table>
  <thead><tr><th>项目</th><th align="right">状态</th></tr></thead>
  <tbody><tr><td>预览</td><td align="right">已支持</td></tr></tbody>
</table>

- [ ] 待办任务

行内公式 $a_1 + b_2 = c_3$ 保持原样。
`, srv.URL, srv.URL, srv.URL, srv.URL, url.PathEscape(badgeSVG)))

	a, tt := testApp(t, root)
	a.markdownClient = srv.Client()
	tt.Resize(1280, 900)
	until(t, tt, func() bool { return tt.HasExactText("README.md") })
	explorerMenu(t, tt, "README.md")
	chooseExplorerItem(t, tt, "预览")
	until(t, tt, func() bool { return tt.HasExactText("Markdown 预览") })

	// In Restricted Mode, remote images are blocked with a trust banner and zero HTTP hits.
	until(t, tt, func() bool { return tt.HasExactText("受限模式：已阻止加载远程图片。") })
	if got := hits.Load(); got != 0 {
		t.Fatalf("expected 0 remote HTTP requests in Restricted Mode, got %d", got)
	}

	// Trust the workspace from the banner and confirm dialog -> remote badges load immediately.
	click(t, tt, "信任工作区")
	until(t, tt, func() bool { return tt.HasExactText("信任此工作区") })
	click(t, tt, "信任此工作区")

	// Wait for the 3 remote extensionless SVG badges to load and render horizontally.
	var b1, b2, b3 ui.AccessInfo
	until(t, tt, func() bool {
		var ok1, ok2, ok3 bool
		b1, ok1 = tt.AccessByRole(ui.RoleImage, "MTE 0.1.0")
		b2, ok2 = tt.AccessByRole(ui.RoleImage, "Go 1.27")
		b3, ok3 = tt.AccessByRole(ui.RoleImage, "GPL v3")
		return ok1 && ok2 && ok3 && b1.Bounds.W > 40 && b2.Bounds.W > 40 && b3.Bounds.W > 40 && hits.Load() >= 3
	})
	if math.Abs(float64(b1.Bounds.Y-b2.Bounds.Y)) > 4 || math.Abs(float64(b2.Bounds.Y-b3.Bounds.Y)) > 4 {
		t.Fatalf("expected badges on one horizontal row, got bounds %+v %+v %+v", b1.Bounds, b2.Bounds, b3.Bounds)
	}
	if !(b1.Bounds.X < b2.Bounds.X && b2.Bounds.X < b3.Bounds.X) {
		t.Fatalf("expected badges left-to-right, got bounds %+v %+v %+v", b1.Bounds, b2.Bounds, b3.Bounds)
	}

	// Markdown linked-image paragraph (remote PNG + data URI SVG) renders horizontally.
	var md1, md2 ui.AccessInfo
	until(t, tt, func() bool {
		var ok1, ok2 bool
		md1, ok1 = tt.AccessByRole(ui.RoleImage, "Pixel")
		md2, ok2 = tt.AccessByRole(ui.RoleImage, "Data")
		return ok1 && ok2 && md1.Bounds.W > 0 && md2.Bounds.W > 0
	})
	if math.Abs(float64(md1.Bounds.Y-md2.Bounds.Y)) > 8 || md1.Bounds.X >= md2.Bounds.X {
		t.Fatalf("expected markdown linked images side by side, got %+v and %+v", md1.Bounds, md2.Bounds)
	}

	// HTML <table> renders as a native table with cells.
	if !tt.HasExactText("已支持") || !tt.HasExactText("项目") {
		t.Fatalf("expected HTML table content, got %q", tt.Texts())
	}

	// <details> starts collapsed and expands on clicking <summary>.
	if tt.HasText("细节内容") {
		t.Fatalf("details body should start collapsed: %q", tt.Texts())
	}
	click(t, tt, "更多说明")
	until(t, tt, func() bool { return tt.HasText("细节内容") })

	// Task list checkbox toggles the underlying Markdown buffer and supports undo.
	readmeDoc := a.current()
	cb, ok := tt.AccessByRole(ui.RoleCheckBox, "待办任务")
	if !ok {
		t.Fatalf("missing task checkbox: %q", tt.Texts())
	}
	tt.ClickAt(cb.Bounds.Center())
	until(t, tt, func() bool { return strings.Contains(readmeDoc.edit.Buffer.String(), "- [x] 待办任务") })
	if !readmeDoc.edit.Buffer.Undo() || !strings.Contains(readmeDoc.edit.Buffer.String(), "- [ ] 待办任务") {
		t.Fatalf("task toggle did not preserve undo history: %q", readmeDoc.edit.Buffer.String())
	}

	// Clicking a linked badge opens its workspace target file.
	tt.ClickAt(b1.Bounds.Center())
	until(t, tt, func() bool { return a.current() != nil && a.current().title() == "mygo.json" })

	// Return to README preview tab and click the relative Markdown link ("English" -> other.md).
	readmeTab, ok := tt.AccessByRole(ui.RoleTab, "README.md")
	if !ok {
		t.Fatalf("missing README.md tab: %q", tt.Texts())
	}
	tt.ClickAt(readmeTab.Bounds.Center())
	until(t, tt, func() bool { return tt.HasText("English") && a.current() == readmeDoc && readmeDoc.showingPreview() })
	linkLine, ok := tt.AccessNamed("English · 简体中文")
	if !ok {
		t.Fatalf("missing language link line: %q", tt.Texts())
	}
	tt.ClickAt(ui.Point{X: linkLine.Bounds.X + 12, Y: linkLine.Bounds.Center().Y})
	until(t, tt, func() bool {
		return a.current() != nil && a.current().title() == "other.md" && a.current().showingPreview() && tt.HasExactText("English Doc")
	})

	if bad := tt.Untracked(); len(bad) != 0 {
		t.Fatalf("untracked signal reads: %v", bad)
	}
	if bad := tt.StaticEffects(); len(bad) != 0 {
		t.Fatalf("static effects: %v", bad)
	}
}

func TestMarkdownImageCacheDeduplicatesRemoteFetch(t *testing.T) {
	const svg = `<svg xmlns="http://www.w3.org/2000/svg" width="40" height="20"><rect width="40" height="20" fill="#000"/></svg>`
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "image/svg+xml")
		_, _ = w.Write([]byte(svg))
	}))
	t.Cleanup(srv.Close)

	root := t.TempDir()
	cache := newMarkdownImageCache(t.Context(), root, root)
	cache.client = srv.Client()
	first, err := cache.load(srv.URL + "/badge")
	if err != nil || first == nil {
		t.Fatalf("remote SVG load failed: src=%v err=%v", first, err)
	}
	second, err := cache.load(srv.URL + "/badge")
	if err != nil || second != first {
		t.Fatalf("expected cached image reuse: first=%v second=%v err=%v", first, second, err)
	}
	if hits.Load() != 1 {
		t.Fatalf("expected 1 HTTP fetch, got %d", hits.Load())
	}
}
