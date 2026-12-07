package main

import (
	"fmt"
	"html"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"github.com/egoist/mygo/ui"
)

type docHTMLOptions struct {
	Title      string
	Markdown   string
	Palette    *palette
	MonoFamily string
	Wide       bool
	Zoom       int
}

// renderDocHTML renders Markdown into a self-contained, theme-aware HTML document
// suitable for loading directly into WebView via Page.LoadHTML.
func renderDocHTML(opts docHTMLOptions) string {
	pal := opts.Palette
	if pal == nil {
		pal = &darkPalette
	}
	zoom := opts.Zoom
	if zoom <= 0 {
		zoom = 100
	}
	themeMode := "light"
	if pal.dark {
		themeMode = "dark"
	}
	wideAttr := "false"
	if opts.Wide {
		wideAttr = "true"
	}
	bg := pal.card
	bgElev := pal.chip
	codeBg := pal.text.Alpha(0.055)
	codeBorder := pal.text.Alpha(0.11)
	htmlDivider := pal.text.Alpha(0.10)
	if pal.dark {
		codeBg = ui.RGBA(255, 255, 255, 0.065)
		codeBorder = ui.RGBA(255, 255, 255, 0.13)
		htmlDivider = ui.RGBA(255, 255, 255, 0.11)
	}
	quoteBg := pal.text.Alpha(0.035)
	if pal.dark {
		quoteBg = ui.RGBA(255, 255, 255, 0.03)
	}
	scrollThumb := pal.text.Alpha(0.22)
	scrollHover := pal.text.Alpha(0.36)
	accentLink := pal.accent
	if pal.dark {
		accentLink = pal.accent.Mix(ui.Hex("#ffffff"), 0.22)
	}
	importantCol := ui.Hex("#9b72f2")
	if !pal.dark {
		importantCol = ui.Hex("#7c3aed")
	}
	noteCol := pal.accent
	tipCol := pal.success
	warnCol := pal.attention
	cautionCol := pal.danger

	mono := strings.TrimSpace(opts.MonoFamily)
	if mono == "" {
		mono = `ui-monospace, "SF Mono", Menlo, Monaco, Consolas, monospace`
	} else {
		mono = fmt.Sprintf("%q, ui-monospace, \"SF Mono\", Menlo, monospace", mono)
	}

	body := renderMarkdownBody(opts.Markdown)
	title := html.EscapeString(opts.Title)
	if title == "" {
		title = "Markdown"
	}

	var b strings.Builder
	b.WriteString("<!doctype html>\n")
	fmt.Fprintf(&b, `<html data-theme="%s" data-wide="%s" style="--doc-zoom: %.4f;">`+"\n", themeMode, wideAttr, float64(zoom)/100.0)
	b.WriteString("<head>\n<meta charset=\"utf-8\">\n")
	fmt.Fprintf(&b, "<title>%s</title>\n", title)
	b.WriteString("<style>\n")
	fmt.Fprintf(&b, `:root {
  color-scheme: %s;
  --bg: %s;
  --bg-elev: %s;
  --text: %s;
  --text-muted: %s;
  --text-faint: %s;
  --divider: %s;
  --code-bg: %s;
  --code-border: %s;
  --quote-bg: %s;
  --link: %s;
  --scroll-thumb: %s;
  --scroll-hover: %s;
  --note: %s;
  --tip: %s;
  --important: %s;
  --warning: %s;
  --caution: %s;
  --mono: %s;
  --sans: -apple-system, BlinkMacSystemFont, "SF Pro Text", "PingFang SC", "Hiragino Sans GB", "Microsoft YaHei", sans-serif;
}
* { box-sizing: border-box; }
html, body {
  margin: 0;
  padding: 0;
  background: var(--bg);
  color: var(--text);
  font-family: var(--sans);
  font-size: calc(15px * var(--doc-zoom, 1));
  line-height: 1.68;
  -webkit-font-smoothing: antialiased;
  text-rendering: optimizeLegibility;
}
::-webkit-scrollbar { width: 10px; height: 10px; }
::-webkit-scrollbar-track { background: transparent; }
::-webkit-scrollbar-thumb {
  background: var(--scroll-thumb);
  border-radius: 999px;
  border: 2px solid transparent;
  background-clip: content-box;
}
::-webkit-scrollbar-thumb:hover {
  background: var(--scroll-hover);
  border: 2px solid transparent;
  background-clip: content-box;
}
.doc-wrap {
  width: 100%%;
  max-width: 880px;
  margin: 0 auto;
  padding: 28px 40px 64px;
  transition: max-width 140ms ease;
}
html[data-wide="true"] .doc-wrap {
  max-width: none;
}
.doc-wrap > :first-child { margin-top: 0; }
.doc-wrap > :last-child { margin-bottom: 0; }
h1, h2, h3, h4, h5, h6 {
  color: var(--text);
  font-weight: 650;
  line-height: 1.3;
  letter-spacing: -0.015em;
  margin: 1.45em 0 0.6em;
}
h1 {
  font-size: 1.8em;
  padding-bottom: 0.42em;
  border-bottom: 1px solid var(--divider);
  margin-bottom: 0.85em;
}
h2 {
  font-size: 1.36em;
  padding-bottom: 0.28em;
  border-bottom: 1px solid var(--divider);
}
h3 { font-size: 1.15em; }
h4 { font-size: 1.02em; }
h5, h6 { font-size: 0.94em; color: var(--text-muted); }
p { margin: 0.65em 0; }
a {
  color: var(--link);
  text-decoration: none;
}
a:hover { text-decoration: underline; }
hr {
  border: 0;
  height: 1px;
  background: var(--divider);
  margin: 1.5em 0;
}
ul, ol {
  margin: 0.6em 0 0.85em;
  padding-left: 1.55em;
}
li { margin: 0.32em 0; }
li > p { margin: 0.28em 0; }
li.task-item {
  list-style: none;
  margin-left: -1.3em;
}
li.task-item input[type="checkbox"] {
  margin: 0 0.55em 0 0;
  vertical-align: -0.1em;
  accent-color: var(--link);
}
code {
  font-family: var(--mono);
  font-size: 0.86em;
  padding: 0.12em 0.45em;
  border-radius: 6px;
  background: var(--code-bg);
  border: 1px solid var(--code-border);
  color: var(--text);
  word-break: break-word;
}
.code-block {
  position: relative;
  margin: 0.95em 0;
  border-radius: 10px;
  background: var(--bg-elev);
  border: 1px solid var(--divider);
  overflow: hidden;
}
.code-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 6px 10px 6px 14px;
  border-bottom: 1px solid var(--divider);
  font-size: 0.78em;
  color: var(--text-muted);
}
.code-lang {
  font-family: var(--mono);
  text-transform: lowercase;
  opacity: 0.85;
}
.copy-code-btn {
  appearance: none;
  border: 1px solid var(--code-border);
  background: var(--code-bg);
  color: var(--text-muted);
  border-radius: 6px;
  padding: 2px 8px;
  font-family: var(--sans);
  font-size: 11px;
  line-height: 1.5;
  cursor: pointer;
}
.copy-code-btn:hover { color: var(--text); }
pre {
  margin: 0;
  padding: 13px 16px;
  overflow-x: auto;
  font-family: var(--mono);
  font-size: 0.86em;
  line-height: 1.56;
}
pre code {
  padding: 0;
  border: 0;
  background: transparent;
  border-radius: 0;
  font-size: inherit;
  word-break: normal;
}
blockquote {
  margin: 0.95em 0;
  padding: 10px 16px;
  border-left: 3px solid var(--divider);
  background: var(--quote-bg);
  border-radius: 0 8px 8px 0;
  color: var(--text-muted);
}
blockquote > :first-child { margin-top: 0; }
blockquote > :last-child { margin-bottom: 0; }
.callout {
  margin: 1em 0;
  padding: 12px 16px;
  border-radius: 10px;
  border: 1px solid var(--divider);
  border-left-width: 3.5px;
  background: var(--quote-bg);
}
.callout-title {
  display: flex;
  align-items: center;
  gap: 7px;
  font-size: 0.86em;
  font-weight: 650;
  letter-spacing: 0.01em;
  margin-bottom: 6px;
}
.callout-icon {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 15px;
  height: 15px;
  flex-shrink: 0;
}
.callout-body > :first-child { margin-top: 0; }
.callout-body > :last-child { margin-bottom: 0; }
.callout-note {
  border-left-color: var(--note);
  background: color-mix(in srgb, var(--note) 8%%, transparent);
}
.callout-note .callout-title { color: var(--note); }
.callout-tip {
  border-left-color: var(--tip);
  background: color-mix(in srgb, var(--tip) 8%%, transparent);
}
.callout-tip .callout-title { color: var(--tip); }
.callout-important {
  border-left-color: var(--important);
  background: color-mix(in srgb, var(--important) 10%%, transparent);
}
.callout-important .callout-title { color: var(--important); }
.callout-warning {
  border-left-color: var(--warning);
  background: color-mix(in srgb, var(--warning) 9%%, transparent);
}
.callout-warning .callout-title { color: var(--warning); }
.callout-caution {
  border-left-color: var(--caution);
  background: color-mix(in srgb, var(--caution) 9%%, transparent);
}
.callout-caution .callout-title { color: var(--caution); }
.table-wrap {
  margin: 1em 0;
  overflow-x: auto;
  border: 1px solid var(--divider);
  border-radius: 9px;
}
table {
  width: 100%%;
  border-collapse: collapse;
  font-size: 0.93em;
}
th, td {
  padding: 8px 12px;
  border-bottom: 1px solid var(--divider);
  border-right: 1px solid var(--divider);
}
th:last-child, td:last-child { border-right: 0; }
tr:last-child td { border-bottom: 0; }
th {
  background: var(--bg-elev);
  font-weight: 600;
  text-align: left;
}
`,
		themeMode,
		cssColor(bg),
		cssColor(bgElev),
		cssColor(pal.text),
		cssColor(pal.textMuted),
		cssColor(pal.textFaint),
		cssColor(htmlDivider),
		cssColor(codeBg),
		cssColor(codeBorder),
		cssColor(quoteBg),
		cssColor(accentLink),
		cssColor(scrollThumb),
		cssColor(scrollHover),
		cssColor(noteCol),
		cssColor(tipCol),
		cssColor(importantCol),
		cssColor(warnCol),
		cssColor(cautionCol),
		mono,
	)
	b.WriteString("</style>\n</head>\n<body>\n<main class=\"doc-wrap\">\n")
	b.WriteString(body)
	b.WriteString("\n</main>\n<script>\n")
	b.WriteString(`window.__keroDocLayout = function(wide, zoom) {
  var root = document.documentElement;
  root.setAttribute('data-wide', wide ? 'true' : 'false');
  root.style.setProperty('--doc-zoom', String((zoom || 100) / 100));
};
document.addEventListener('click', function(e) {
  var btn = e.target.closest && e.target.closest('.copy-code-btn');
  if (!btn) return;
  var block = btn.closest('.code-block');
  var code = block && block.querySelector('pre code');
  if (!code) return;
  var text = code.textContent || '';
  var done = function() {
    var prev = btn.textContent;
    btn.textContent = '✓';
    setTimeout(function() { btn.textContent = prev; }, 1200);
  };
  if (navigator.clipboard && navigator.clipboard.writeText) {
    navigator.clipboard.writeText(text).then(done).catch(function() {});
    return;
  }
  var ta = document.createElement('textarea');
  ta.value = text;
  ta.style.position = 'fixed';
  ta.style.opacity = '0';
  document.body.appendChild(ta);
  ta.select();
  try { document.execCommand('copy'); done(); } catch (_) {}
  document.body.removeChild(ta);
});
`)
	b.WriteString("</script>\n</body>\n</html>\n")
	return b.String()
}

