package main

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"kero/internal/client"
	"kero/internal/proto"
	"kero/locales"
)

const (
	docModeRead   = "read"
	docModeSource = "source"
)

var docZoomSteps = []int{75, 85, 90, 100, 110, 125, 140, 150}

type docPreviewState struct {
	win    *mygo.Window
	web    *mygo.WebView
	webErr string
	open   bool

	sessionID string
	paneID    string
	host      string
	remote    bool
	path      string
	rel       string

	mode string // docModeRead or docModeSource
	wide bool
	zoom int // percentage, default 100

	loadGen uint64
	busy    bool
	err     string
	gone    bool
	large   bool
	binary  bool

	raw          string
	editor       *editor.State
	renderedHTML string
	renderedSig  string
	webSig       string
	webLayoutSig string
	webReady     bool

	copiedUntil time.Time
	toast       string
}

func (d *docPreviewState) ensureDefaults() {
	if d.mode != docModeSource {
		d.mode = docModeRead
	}
	if d.zoom <= 0 {
		d.zoom = 100
	}
}

func (d *docPreviewState) stepZoom(delta int) {
	d.ensureDefaults()
	idx := slices.Index(docZoomSteps, d.zoom)
	if idx < 0 {
		idx = slices.Index(docZoomSteps, 100)
	}
	next := min(max(idx+delta, 0), len(docZoomSteps)-1)
	d.zoom = docZoomSteps[next]
}

func docPreviewRel(docPath string) string {
	if docPath == "" {
		return ""
	}
	clean := filepath.Clean(docPath)
	base := filepath.Base(clean)
	parent := filepath.Base(filepath.Dir(clean))
	if parent == "" || parent == "." || parent == string(filepath.Separator) {
		return base
	}
	return filepath.Join(parent, base)
}

func (a *App) openDocPreview(s *proto.Session, paneID, docPath string) {
	if s == nil || docPath == "" {
		return
	}
	h := a.hostOf(s.ID)
	if h == nil || h.cl == nil {
		if ph := a.hostOf(paneID); ph != nil {
			h = ph
		}
	}
	d := &a.docPreview
	d.ensureDefaults()
	d.loadGen++
	gen := d.loadGen

	d.open = true
	d.sessionID = s.ID
	d.paneID = paneID
	if h != nil {
		d.host = h.name
		d.remote = h.remote()
	} else {
		d.host = ""
		d.remote = false
	}
	d.path = docPath
	d.rel = docPreviewRel(docPath)
	d.err = ""
	d.gone = false
	d.large = false
	d.binary = false
	d.raw = ""
	d.editor = nil
	d.renderedHTML = ""
	d.renderedSig = ""
	d.webSig = ""
	d.webLayoutSig = ""
	d.copiedUntil = time.Time{}
	d.toast = ""

	if h != nil && h.cl != nil {
		d.busy = true
		a.loadDocPreview(h.cl, docPath, gen)
	} else {
		d.busy = false
		if h != nil {
			d.err = locales.HostNotConnected(h.label())
		}
	}

	if a.win == nil {
		return
	}
	title := filepath.Base(docPath)
	if d.win != nil {
		d.win.SetTitle(title)
		if d.win.IsMinimized() {
			d.win.Restore()
		}
		d.win.Show()
		d.win.Focus()
		bumpSig(a.signals().docPreviewRev)
		return
	}
	d.win = newAuxiliaryWindow(a.win, mygo.WindowOptions{
		Title: title, Width: 960, Height: 720, MinWidth: 680, MinHeight: 460,
		StateKey: "doc-preview",
		Content:  ui.View(a.docPreviewView),
	})
	d.win.OnClosed(func() {
		a.resetDocPreviewWindow()
	})
	bumpSig(a.signals().docPreviewRev)
}

func (a *App) loadDocPreview(cl *client.Client, docPath string, gen uint64) {
	go func() {
		var st proto.FSStat
		var data []byte
		err := cl.Call("fs.stat", proto.FSStatParams{Path: docPath}, &st)
		if err == nil && st.Exists && !st.Dir && st.Size <= maxView {
			var r proto.FSRead
			err = cl.Call("fs.read", proto.FSReadParams{Path: docPath, Max: maxView}, &r)
			data = r.Data
		}
		a.update(func() {
			d := &a.docPreview
			if d.loadGen != gen || !d.open {
				return
			}
			d.busy = false
			if err != nil {
				d.err = err.Error()
			} else {
				d.err = ""
				d.gone = !st.Exists || st.Dir
				d.large = !d.gone && st.Size > maxView
				d.binary = !d.gone && !d.large && isBinary(data)
				if !d.gone && !d.large && !d.binary {
					a.setDocPreviewText(string(data))
				}
			}
			if d.win != nil {
				bumpSig(a.signals().docPreviewRev)
			}
		})
	}()
}

