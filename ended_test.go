package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"kero/internal/proto"
	"kero/locales"
)

// A host whose conversations call failed keeps the list it had, and is
// asked again: only an older kerod, which knows of none, is left alone.
func TestConversationsAskedAgain(t *testing.T) {
	a := testApp(t)
	h := a.local()
	h.convs = []proto.Conversation{{Agent: "claude", ID: "c1"}}
	h.convGen = 3
	// A link that broke: the list stays as it was.
	a.conversationsAnswered(h, nil, 3, h.gen, errors.New("kerod went away"))
	if len(h.convs) != 1 || h.convKnown {
		t.Fatalf("the list %+v, known %v", h.convs, h.convKnown)
	}
	// An older kerod knows of none: ask it no more.
	a.conversationsAnswered(h, nil, 3, h.gen, errors.New(`unknown method "conversations"`))
	if !h.convKnown {
		t.Fatal("asked an older kerod again")
	}
	// A list that came is the host's.
	h.convKnown = false
	list := []proto.Conversation{{Agent: "claude", ID: "c2"}}
	a.conversationsAnswered(h, list, 3, h.gen, nil)
	if len(h.convs) != 1 || h.convs[0].ID != "c2" || !h.convKnown {
		t.Fatalf("the list %+v, known %v", h.convs, h.convKnown)
	}
	// And one that came as the host's changed is asked for again.
	a.conversationsAnswered(h, list, 2, h.gen, nil)
	if h.convKnown {
		t.Fatal("the list of a host that changed was taken for its own")
	}
}

func TestEndedGroups(t *testing.T) {
	a := testApp(t)
	local := a.local()
	remote := withHost(t, a, "build")
	a.st.Projects[0].Name = "Renamed project"
	list := []hostEnded{
		{local, proto.Conversation{ID: "latest", Project: "p1", Dir: "/tmp/subdir"}},
		{remote, proto.Conversation{ID: "remote", Project: "rp-build"}},
		{local, proto.Conversation{ID: "older", Project: "p1", Dir: "/tmp/another"}},
		{local, proto.Conversation{ID: "deleted", Project: "gone", Dir: "/work/demo"}},
		{local, proto.Conversation{ID: "legacy", Dir: "/work/demo"}},
		{remote, proto.Conversation{ID: "remote-dir", Dir: "/work/demo"}},
		{local, proto.Conversation{ID: "same-name", Dir: "/other/demo"}},
		{local, proto.Conversation{ID: "empty"}},
	}
	groups := a.endedGroups(list)
	if len(groups) != 6 {
		t.Fatalf("groups: %+v", groups)
	}
	for i, want := range []string{"Renamed project", "api", "demo", "demo", "demo", locales.EndedUngrouped()} {
		if groups[i].name != want {
			t.Errorf("group %d name = %q, want %q", i, groups[i].name, want)
		}
	}
	if groups[0].list[0].c.ID != "latest" || groups[0].list[1].c.ID != "older" || len(groups[2].list) != 2 {
		t.Fatal("grouping changed order or failed to combine directory fallback")
	}
	if groups[2].key == groups[3].key || groups[2].key == groups[4].key {
		t.Fatal("different hosts or same-named directories shared a group")
	}
	if len(a.endedGroups(nil)) != 0 {
		t.Fatal("empty history has groups")
	}
}