func cssColor(c ui.Color) string {
	s := c.SRGB()
	if s.A == 255 {
		return fmt.Sprintf("rgb(%d, %d, %d)", s.R, s.G, s.B)
	}
	return fmt.Sprintf("rgba(%d, %d, %d, %.4f)", s.R, s.G, s.B, float64(s.A)/255.0)
}

func cssHex(c ui.Color) string {
	s := c.SRGB()
	return fmt.Sprintf("#%02x%02x%02x", s.R, s.G, s.B)
}

// renderMarkdownBody converts Markdown into safe HTML (no raw HTML passthrough).
func renderMarkdownBody(md string) string {
	md = strings.ReplaceAll(md, "\r\n", "\n")
	md = strings.ReplaceAll(md, "\r", "\n")
	lines := strings.Split(md, "\n")
	var out strings.Builder
	renderBlocks(lines, &out)
	return strings.TrimSpace(out.String())
}

func renderBlocks(lines []string, out *strings.Builder) {
	for i := 0; i < len(lines); {
		line := lines[i]
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			i++
			continue
		}

		// Fenced code block (``` or ~~~).
		if fenceChar, fenceLen, lang, ok := parseFenceStart(line); ok {
			i++
			start := i
			for i < len(lines) && !isFenceEnd(lines[i], fenceChar, fenceLen) {
				i++
			}
			code := strings.Join(lines[start:i], "\n")
			if i < len(lines) {
				i++
			}
			writeCodeBlock(out, lang, code)
			continue
		}

		// ATX heading (# .. ######).
		if level, text, ok := parseHeading(line); ok {
			fmt.Fprintf(out, "<h%d>%s</h%d>\n", level, renderInline(text), level)
			i++
			continue
		}

		// Thematic break (---, ***, ___).
		if isThematicBreak(trimmed) {
			out.WriteString("<hr>\n")
			i++
			continue
		}

		// Blockquote or GitHub Alert (> ...).
		if isQuoteLine(line) {
			var qLines []string
			for i < len(lines) && (isQuoteLine(lines[i]) || (strings.TrimSpace(lines[i]) != "" && !startsBlock(lines[i]) && len(qLines) > 0 && strings.TrimSpace(qLines[len(qLines)-1]) != "")) {
				qLines = append(qLines, stripQuotePrefix(lines[i]))
				i++
			}
			writeQuoteOrCallout(out, qLines)
			continue
		}

		// GFM table (header line + separator line).
		if i+1 < len(lines) {
			if aligns, ok := parseTableSeparator(lines[i+1]); ok && strings.Contains(lines[i], "|") {
				headers := splitTableCells(lines[i])
				if len(headers) == len(aligns) && len(aligns) > 0 {
					i += 2
					var rows [][]string
					for i < len(lines) {
						rowTrim := strings.TrimSpace(lines[i])
						if rowTrim == "" || !strings.Contains(lines[i], "|") || startsBlock(lines[i]) {
							break
						}
						rows = append(rows, splitTableCells(lines[i]))
						i++
					}
					writeTable(out, headers, aligns, rows)
					continue
				}
			}
		}

		// List (unordered or ordered).
		if _, _, _, _, ok := parseListItem(line); ok {
			next := renderList(lines, i, out)
			i = next
			continue
		}

		// Paragraph: accumulate until blank line or new block starter.
		var para []string
		for i < len(lines) {
			cur := lines[i]
			if strings.TrimSpace(cur) == "" {
				break
			}
			if len(para) > 0 && startsBlock(cur) {
				break
			}
			para = append(para, strings.TrimSpace(cur))
			i++
		}
		fmt.Fprintf(out, "<p>%s</p>\n", renderInline(strings.Join(para, " ")))
	}
}