func (a *App) setDocPreviewText(text string) {
	d := &a.docPreview
	d.ensureDefaults()
	d.busy = false
	d.err = ""
	d.gone = false
	d.large = false
	d.binary = false
	d.raw = text
	buf := editor.NewBuffer(text)
	lang := editor.LanguageFor(filepath.Base(d.path))
	if lang == nil {
		lang = editor.LanguageFor("doc.md")
	}
	buf.SetLanguage(lang)
	d.editor = &editor.State{
		Buffer:          buf,
		ReadOnly:        true,
		SoftWrap:        true,
		NoScrollPastEnd: true,
	}
	d.renderedHTML = ""
	d.renderedSig = ""
	d.webSig = ""
	d.webLayoutSig = ""
}

func (a *App) closeDocPreview() {
	if a.docPreview.win != nil {
		a.docPreview.win.Close()
		return
	}
	a.resetDocPreviewWindow()
}

func (a *App) resetDocPreviewWindow() {
	d := &a.docPreview
	d.loadGen++
	if d.web != nil {
		d.web.Destroy()
		d.web = nil
	}
	d.win = nil
	d.open = false
	d.busy = false
	d.webReady = false
	d.webErr = ""
	d.webSig = ""
	d.webLayoutSig = ""
	d.renderedHTML = ""
	d.renderedSig = ""
	d.editor = nil
	d.toast = ""
}

func (a *App) ensureDocWebView(pal *palette) {
	d := &a.docPreview
	if d.win == nil || d.web != nil || d.webErr != "" {
		return
	}
	v, err := d.win.NewWebView(mygo.WebViewOptions{
		BackgroundColor: cssHex(pal.card),
	})
	if err != nil {
		d.webErr = err.Error()
		return
	}
	d.web = v
	page := v.Page()
	page.OnDidFinishLoad(func() {
		a.update(func() {
			if a.docPreview.web != v {
				return
			}
			a.docPreview.webReady = true
			a.applyDocWebLayout()
			if a.docPreview.win != nil {
				bumpSig(a.signals().docPreviewRev)
			}
		})
	})
	page.OnWillNavigate(func(e *mygo.NavigateEvent) {
		if e.URL == "" || e.URL == "about:blank" || strings.HasPrefix(e.URL, "about:blank#") {
			return
		}
		e.PreventDefault()
		lower := strings.ToLower(e.URL)
		if e.UserInitiated && (strings.HasPrefix(lower, "https://") || strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "mailto:")) {
			mygo.Shell.OpenExternal(e.URL)
		}
	})
	page.SetWindowOpenHandler(func(req mygo.WindowOpenRequest) *mygo.WindowOptions {
		lower := strings.ToLower(req.URL)
		if strings.HasPrefix(lower, "https://") || strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "mailto:") {
			mygo.Shell.OpenExternal(req.URL)
		}
		return nil
	})
	page.OnRenderProcessGone(func(string) {
		a.update(func() {
			if a.docPreview.web != v {
				return
			}
			a.docPreview.webSig = ""
			a.docPreview.webLayoutSig = ""
			a.docPreview.webReady = false
			if a.docPreview.win != nil {
				a.docPreview.win.Invalidate()
			}
		})
	})
}

func (a *App) applyDocWebLayout() {
	d := &a.docPreview
	if d.web == nil || d.web.IsDestroyed() || !d.webReady {
		return
	}
	sig := fmt.Sprintf("%t|%d", d.wide, d.zoom)
	if d.webLayoutSig == sig {
		return
	}
	d.webLayoutSig = sig
	v := d.web
	js := fmt.Sprintf("window.__keroDocLayout && window.__keroDocLayout(%t, %d);", d.wide, d.zoom)
	go func() {
		if !v.IsDestroyed() {
			_, _ = v.Page().Eval(js)
		}
	}()
}