func TestEndedGroupedSections(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, width := range []int{200, 300} {
			t.Run(fmt.Sprintf("dark=%t/width=%d", dark, width), func(t *testing.T) {
				a := testApp(t)
				h := a.local()
				a.st.Projects = append(a.st.Projects, proto.Project{ID: "p2", Name: "A second project with a long name", Dir: "/work/second"})
				a.prefs.EndedOpen, a.prefs.ArchivedOpen = true, true
				for i := 0; i < 6; i++ {
					project := "p1"
					if i%2 == 1 {
						project = "p2"
					}
					h.convs = append(h.convs, proto.Conversation{Agent: "codex", ID: fmt.Sprint(i), Project: project, Title: fmt.Sprintf("Task %d", i), Updated: int64(6 - i)})
				}
				h.convs = append(h.convs, proto.Conversation{Agent: "claude", ID: "archive", Project: "p1", Title: "Archived task", Archived: true})
				tt := ui.NewTester(func() {
					ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() { a.endedSections(paletteFor()) })
				}, float32(width), 650)
				tt.SetDark(dark)
				tt.Frame()
				tt.Frame()
				if tt.HasText("Task 0") || tt.HasText("Task 1") || !tt.HasText("Archived task") || !tt.HasText("demo") {
					t.Fatalf("initial groups: %v", tt.Texts())
				}
				shot(t, tt, fmt.Sprintf("ended-groups-%t-%d", dark, width))
				if err := tt.Click("demo"); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
				tt.Frame()
				if !tt.HasText("Task 0") || !tt.HasText("Task 4") || tt.HasText("Task 1") || !tt.HasText("Archived task") {
					t.Fatal("group expansion affected the other group or section")
				}
				groupKey := "ended-group-" + a.endedGroups([]hostEnded{{h, h.convs[0]}})[0].key
				if collapsed, saved := a.prefs.Collapsed[groupKey]; !saved || collapsed {
					t.Fatal("expanded state was not saved")
				}
				if err := tt.Click("demo"); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
				if err := tt.Click("A second project with a long name"); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
				tt.Frame()
				if tt.HasText("Task 0") || !tt.HasText("Task 5") || tt.HasText(locales.EndedShowAll(6)) {
					t.Fatal("groups were limited by conversations or failed to collapse")
				}
			})
		}
	}
}

func TestEndedSixGroups(t *testing.T) {
	for _, count := range []int{0, 6, 7} {
		t.Run(fmt.Sprint(count), func(t *testing.T) {
			a := testApp(t)
			a.prefs.EndedOpen = true
			h := a.local()
			for i := 0; i < count; i++ {
				for j := 0; j < 2; j++ {
					h.convs = append(h.convs, proto.Conversation{
						Agent: "codex", ID: fmt.Sprintf("%d-%d", i, j),
						Dir: fmt.Sprintf("/work/group-%d", i), Title: fmt.Sprintf("Task %d-%d", i, j),
						Updated: int64(100 - i*2 - j),
					})
				}
			}
			tt := ui.NewTester(func() {
				ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() { a.endedSections(paletteFor()) })
			}, 300, 800)
			tt.Frame()
			for i := 0; i < count; i++ {
				if tt.HasText(fmt.Sprintf("group-%d", i)) != (i < 6) || tt.HasText(fmt.Sprintf("Task %d-0", i)) {
					t.Fatalf("default groups: %v", tt.Texts())
				}
			}
			if tt.HasText(locales.EndedShowAll(count)) != (count > 6) {
				t.Fatal("show all must appear only above six groups")
			}
			if count == 0 {
				return
			}
			if err := tt.Click("group-0"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if !tt.HasText("Task 0-0") || !tt.HasText("Task 0-1") {
				t.Fatal("expansion must show every conversation in the group")
			}
			if count > 6 {
				if err := tt.Click(locales.EndedShowAll(count)); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
				if !tt.HasText("group-6") || tt.HasText("Task 6-0") || !tt.HasText("Task 0-0") {
					t.Fatal("show all lost the expansion state or expanded a new group")
				}
			}
		})
	}
}