func startsBlock(line string) bool {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		return true
	}
	if _, _, _, ok := parseFenceStart(line); ok {
		return true
	}
	if _, _, ok := parseHeading(line); ok {
		return true
	}
	if isThematicBreak(trimmed) || isQuoteLine(line) {
		return true
	}
	if _, _, _, _, ok := parseListItem(line); ok {
		return true
	}
	return false
}

func parseFenceStart(line string) (char byte, length int, lang string, ok bool) {
	trimmed := strings.TrimLeft(line, " \t")
	if len(trimmed) < 3 {
		return 0, 0, "", false
	}
	ch := trimmed[0]
	if ch != '`' && ch != '~' {
		return 0, 0, "", false
	}
	n := 0
	for n < len(trimmed) && trimmed[n] == ch {
		n++
	}
	if n < 3 {
		return 0, 0, "", false
	}
	info := strings.TrimSpace(trimmed[n:])
	if ch == '`' && strings.ContainsRune(info, '`') {
		return 0, 0, "", false
	}
	if fields := strings.Fields(info); len(fields) > 0 {
		lang = fields[0]
	}
	return ch, n, lang, true
}

func isFenceEnd(line string, ch byte, minLen int) bool {
	trimmed := strings.TrimSpace(line)
	if len(trimmed) < minLen {
		return false
	}
	for i := 0; i < len(trimmed); i++ {
		if trimmed[i] != ch {
			return false
		}
	}
	return true
}

