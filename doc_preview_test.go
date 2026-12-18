package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"kero/internal/proto"
	"kero/locales"
)

func TestRenderDocMarkdown(t *testing.T) {
	md := strings.Join([]string{
		"# 独立审查交接单 · Codex · tty7",
		"",
		"- 来源：Codex | 变更归因：`session-shell-window` | 分支：`feat/one`",
		"",
		"> [!IMPORTANT]",
		"> 请先确认 **总体裁决** 与 *关键风险*，再执行 ~~旧逻辑~~ 修复。",
		"",
		"> [!NOTE]",
		"> 查看 [安全链接](https://example.com/docs) 与 [危险脚本](javascript:alert(1))",
		"",
		"> [!TIP]",
		"> 提示内容",
		"",
		"> [!WARNING]",
		"> 警告内容",
		"",
		"> [!CAUTION]",
		"> 危险内容",
		"",
		"## 任务与表格",
		"",
		"- [x] 完成 `renderMarkdownBody`",
		"- [ ] 验证表格与代码块",
		"  1. 第一步",
		"  2. 第二步",
		"",
		"| 模块 | 对齐 | 数值 |",
		"| :--- | :---: | ---: |",
		"| `doc_preview.go` | 居中 | 100 |",
		"",
		"```go",
		"fmt.Println(\"<script>alert(1)</script>\")",
		"```",
		"",
		"<script>alert('xss')</script>",
	}, "\n")

	out := renderMarkdownBody(md)

	for _, want := range []string{
		"<h1>独立审查交接单 · Codex · tty7</h1>",
		"<code>session-shell-window</code>",
		"<code>feat/one</code>",
		`class="callout callout-important"`,
		"重要 · IMPORTANT",
		`class="callout callout-note"`,
		`class="callout callout-tip"`,
		`class="callout callout-warning"`,
		`class="callout callout-caution"`,
		"<strong>总体裁决</strong>",
		"<em>关键风险</em>",
		"<del>旧逻辑</del>",
		`<a href="https://example.com/docs">安全链接</a>`,
		`class="task-item"`,
		`<input type="checkbox" checked disabled>`,
		`<input type="checkbox" disabled>`,
		`<ol>`,
		`style="text-align:center"`,
		`style="text-align:right"`,
		`class="code-block"`,
		`class="copy-code-btn"`,
		`&lt;script&gt;alert(&#39;xss&#39;)&lt;/script&gt;`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("rendered HTML missing %q\nHTML:\n%s", want, out)
		}
	}
	for _, forbid := range []string{
		"<script>alert",
		"javascript:alert",
	} {
		if strings.Contains(out, forbid) {
			t.Errorf("rendered HTML contains unsafe %q\nHTML:\n%s", forbid, out)
		}
	}
}

func TestRenderDocHTMLThemeAndLayout(t *testing.T) {
	darkHTML := renderDocHTML(docHTMLOptions{
		Title:    "rv-test.md",
		Markdown: "# 标题\n\n正文 `code`",
		Palette:  &darkPalette,
		Wide:     false,
		Zoom:     110,
	})
	for _, want := range []string{
		`data-theme="dark"`,
		`data-wide="false"`,
		`--doc-zoom: 1.1000`,
		`window.__keroDocLayout`,
	} {
		if !strings.Contains(darkHTML, want) {
			t.Errorf("dark HTML missing %q", want)
		}
	}

	lightHTML := renderDocHTML(docHTMLOptions{
		Title:    "rv-test.md",
		Markdown: "# 标题",
		Palette:  &lightPalette,
		Wide:     true,
		Zoom:     90,
	})
	for _, want := range []string{
		`data-theme="light"`,
		`data-wide="true"`,
		`--doc-zoom: 0.9000`,
	} {
		if !strings.Contains(lightHTML, want) {
			t.Errorf("light HTML missing %q", want)
		}
	}
}