func (a *App) docPreviewView() {
	c := ui.Current()
	sig := a.signals()
	d := &a.docPreview
	d.ensureDefaults()

	bump := func() { bumpSig(sig.docPreviewRev) }
	ui.Shortcut(0, ui.KeyEscape, func() { a.closeDocPreview() })
	ui.Shortcut(ui.Cmd, ui.KeyW, func() { a.closeDocPreview() })
	ui.Shortcut(ui.Cmd, ui.KeyEqual, func() { d.stepZoom(1); bump() })
	ui.Shortcut(ui.Cmd, ui.KeyMinus, func() { d.stepZoom(-1); bump() })
	ui.Shortcut(ui.Cmd, ui.Key0, func() { d.zoom = 100; bump() })

	ui.Effect(func() {
		_ = sig.docPreviewRev.Get()
		if d.toast != "" {
			c.Toast(d.toast)
			d.toast = ""
		}
		if !d.copiedUntil.IsZero() && c.Now().Before(d.copiedUntil) {
			cancel := c.After(d.copiedUntil.Sub(c.Now()), bump)
			ui.OnCleanup(cancel)
		}
	})

	rebuildHTML := func(pal *palette) {
		if d.raw != "" && !d.gone && !d.large && !d.binary {
			themeName := a.set.LightTheme
			if pal.dark {
				themeName = a.set.DarkTheme
			}
			htmlSig := fmt.Sprintf("%d|%t|%s|%s", d.loadGen, pal.dark, themeName, a.termFamily())
			if d.renderedSig != htmlSig {
				d.renderedHTML = renderDocHTML(docHTMLOptions{
					Title:      filepath.Base(d.path),
					Markdown:   d.raw,
					Palette:    pal,
					MonoFamily: a.termFamily(),
					Wide:       d.wide,
					Zoom:       d.zoom,
				})
				d.renderedSig = htmlSig
				d.webSig = ""
			}
		}
	}

	root := ui.Column().Key("doc-preview-root").Style(
		style.Width(style.Fill), style.Height(style.Fill),
		style.Background(func() style.Color {
			_ = sig.themeRev.Get()
			return paletteFor().card
		}),
	)
	root.Children(func() {
		a.docPreviewHeader(rebuildHTML)
		ui.Box().Style(style.AlignSelf(style.Stretch), style.Height(0.5), style.Background(func() style.Color {
			_ = sig.themeRev.Get()
			return paletteFor().divider
		}))
		a.docPreviewBody(rebuildHTML)
	})
}