func writeCodeBlock(out *strings.Builder, lang, code string) {
	out.WriteString(`<div class="code-block">`)
	out.WriteString(`<div class="code-head">`)
	if lang != "" {
		fmt.Fprintf(out, `<span class="code-lang">%s</span>`, html.EscapeString(lang))
	} else {
		out.WriteString(`<span class="code-lang">code</span>`)
	}
	out.WriteString(`<button type="button" class="copy-code-btn">Copy</button>`)
	out.WriteString(`</div>`)
	out.WriteString(`<pre><code>`)
	out.WriteString(html.EscapeString(code))
	out.WriteString("</code></pre></div>\n")
}

func parseHeading(line string) (int, string, bool) {
	trimmed := strings.TrimLeft(line, " ")
	if len(line)-len(trimmed) > 3 {
		return 0, "", false
	}
	level := 0
	for level < len(trimmed) && level < 6 && trimmed[level] == '#' {
		level++
	}
	if level == 0 || level >= len(trimmed) || (trimmed[level] != ' ' && trimmed[level] != '\t') {
		return 0, "", false
	}
	text := strings.TrimSpace(trimmed[level:])
	text = strings.TrimRight(text, "# \t")
	return level, text, true
}

func isThematicBreak(trimmed string) bool {
	if len(trimmed) < 3 {
		return false
	}
	var marker byte
	count := 0
	for i := 0; i < len(trimmed); i++ {
		ch := trimmed[i]
		if ch == ' ' || ch == '\t' {
			continue
		}
		if ch != '-' && ch != '*' && ch != '_' {
			return false
		}
		if marker == 0 {
			marker = ch
		} else if ch != marker {
			return false
		}
		count++
	}
	return count >= 3
}