func TestDocPreviewWindowUI(t *testing.T) {
	a := testApp(t)
	a.local().conn = connReady
	a.hosts[0].cl = nil // keep local host with nil client after setup, populate via setDocPreviewText

	docPath := filepath.Join(t.TempDir(), "tty7-d8756e3c", "rv-20261207-090449-c724f2.md")
	docBody := strings.Join([]string{
		"# 独立审查交接单 · Codex · tty7",
		"",
		"- 来源：Codex | 变更归因：`session-shell-window` | 分支：`feat/one`",
		"",
		"> [!IMPORTANT]",
		"> 先输出总体裁决与 P0/P1/P2 分级修复方案，再由父会话确认修复。",
		"",
		"## 检查要点",
		"",
		"1. 核对 `doc_preview.go` 生命周期清理。",
		"2. 验证 `铺满` 与字号缩放控制。",
	}, "\n")

	s := proto.Session{
		ID:      "s1",
		Project: "p1",
		Focus:   "p1",
		Panes:   []proto.Pane{{ID: "p1", Shell: "zsh", Dir: "/tmp/demo", Agent: "codex"}},
	}
	s.Pane = s.Panes[0]
	a.st = proto.State{
		Projects: []proto.Project{{ID: "p1", Name: "demo", Dir: "/tmp/demo"}},
		Sessions: []proto.Session{s},
	}

	a.openDocPreview(&s, "p1", docPath)
	a.setDocPreviewText(docBody)

	tt := ui.NewTester(a.docPreviewView, 1060, 680)
	tt.SetDark(true)
	tt.Frame()
	tt.Advance(150 * time.Millisecond)
	tt.Frame()

	for _, want := range []string{
		"rv-20261207-090449-c724f2.md",
		filepath.Join("tty7-d8756e3c", "rv-20261207-090449-c724f2.md"),
		locales.DocPreviewRead(),
		locales.DocPreviewSource(),
		locales.DocPreviewFillWidth(),
		"A-",
		"100%",
		"A+",
		locales.DocPreviewCopy(),
		locales.FilesRevealIn(fileManager()),
		locales.FilesOpenDefault(),
	} {
		if !tt.HasText(want) {
			t.Errorf("preview UI missing text %q; texts=%q", want, tt.Texts())
		}
	}
	if !strings.Contains(a.docPreview.renderedHTML, "重要 · IMPORTANT") {
		t.Errorf("renderedHTML missing callout content")
	}
	shot(t, tt, "doc-preview-dark")

	// Toggle Read -> Source -> Read.
	if err := tt.Click(locales.DocPreviewSource()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.docPreview.mode != docModeSource {
		t.Fatalf("mode = %q, want %q", a.docPreview.mode, docModeSource)
	}
	shot(t, tt, "doc-preview-source-dark")

	if err := tt.Click(locales.DocPreviewRead()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.docPreview.mode != docModeRead {
		t.Fatalf("mode = %q, want %q", a.docPreview.mode, docModeRead)
	}

	// Toggle Full Width.
	if err := tt.Click(locales.DocPreviewFillWidth()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.docPreview.wide {
		t.Fatalf("expected wide=true after clicking %q", locales.DocPreviewFillWidth())
	}

	// Zoom controls: A+ -> 110%, A- -> 100%, A- -> 90%, click 90% -> 100%.
	if err := tt.Click("A+"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.docPreview.zoom != 110 || !tt.HasText("110%") {
		t.Fatalf("after A+, zoom=%d texts=%q", a.docPreview.zoom, tt.Texts())
	}
	if err := tt.Click("A-"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("A-"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.docPreview.zoom != 90 || !tt.HasText("90%") {
		t.Fatalf("after two A-, zoom=%d", a.docPreview.zoom)
	}
	if err := tt.Click("90%"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.docPreview.zoom != 100 {
		t.Fatalf("after reset, zoom=%d, want 100", a.docPreview.zoom)
	}

	// Min/max clamping via stepZoom.
	for range 20 {
		a.docPreview.stepZoom(-1)
	}
	if a.docPreview.zoom != docZoomSteps[0] {
		t.Fatalf("min clamped zoom = %d, want %d", a.docPreview.zoom, docZoomSteps[0])
	}
	for range 20 {
		a.docPreview.stepZoom(1)
	}
	if a.docPreview.zoom != docZoomSteps[len(docZoomSteps)-1] {
		t.Fatalf("max clamped zoom = %d, want %d", a.docPreview.zoom, docZoomSteps[len(docZoomSteps)-1])
	}
	a.docPreview.zoom = 100
	bumpSig(a.signals().docPreviewRev)
	tt.Frame()

	// Copy button copies exact raw markdown.
	if err := tt.Click(locales.DocPreviewCopy()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := tt.Clipboard(); got != docBody {
		t.Fatalf("clipboard = %q, want %q", got, docBody)
	}

	// Light mode render check.
	tt.SetDark(false)
	tt.Frame()
	tt.Advance(150 * time.Millisecond)
	tt.Frame()
	shot(t, tt, "doc-preview-light")

	// Remote host hides local Finder / Open default buttons.
	a.docPreview.remote = true
	bumpSig(a.signals().docPreviewRev)
	tt.Frame()
	if tt.HasText(locales.FilesRevealIn(fileManager())) || tt.HasText(locales.FilesOpenDefault()) {
		t.Fatalf("remote host should hide local open/reveal actions; texts=%q", tt.Texts())
	}
	a.docPreview.remote = false
	bumpSig(a.signals().docPreviewRev)
	tt.Frame()

	// Escape closes preview.
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	tt.Frame()
	if a.docPreview.open {
		t.Fatalf("expected Escape to close docPreview")
	}
}

func TestDocPreviewStateStoreNormalBounds(t *testing.T) {
	path := filepath.Join(t.TempDir(), "window-state.json")
	want := mygo.WindowState{X: 120, Y: 80, Width: 960, Height: 720}
	full := want
	full.FullScreen, full.Maximized = true, true
	b, err := json.Marshal(map[string]mygo.WindowState{"doc-preview": full})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	s := &windowStateStore{path: path}
	loaded, err := s.LoadWindowStates()
	if err != nil {
		t.Fatal(err)
	}
	if loaded["doc-preview"] != want {
		t.Fatalf("loaded doc-preview state = %+v, want %+v", loaded["doc-preview"], want)
	}
	if err := s.SaveWindowStates(map[string]mygo.WindowState{"doc-preview": full}); err != nil {
		t.Fatal(err)
	}
	if loaded["doc-preview"] != want {
		t.Fatalf("saved doc-preview state = %+v, want %+v", loaded["doc-preview"], want)
	}
}