func (a *App) docPreviewHeader(rebuildHTML func(*palette)) {
	c := ui.Current()
	sig := a.signals()
	d := &a.docPreview
	bump := func() { bumpSig(sig.docPreviewRev) }
	hdr := ui.Row().Key("doc-header").Style(
		style.Height(topBar), style.NoShrink(true), style.Align(style.Center),
		style.Dynamic(func() style.Attr {
			return style.Padding(0, 14, 0, lead(c.TitleBar().Get()))
		}),
		style.Gap(10),
		style.Background(func() style.Color {
			_ = sig.themeRev.Get()
			pal := paletteFor()
			return pal.card.Mix(pal.sidebar, 0.72)
		}),
	).DragWindow()
	hdr.Children(func() {
		// Left: Markdown icon + filename + relative path.
		ui.Row().Key("doc-id").Style(style.Grow(1), style.MinWidth(0), style.Gap(10), style.Align(style.Center)).Children(func() {
			ui.Box().Key("doc-icon-box").Style(
				style.Width(28), style.Height(28), style.Radius(radSM), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true),
				style.Background(func() style.Color {
					_ = sig.themeRev.Get()
					return paletteFor().accent.Alpha(0.12)
				}),
			).Children(func() {
				ui.Icon(markdownIcon).Style(style.Width(15), style.Height(15), style.TextColor(func() style.Color {
					_ = sig.themeRev.Get()
					return paletteFor().accent
				}))
			})
			ui.Dynamic(func() {
				_ = sig.docPreviewRev.Get()
				_ = sig.themeRev.Get()
				pal := paletteFor()
				ui.Column().Key("doc-titles").Style(style.Grow(1), style.MinWidth(0), style.Gap(1)).Children(func() {
					name := filepath.Base(d.path)
					if name == "" || name == "." {
						name = "Markdown"
					}
					ui.Text(name).Style(style.FontSize(13.5), style.FontWeight(600), style.TextColor(pal.text), style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0))
					if d.rel != "" {
						ui.Text(d.rel).Style(style.FontSize(11.5), style.TextColor(pal.textMuted), style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0)).Tooltip(d.path)
					}
				})
			})
		})

		// Right: segmented mode switch, width/zoom group, copy, local actions, window controls.
		ui.Row().Key("doc-tools").Style(style.Gap(8), style.Align(style.Center), style.NoShrink(true)).Children(func() {
			// Read / Source segmented capsule.
			ui.Row().Key("doc-mode-seg").Style(
				style.Height(28), style.Padding(2), style.Gap(2), style.Radius(10), style.Align(style.Center),
				style.Background(func() style.Color {
					_ = sig.themeRev.Get()
					return paletteFor().chip
				}),
				style.BorderWidth(0.5),
				style.BorderColor(func() style.Color {
					_ = sig.themeRev.Get()
					return paletteFor().divider
				}),
			).Children(func() {
				docSegmentButton("read", locales.DocPreviewRead(), func() bool {
					_ = sig.docPreviewRev.Get()
					return d.mode == docModeRead
				}, func() {
					d.mode = docModeRead
					bump()
				})
				docSegmentButton("source", locales.DocPreviewSource(), func() bool {
					_ = sig.docPreviewRev.Get()
					return d.mode == docModeSource
				}, func() {
					d.mode = docModeSource
					bump()
				})
			})

			// Full width + Zoom group.
			ui.Row().Key("doc-layout-seg").Style(
				style.Height(28), style.Padding(2, 4), style.Gap(2), style.Radius(10), style.Align(style.Center),
				style.Background(func() style.Color {
					_ = sig.themeRev.Get()
					return paletteFor().chip
				}),
				style.BorderWidth(0.5),
				style.BorderColor(func() style.Color {
					_ = sig.themeRev.Get()
					return paletteFor().divider
				}),
			).Children(func() {
				docSegmentButton("wide", locales.DocPreviewFillWidth(), func() bool {
					_ = sig.docPreviewRev.Get()
					return d.wide
				}, func() {
					d.wide = !d.wide
					bump()
				})
				ui.Box().Style(style.Width(1), style.Height(14), style.Margin(0, 3, 0, 3), style.Background(func() style.Color {
					_ = sig.themeRev.Get()
					return paletteFor().divider
				}))
				docZoomButton("zoom-out", func() string { return "A-" }, locales.DocPreviewZoomOut(), func() bool {
					_ = sig.docPreviewRev.Get()
					return d.zoom <= docZoomSteps[0]
				}, func() {
					d.stepZoom(-1)
					bump()
				})
				docZoomButton("zoom-reset", func() string {
					_ = sig.docPreviewRev.Get()
					return fmt.Sprintf("%d%%", d.zoom)
				}, locales.DocPreviewZoomReset(), func() bool { return false }, func() {
					d.zoom = 100
					bump()
				})
				docZoomButton("zoom-in", func() string { return "A+" }, locales.DocPreviewZoomIn(), func() bool {
					_ = sig.docPreviewRev.Get()
					return d.zoom >= docZoomSteps[len(docZoomSteps)-1]
				}, func() {
					d.stepZoom(1)
					bump()
				})
			})

			// Copy Markdown content.
			docActionButton("copy", copyIcon, locales.DocPreviewCopy(), func() bool {
				_ = sig.docPreviewRev.Get()
				return d.raw == ""
			}, func() bool {
				_ = sig.docPreviewRev.Get()
				return !d.copiedUntil.IsZero() && c.Now().Before(d.copiedUntil)
			}, func() {
				c.WriteClipboard(d.raw)
				d.copiedUntil = c.Now().Add(1500 * time.Millisecond)
				d.toast = locales.DocPreviewCopied()
				bump()
			})

			// Local-only Reveal in Finder & Open with Default App.
			ui.Show(func() bool {
				_ = sig.docPreviewRev.Get()
				return !d.remote && d.path != "" && !d.gone
			}, func() {
				full := d.path
				docActionButton("reveal", folderIcon, locales.FilesRevealIn(fileManager()), func() bool { return false }, func() bool { return false }, func() {
					revealPath(full)
				})
				docActionButton("open", openFileIcon, locales.FilesOpenDefault(), func() bool { return false }, func() bool { return false }, func() {
					openPath(full)
				})
			})

			windowControls(paletteFor(), d.win)
		})
	})
	_ = rebuildHTML
}