func isQuoteLine(line string) bool {
	trimmed := strings.TrimLeft(line, " ")
	return len(line)-len(trimmed) <= 3 && strings.HasPrefix(trimmed, ">")
}

func stripQuotePrefix(line string) string {
	trimmed := strings.TrimLeft(line, " ")
	if strings.HasPrefix(trimmed, "> ") {
		return trimmed[2:]
	}
	if strings.HasPrefix(trimmed, ">") {
		return trimmed[1:]
	}
	return line
}

type alertSpec struct {
	kind  string
	label string
	icon  string
}

var githubAlerts = map[string]alertSpec{
	"NOTE": {
		kind:  "note",
		label: "说明 · NOTE",
		icon:  `<svg viewBox="0 0 16 16" width="14" height="14" fill="currentColor"><path d="M8 1.5a6.5 6.5 0 1 0 0 13 6.5 6.5 0 0 0 0-13Zm0 1.2a5.3 5.3 0 1 1 0 10.6 5.3 5.3 0 0 1 0-10.6ZM7.25 7h1.5v4.5h-1.5V7Zm0-2.5h1.5V6h-1.5V4.5Z"/></svg>`,
	},
	"TIP": {
		kind:  "tip",
		label: "提示 · TIP",
		icon:  `<svg viewBox="0 0 16 16" width="14" height="14" fill="currentColor"><path d="M8 1.5a4.5 4.5 0 0 0-2.75 8.06c.42.33.75.77.75 1.29V11.5h4v-.65c0-.52.33-.96.75-1.29A4.5 4.5 0 0 0 8 1.5Zm-1.5 11.25h3v1a1.5 1.5 0 0 1-3 0v-1Z"/></svg>`,
	},
	"IMPORTANT": {
		kind:  "important",
		label: "重要 · IMPORTANT",
		icon:  `<svg viewBox="0 0 16 16" width="14" height="14" fill="currentColor"><path d="M9.2 1.5 3.6 8.8h4l-.8 5.7 5.6-7.3h-4l.8-5.7Z"/></svg>`,
	},
	"WARNING": {
		kind:  "warning",
		label: "警告 · WARNING",
		icon:  `<svg viewBox="0 0 16 16" width="14" height="14" fill="currentColor"><path d="M8 1.7 1.3 13.8h13.4L8 1.7Zm-.7 4.4h1.4v4.1H7.3V6.1Zm0 5.2h1.4v1.4H7.3v-1.4Z"/></svg>`,
	},
	"CAUTION": {
		kind:  "caution",
		label: "注意 · CAUTION",
		icon:  `<svg viewBox="0 0 16 16" width="14" height="14" fill="currentColor"><path d="M5.2 1.5h5.6l3.7 3.7v5.6l-3.7 3.7H5.2L1.5 10.8V5.2l3.7-3.7ZM7.3 4.5v4.4h1.4V4.5H7.3Zm0 5.6v1.4h1.4v-1.4H7.3Z"/></svg>`,
	},
}