func TestEndedGroupsWorkspace(t *testing.T) {
	for _, width := range []int{640, 900, 1280} {
		for _, dark := range []bool{false, true} {
			t.Run(fmt.Sprintf("%d/%t", width, dark), func(t *testing.T) {
				a := testApp(t)
				a.set.SessionHistory = true
				a.prefs.EndedOpen = true
				a.local().conn = connReady
				a.local().convs = []proto.Conversation{
					{Agent: "codex", ID: "one", Project: "p1", Title: "Review changes", Updated: time.Now().UnixMilli()},
					{Agent: "claude", ID: "two", Dir: "/work/tools", Title: "Fix startup"},
				}
				tt := ui.NewTester(a.view, float32(width), 900)
				tt.SetDark(dark)
				tt.Frame()
				tt.Frame()
				tt.Advance(time.Second)
				if tt.HasText("Review changes") || tt.HasText("Fix startup") || !tt.HasText("tools") {
					t.Fatalf("workspace groups: %v", tt.Texts())
				}
				shot(t, tt, fmt.Sprintf("ended-workspace-%d-%t", width, dark))
			})
		}
	}

}

func TestEndedGroupsAcrossHosts(t *testing.T) {
	a := testApp(t)
	h := withHost(t, a, "build")
	a.prefs.EndedOpen = true
	a.st.Sessions[0].Panes[0].AgentSession = &proto.AgentSession{Agent: "codex", ID: "same-id"}
	a.local().convs = []proto.Conversation{{Agent: "codex", ID: "same-id", Title: "Running local"}}
	h.convs = []proto.Conversation{{Agent: "codex", ID: "same-id", Project: "rp-build", Title: "Remote history", Updated: time.Now().UnixMilli()}}
	tt := ui.NewTester(func() {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() { a.endedSections(paletteFor()) })
	}, 300, 400)
	tt.Frame()
	if err := tt.Click("api"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tt.HasText("Running local") || !tt.HasText("Remote history") || !slices.Contains(tt.Texts(), "api") {
		t.Fatalf("host isolation: %v", tt.Texts())
	}
}

func TestEndedGroupResume(t *testing.T) {
	a := testApp(t)
	h := withHost(t, a, "build")
	a.prefs.EndedOpen = true
	h.convKnown = true
	h.convs = []proto.Conversation{{Agent: "codex", ID: "remote-history", Project: "rp-build", Title: "Resume remote"}}
	called := make(chan proto.ConversationParams, 1)
	cl, stop := projectClient(t, func(method string, raw json.RawMessage) (any, error) {
		if method != "conversation.resume" {
			return nil, fmt.Errorf("unexpected method %s", method)
		}
		var p proto.ConversationParams
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, err
		}
		called <- p
		return nil, errors.New("test resume response")
	})
	h.cl = cl
	defer stop()
	tt := ui.NewTester(func() {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() { a.endedSections(paletteFor()) })
	}, 300, 400)
	tt.Frame()
	if err := tt.Click("api"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Resume remote"); err != nil {
		t.Fatal(err)
	}
	select {
	case p := <-called:
		if p.Agent != "codex" || p.ID != "remote-history" {
			t.Fatalf("wrong conversation: %+v", p)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("grouped conversation click did not reach its host")
	}
}

// A host that connected again is asked for its conversations: the call
// that was under way belongs to the connection before.
func TestReconnectedHostIsAskedAgain(t *testing.T) {
	a := testApp(t)
	h := a.local()
	h.convAsked = true // a call is under way
	h.newConnection()  // the host connected again
	if h.convAsked {
		t.Fatal("the host is not asked for its conversations again")
	}
}

// The answer of a connection that is gone is not the host's.
func TestOldConnectionConversationReplyIsIgnored(t *testing.T) {
	a := testApp(t)
	h := a.local()
	h.convs = []proto.Conversation{{Agent: "claude", ID: "new"}}
	old := h.gen
	h.gen++ // connectHost starts a new connection
	h.newConnection()
	a.conversationsAnswered(h, []proto.Conversation{{Agent: "claude", ID: "old"}}, 0, old, nil)
	if len(h.convs) != 1 || h.convs[0].ID != "new" || h.convKnown {
		t.Fatalf("the answer of the connection before was taken for the host's: %+v, known %v", h.convs, h.convKnown)
	}
}