func docSegmentButton(key, label string, activeFn func() bool, fn func()) {
	b := ui.ButtonBase().Key("seg-"+key).Style(
		style.Height(24), style.Padding(0, 10), style.Radius(radSM), style.Align(style.Center),
		style.Background(func() style.Color {
			pal := paletteFor()
			if activeFn() {
				if pal.dark {
					return pal.rowSelected
				}
				return pal.control
			}
			return style.Transparent
		}),
		style.Dynamic(func() style.Attr {
			return style.Hover(style.Background((func() style.Color {
				pal := paletteFor()
				if activeFn() {
					if pal.dark {
						return pal.rowSelected
					}
					return pal.control
				}
				return pal.rowHover
			})()))
		}),
	).Label(label)
	b.Children(func() {
		ui.Text(label).Style(
			style.FontSize(12),
			style.TextColor(func() style.Color {
				pal := paletteFor()
				if activeFn() {
					return pal.text
				}
				return pal.textMuted
			}),
			style.FontWeight(func() style.Weight {
				if activeFn() {
					return 600
				}
				return 500
			}),
			style.SingleLine(true),
		)
	})
	b.OnClick(fn)
}

func docZoomButton(key string, labelFn func() string, tip string, disabledFn func() bool, fn func()) {
	b := ui.ButtonBase().Key(key).Style(
		style.Height(24), style.Padding(0, 7), style.Radius(radSM), style.Align(style.Center),
		style.Dynamic(func() style.Attr {
			return style.Hover(style.Background((func() style.Color {
				if disabledFn() {
					return style.Transparent
				}
				return paletteFor().rowHover
			})()))
		}),
	).Label(tip).Tooltip(tip).Disabled(disabledFn)
	b.Children(func() {
		ui.Text(labelFn).Style(
			style.FontSize(12), style.FontWeight(500),
			style.TextColor(func() style.Color {
				pal := paletteFor()
				if disabledFn() {
					return pal.textFaint
				}
				return pal.textMuted
			}),
			style.SingleLine(true),
		)
	})
	b.OnClick(func() {
		if !disabledFn() {
			fn()
		}
	})
}

func docActionButton(key string, svg *ui.SVG, label string, disabledFn, activeFn func() bool, fn func()) {
	fgFn := func() style.Color {
		pal := paletteFor()
		switch {
		case disabledFn():
			return pal.textFaint
		case activeFn():
			return pal.success
		default:
			return pal.textMuted
		}
	}
	b := ui.ButtonBase().Key("act-"+key).Style(
		style.Height(28), style.Padding(0, 10), style.Gap(6), style.Radius(7), style.Align(style.Center),
		style.Background(func() style.Color {
			pal := paletteFor()
			if !disabledFn() && activeFn() {
				return pal.success.Alpha(0.14)
			}
			return style.Transparent
		}),
		style.Dynamic(func() style.Attr {
			return style.Hover(style.Background((func() style.Color {
				pal := paletteFor()
				if disabledFn() {
					return style.Transparent
				}
				if activeFn() {
					return pal.success.Alpha(0.14)
				}
				return pal.rowHover
			})()))
		}),
		style.Dynamic(func() style.Attr {
			return style.Pressed(style.Background((func() style.Color {
				pal := paletteFor()
				if disabledFn() || activeFn() {
					return style.Transparent
				}
				return pal.rowHover.Alpha(0.12)
			})()))
		}),
	).Label(label).Tooltip(label).Disabled(disabledFn)
	b.Children(func() {
		ui.Icon(svg).Style(style.Width(13.5), style.Height(13.5), style.TextColor(fgFn), style.NoShrink(true))
		ui.Text(label).Style(style.FontSize(12), style.FontWeight(500), style.TextColor(fgFn), style.SingleLine(true))
	})
	b.OnClick(func() {
		if !disabledFn() {
			fn()
		}
	})
}