var alertRe = regexp.MustCompile(`^\[!(NOTE|TIP|IMPORTANT|WARNING|CAUTION)\]\s*(.*)$`)

func writeQuoteOrCallout(out *strings.Builder, qLines []string) {
	if len(qLines) > 0 {
		if m := alertRe.FindStringSubmatch(strings.TrimSpace(qLines[0])); m != nil {
			spec := githubAlerts[m[1]]
			rest := append([]string(nil), qLines[1:]...)
			if strings.TrimSpace(m[2]) != "" {
				rest = append([]string{strings.TrimSpace(m[2])}, rest...)
			}
			var inner strings.Builder
			renderBlocks(rest, &inner)
			fmt.Fprintf(out, `<div class="callout callout-%s"><div class="callout-title"><span class="callout-icon">%s</span><span>%s</span></div><div class="callout-body">%s</div></div>`+"\n",
				spec.kind, spec.icon, html.EscapeString(spec.label), inner.String())
			return
		}
	}
	var inner strings.Builder
	renderBlocks(qLines, &inner)
	fmt.Fprintf(out, "<blockquote>\n%s\n</blockquote>\n", strings.TrimSpace(inner.String()))
}

func splitTableCells(line string) []string {
	s := strings.TrimSpace(line)
	s = strings.TrimPrefix(s, "|")
	s = strings.TrimSuffix(s, "|")
	var cells []string
	var cur strings.Builder
	escaped := false
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if escaped {
			cur.WriteByte(ch)
			escaped = false
			continue
		}
		if ch == '\\' {
			escaped = true
			cur.WriteByte(ch)
			continue
		}
		if ch == '|' {
			cells = append(cells, strings.TrimSpace(cur.String()))
			cur.Reset()
			continue
		}
		cur.WriteByte(ch)
	}
	cells = append(cells, strings.TrimSpace(cur.String()))
	return cells
}

func parseTableSeparator(line string) ([]string, bool) {
	if !strings.Contains(line, "|") {
		return nil, false
	}
	parts := splitTableCells(line)
	if len(parts) == 0 {
		return nil, false
	}
	aligns := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if len(p) < 3 {
			return nil, false
		}
		left := strings.HasPrefix(p, ":")
		right := strings.HasSuffix(p, ":")
		mid := strings.TrimSuffix(strings.TrimPrefix(p, ":"), ":")
		if len(mid) == 0 {
			return nil, false
		}
		for i := 0; i < len(mid); i++ {
			if mid[i] != '-' {
				return nil, false
			}
		}
		switch {
		case left && right:
			aligns = append(aligns, "center")
		case right:
			aligns = append(aligns, "right")
		default:
			aligns = append(aligns, "left")
		}
	}
	return aligns, true
}

func writeTable(out *strings.Builder, headers, aligns []string, rows [][]string) {
	out.WriteString(`<div class="table-wrap"><table><thead><tr>`)
	for i, h := range headers {
		align := "left"
		if i < len(aligns) {
			align = aligns[i]
		}
		fmt.Fprintf(out, `<th style="text-align:%s">%s</th>`, align, renderInline(h))
	}
	out.WriteString("</tr></thead><tbody>")
	for _, row := range rows {
		out.WriteString("<tr>")
		for i := range headers {
			align := "left"
			if i < len(aligns) {
				align = aligns[i]
			}
			cell := ""
			if i < len(row) {
				cell = row[i]
			}
			fmt.Fprintf(out, `<td style="text-align:%s">%s</td>`, align, renderInline(cell))
		}
		out.WriteString("</tr>")
	}
	out.WriteString("</tbody></table></div>\n")
}

