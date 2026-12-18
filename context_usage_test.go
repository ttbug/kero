package main

import (
	"encoding/json"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"
	"kero/internal/proto"
	"kero/locales"
)

func TestContextBanner(t *testing.T) {
	for _, dark := range []bool{true, false} {
		for _, width := range []float32{640, 900, 1280} {
			t.Run(fmt.Sprintf("dark=%t/width=%.0f", dark, width), func(t *testing.T) {
				a := testApp(t)
				p := &a.st.Sessions[0].Panes[0]
				p.Agent = "codex"
				p.AgentSession = &proto.AgentSession{Agent: "codex", ID: "abc"}
				p.ContextUsage = &proto.ContextUsage{Agent: "codex", Session: "abc", Used: 397000, Limit: 475000}
				tt := ui.NewTester(func() { a.paneContextBanner(paletteFor(), &a.st.Sessions[0], p) }, float32(width), 100)
				tt.SetDark(dark)
				tt.Frame()
				if !slices.Contains(tt.Texts(), locales.ContextWarningBadge()) {
					t.Fatalf("no warning: %v", tt.Texts())
				}
				shot(t, tt, fmt.Sprintf("context-warning-%t-%.0f", dark, width))
				if err := tt.Click(locales.ContextWarningDismiss()); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
				tt.Frame()
				if slices.Contains(tt.Texts(), locales.ContextWarningBadge()) {
					t.Fatal("dismissed banner returned")
				}
				p.ContextUsage.Used = 450000
				a.syncPaneMeta()
				tt.Frame()
				if slices.Contains(tt.Texts(), locales.ContextWarningBadge()) {
					t.Fatal("usage change reset dismissal")
				}
				p.ContextUsage.Episode++
				a.syncPaneMeta()
				tt.Frame()
				if !slices.Contains(tt.Texts(), locales.ContextWarningBadge()) {
					t.Fatal("new high-water episode hidden")
				}
				p.ContextUsage.Used = 100
				a.syncPaneMeta()
				tt.Frame()
				tt.Frame()
				if slices.Contains(tt.Texts(), locales.ContextWarningBadge()) {
					t.Fatal("low usage still shown")
				}
				p.ContextUsage.Used = 450000
				a.syncPaneMeta()
				tt.Frame()
				if !slices.Contains(tt.Texts(), locales.ContextWarningBadge()) {
					t.Fatal("low usage did not reset dismissal")
				}
				p.AgentSession.ID = "different"
				a.syncPaneMeta()
				tt.Frame()
				if slices.Contains(tt.Texts(), locales.ContextWarningBadge()) {
					t.Fatal("old session usage shown")
				}
			})
		}
	}
}

func TestContextBannerWorkspace(t *testing.T) {
	i18n.SetLocaleFunc(func() string { return "zh-Hans" })
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	for _, width := range []int{640, 900, 1280} {
		for _, dark := range []bool{true, false} {
			t.Run(fmt.Sprintf("%d/%t", width, dark), func(t *testing.T) {
				a := testApp(t)
				a.set.DimUnfocused = false
				cl, stop := projectClient(t, func(string, json.RawMessage) (any, error) { return true, nil })
				a.local().cl = cl
				a.local().conn = connReady
				defer stop()
				s := &a.st.Sessions[0]
				p := &s.Panes[1]
				p.Agent = "claude"
				p.AgentSession = &proto.AgentSession{Agent: "claude", ID: "conv-1"}
				p.ContextUsage = &proto.ContextUsage{Agent: "claude", Session: "conv-1", Used: 840000, Limit: 1000000}
				tt := ui.NewTester(a.view, float32(width), 640)
				tt.SetDark(dark)
				tt.Frame()
				tt.Frame()
				tt.Advance(time.Second)
				shot(t, tt, fmt.Sprintf("context-workspace-%d-%t", width, dark))
				if err := tt.Click(locales.ContextWarningDismiss()); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
				tt.Frame()
				if slices.Contains(tt.Texts(), locales.ContextWarningHandoff()) {
					t.Fatal("dismiss did not hide pane banner")
				}
				p.ContextUsage.Episode++
				a.syncPaneMeta()
				tt.Frame()
				tt.Frame()
				if err := tt.Click(locales.ContextWarningHandoff()); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
				tt.Frame()
				if a.handoffAsk == nil || a.handoffAsk.sourceAgent != "claude" || a.focusOf(s) != p.ID {
					t.Fatal("handoff did not select warning's pane")
				}
			})
		}
	}
}