func (a *App) docPreviewBody(rebuildHTML func(*palette)) {
	sig := a.signals()
	d := &a.docPreview
	ui.Box().Key("doc-body").Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill)).Children(func() {
		ui.DynamicOn(func() string {
			_ = sig.docPreviewRev.Get()
			_ = sig.themeRev.Get()
			pal := paletteFor()
			rebuildHTML(pal)
			switch {
			case d.gone:
				return "gone:" + d.rel
			case d.large:
				return "large"
			case d.binary:
				return "binary"
			case d.err != "" && d.raw == "":
				return "err:" + d.err
			case d.busy && d.raw == "" || d.editor == nil:
				return "spin"
			case d.mode == docModeSource:
				return fmt.Sprintf("source:%d:%s", d.loadGen, d.path)
			default:
				if d.win != nil {
					a.ensureDocWebView(pal)
				}
				if d.web != nil && d.renderedHTML != "" {
					return fmt.Sprintf("web:%d:%s", d.loadGen, d.path)
				}
				return fmt.Sprintf("fallback:%d:%s:%s", d.loadGen, d.path, d.webErr)
			}
		}, func(mode string) {
			pal := paletteFor()
			switch {
			case strings.HasPrefix(mode, "gone:"):
				a.sideMessage(pal, locales.FilesGone(), d.rel)
			case mode == "large":
				a.sideMessage(pal, locales.ChangesTooLarge(), "")
			case mode == "binary":
				a.sideMessage(pal, locales.ChangesBinary(), "")
			case strings.HasPrefix(mode, "err:"):
				a.sideMessage(pal, locales.FilesCantReadFile(), d.err)
			case mode == "spin":
				ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Center), style.Justify(style.Center)).Children(func() { ui.Spinner() })
			case strings.HasPrefix(mode, "source:"):
				a.docPreviewSourceEditor()
			case strings.HasPrefix(mode, "web:"):
				ui.Effect(func() {
					_ = sig.docPreviewRev.Get()
					_ = sig.themeRev.Get()
					cp := paletteFor()
					rebuildHTML(cp)
					if d.web == nil || d.renderedHTML == "" {
						return
					}
					if d.webSig != d.renderedSig {
						d.webSig = d.renderedSig
						d.webLayoutSig = fmt.Sprintf("%t|%d", d.wide, d.zoom)
						d.webReady = false
						_ = d.web.SetBackgroundColor(cssHex(cp.card))
						d.web.Page().LoadHTML(d.renderedHTML, "about:blank")
					} else {
						a.applyDocWebLayout()
					}
				})
				ui.WebView(d.web).Key("doc-web").Style(style.Width(style.Fill), style.Height(style.Fill))
			default:
				ui.Column().Key("doc-read-fallback").Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
					if d.webErr != "" {
						ui.Row().Key("fallback-note").Style(style.Padding(6, 14), style.Background(func() style.Color {
							_ = sig.themeRev.Get()
							return paletteFor().attnSoft
						})).Children(func() {
							ui.Text(locales.DocPreviewFallbackNote()).Style(style.FontSize(12), style.TextColor(func() style.Color {
								_ = sig.themeRev.Get()
								return paletteFor().attention
							}), style.SingleLine(true))
						})
						ui.Box().Style(style.AlignSelf(style.Stretch), style.Height(0.5), style.Background(func() style.Color {
							_ = sig.themeRev.Get()
							return paletteFor().divider
						}))
					}
					a.docPreviewSourceEditor()
				})
			}
		})
	})
}

func (a *App) docPreviewSourceEditor() {
	d := &a.docPreview
	if d.editor == nil {
		return
	}
	sig := a.signals()
	ui.Effect(func() {
		_ = sig.docPreviewRev.Get()
		_ = sig.themeRev.Get()
		_ = sig.settingsRev.Get()
		if d.editor == nil {
			return
		}
		pal := paletteFor()
		baseSize := max(a.set.FontSize-1, 10)
		scaled := max(baseSize*float32(d.zoom)/100, 9)
		d.editor.Font = editor.Font{Family: a.termFamily(), Size: scaled}
		d.editor.Theme = a.codeTheme(pal)
		d.editor.SoftWrap = true
		d.editor.ReadOnly = true
		d.editor.NoScrollPastEnd = true
		d.editor.Refresh()
	})
	editor.View(d.editor).Key("doc-src-"+d.path).Style(style.Width(style.Fill), style.Height(style.Fill))
}