func parseListItem(line string) (indent int, ordered bool, start int, text string, ok bool) {
	for indent < len(line) && (line[indent] == ' ' || line[indent] == '\t') {
		indent++
	}
	rest := line[indent:]
	if len(rest) >= 2 && (rest[0] == '-' || rest[0] == '*' || rest[0] == '+') && (rest[1] == ' ' || rest[1] == '\t') {
		return indent, false, 0, strings.TrimSpace(rest[2:]), true
	}
	j := 0
	for j < len(rest) && j < 9 && rest[j] >= '0' && rest[j] <= '9' {
		j++
	}
	if j > 0 && j+1 < len(rest) && (rest[j] == '.' || rest[j] == ')') && (rest[j+1] == ' ' || rest[j+1] == '\t') {
		n, _ := strconv.Atoi(rest[:j])
		if n <= 0 {
			n = 1
		}
		return indent, true, n, strings.TrimSpace(rest[j+2:]), true
	}
	return 0, false, 0, "", false
}

func renderList(lines []string, i int, out *strings.Builder) int {
	baseIndent, ordered, startNum, _, ok := parseListItem(lines[i])
	if !ok {
		return i
	}
	tag := "ul"
	if ordered {
		tag = "ol"
		if startNum != 1 {
			fmt.Fprintf(out, `<ol start="%d">`+"\n", startNum)
		} else {
			out.WriteString("<ol>\n")
		}
	} else {
		out.WriteString("<ul>\n")
	}

	for i < len(lines) {
		indent, curOrdered, _, itemText, isItem := parseListItem(lines[i])
		if !isItem || indent < baseIndent || (indent == baseIndent && curOrdered != ordered) {
			break
		}
		if indent > baseIndent {
			i = renderList(lines, i, out)
			continue
		}
		i++
		var cont []string
		for i < len(lines) {
			if strings.TrimSpace(lines[i]) == "" {
				break
			}
			if subIndent, _, _, _, subIsItem := parseListItem(lines[i]); subIsItem {
				if subIndent <= baseIndent {
					break
				}
				break
			}
			if startsBlock(lines[i]) {
				break
			}
			cont = append(cont, strings.TrimSpace(lines[i]))
			i++
		}
		fullText := itemText
		if len(cont) > 0 {
			fullText += " " + strings.Join(cont, " ")
		}

		cls := ""
		checkbox := ""
		if !ordered {
			switch {
			case strings.HasPrefix(fullText, "[ ] "):
				cls = ` class="task-item"`
				checkbox = `<input type="checkbox" disabled>`
				fullText = strings.TrimSpace(fullText[4:])
			case strings.HasPrefix(fullText, "[x] ") || strings.HasPrefix(fullText, "[X] "):
				cls = ` class="task-item"`
				checkbox = `<input type="checkbox" checked disabled>`
				fullText = strings.TrimSpace(fullText[4:])
			}
		}
		fmt.Fprintf(out, "<li%s>%s%s", cls, checkbox, renderInline(fullText))
		if i < len(lines) {
			if subIndent, _, _, _, subIsItem := parseListItem(lines[i]); subIsItem && subIndent > baseIndent {
				out.WriteByte('\n')
				i = renderList(lines, i, out)
			}
		}
		out.WriteString("</li>\n")
	}

	fmt.Fprintf(out, "</%s>\n", tag)
	return i
}

// renderInline formats inline code, links, bold, italic, and strikethrough safely.
func renderInline(s string) string {
	// Extract inline code spans first so formatting inside backticks is never parsed.
	var tokens []string
	var buf strings.Builder
	for i := 0; i < len(s); {
		if s[i] == '`' {
			ticks := 0
			for i+ticks < len(s) && s[i+ticks] == '`' {
				ticks++
			}
			closeIdx := -1
			for j := i + ticks; j+ticks <= len(s); j++ {
				if s[j] == '`' {
					k := 0
					for j+k < len(s) && s[j+k] == '`' {
						k++
					}
					if k == ticks {
						closeIdx = j
						break
					}
					j += k - 1
				}
			}
			if closeIdx >= 0 {
				rawCode := s[i+ticks : closeIdx]
				if len(rawCode) >= 2 && rawCode[0] == ' ' && rawCode[len(rawCode)-1] == ' ' && strings.TrimSpace(rawCode) != "" {
					rawCode = rawCode[1 : len(rawCode)-1]
				}
				ph := fmt.Sprintf("\x00KERO_CODE_%d\x00", len(tokens))
				tokens = append(tokens, "<code>"+html.EscapeString(rawCode)+"</code>")
				buf.WriteString(ph)
				i = closeIdx + ticks
				continue
			}
		}
		buf.WriteByte(s[i])
		i++
	}

	// Extract Markdown links [text](url) and autolinks <url> into tokens.
	mid := extractLinks(buf.String(), &tokens)
	escaped := html.EscapeString(mid)

	// Emphasis & strikethrough.
	escaped = boldItalicRe.ReplaceAllString(escaped, "<strong><em>$1</em></strong>")
	escaped = boldStarRe.ReplaceAllString(escaped, "<strong>$1</strong>")
	escaped = boldUnderRe.ReplaceAllString(escaped, "<strong>$1</strong>")
	escaped = strikeRe.ReplaceAllString(escaped, "<del>$1</del>")
	escaped = italicStarRe.ReplaceAllString(escaped, "<em>$1</em>")
	escaped = italicUnderRe.ReplaceAllString(escaped, "$1<em>$2</em>$3")

	for idx, tok := range tokens {
		escaped = strings.ReplaceAll(escaped, fmt.Sprintf("\x00KERO_CODE_%d\x00", idx), tok)
	}
	return escaped
}

var (
	mdLinkRe      = regexp.MustCompile(`\[([^\]]+)\]\(([^)\s]+)(?:\s+"([^"]*)")?\)`)
	autoLinkRe    = regexp.MustCompile(`<((?:https?|mailto):[^>\s]+)>`)
	boldItalicRe  = regexp.MustCompile(`\*\*\*([^*]+?)\*\*\*`)
	boldStarRe    = regexp.MustCompile(`\*\*([^*]+?)\*\*`)
	boldUnderRe   = regexp.MustCompile(`__([^_]+?)__`)
	strikeRe      = regexp.MustCompile(`~~([^~]+?)~~`)
	italicStarRe  = regexp.MustCompile(`\*([^*\n]+?)\*`)
	italicUnderRe = regexp.MustCompile(`(^|[^a-zA-Z0-9_])_([^_\n]+?)_([^a-zA-Z0-9_]|$)`)
)

func extractLinks(s string, tokens *[]string) string {
	s = mdLinkRe.ReplaceAllStringFunc(s, func(match string) string {
		m := mdLinkRe.FindStringSubmatch(match)
		label, href, title := m[1], m[2], m[3]
		if !isSafeLinkURL(href) {
			return label
		}
		ph := fmt.Sprintf("\x00KERO_CODE_%d\x00", len(*tokens))
		titleAttr := ""
		if title != "" {
			titleAttr = fmt.Sprintf(` title="%s"`, html.EscapeString(title))
		}
		*tokens = append(*tokens, fmt.Sprintf(`<a href="%s"%s>%s</a>`, html.EscapeString(href), titleAttr, renderInline(label)))
		return ph
	})
	s = autoLinkRe.ReplaceAllStringFunc(s, func(match string) string {
		m := autoLinkRe.FindStringSubmatch(match)
		href := m[1]
		if !isSafeLinkURL(href) {
			return href
		}
		ph := fmt.Sprintf("\x00KERO_CODE_%d\x00", len(*tokens))
		*tokens = append(*tokens, fmt.Sprintf(`<a href="%s">%s</a>`, html.EscapeString(href), html.EscapeString(href)))
		return ph
	})
	return s
}

func isSafeLinkURL(raw string) bool {
	u := strings.TrimSpace(raw)
	if u == "" {
		return false
	}
	for _, r := range u {
		if unicode.IsControl(r) {
			return false
		}
	}
	if strings.HasPrefix(u, "#") {
		return true
	}
	lower := strings.ToLower(u)
	return strings.HasPrefix(lower, "https://") ||
		strings.HasPrefix(lower, "http://") ||
		strings.HasPrefix(lower, "mailto:")
}
