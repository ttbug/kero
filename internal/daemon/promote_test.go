package daemon

import (
	"encoding/json"
	"io"
	"log"
	"net"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	keroclient "kero/internal/client"
	"kero/internal/proto"
)

func projectNames(st proto.State) []string {
	out := make([]string, len(st.Projects))
	for i, p := range st.Projects {
		out[i] = p.Name
	}
	return out
}

func TestIsUserActionInput(t *testing.T) {
	for _, tc := range []struct {
		name string
		in   []byte
		want bool
	}{
		{"empty", nil, false},
		{"ascii", []byte("a"), true},
		{"enter", []byte("\r"), true},
		{"ctrl-c", []byte{0x03}, true},
		{"utf8", []byte("中文"), true},
		{"bare-esc", []byte{0x1b}, true},
		{"arrow-up", []byte("\x1b[A"), true},
		{"page-up", []byte("\x1b[5~"), true},
		{"bracketed-paste", []byte("\x1b[200~paste\x1b[201~"), true},
		{"kitty-key-enter", []byte("\x1b[13;2u"), true},
		{"ss3-arrow", []byte("\x1bOA"), true},
		{"alt-key", []byte("\x1bb"), true},
		{"focus-plus-typing", []byte("\x1b[Ihello"), true},
		{"focus-in", []byte("\x1b[I"), false},
		{"focus-out", []byte("\x1b[O"), false},
		{"sgr-wheel", []byte("\x1b[<64;10;5M"), false},
		{"sgr-release", []byte("\x1b[<0;10;5m"), false},
		{"x10-mouse", []byte("\x1b[M !!"), false},
		{"urxvt-mouse", []byte("\x1b[32;10;5M"), false},
		{"da1-reply", []byte("\x1b[?62;22c"), false},
		{"da2-reply", []byte("\x1b[>1;10;0c"), false},
		{"cpr-reply", []byte("\x1b[12;34R"), false},
		{"dsr-color-scheme", []byte("\x1b[?997;1n"), false},
		{"decrpm-reply", []byte("\x1b[?2004;2$y"), false},
		{"kitty-query-reply", []byte("\x1b[?0u"), false},
		{"inband-resize", []byte("\x1b[48;24;80;0;0t"), false},
		{"osc-st-reply", []byte("\x1b]11;rgb:ffff/ffff/ffff\x1b\\"), false},
		{"osc-bel-reply", []byte("\x1b]10;rgb:0000/0000/0000\x07"), false},
		{"dcs-reply", []byte("\x1bP>|kero\x1b\\"), false},
		{"apc-reply", []byte("\x1b_Gi=1;OK\x1b\\"), false},
		{"combined-noise", []byte("\x1b[I\x1b[?997;1n"), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := isUserActionInput(tc.in); got != tc.want {
				t.Errorf("isUserActionInput(%q) = %v, want %v", tc.in, got, tc.want)
			}
		})
	}
}

func writeConfigFile(t *testing.T, path, content string, mtime time.Time) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, mtime, mtime); err != nil {
		t.Fatal(err)
	}
}

func TestPromoteActiveProjectOnCreateAndSplit(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), "config")
	writeConfigFile(t, cfg, "promote-active-project = true\n", time.Now())
	t.Setenv("KERO_CONFIG", cfg)

	d := &Daemon{
		dir:      t.TempDir(),
		log:      log.New(io.Discard, "", 0),
		panes:    map[string]*pane{},
		subs:     map[*controlConn]struct{}{},
		watchers: map[*controlConn]struct{}{},
		changeCh: make(chan struct{}, 1),
		saveCh:   make(chan struct{}, 1),
	}
	d.viewed.Store(new(string))

	alpha, err := createProject(t, d, proto.ProjectParams{Name: "alpha", Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	beta, err := createProject(t, d, proto.ProjectParams{Name: "beta", Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	gamma, err := createProject(t, d, proto.ProjectParams{Name: "gamma", Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if got := projectNames(d.state()); !slices.Equal(got, []string{"alpha", "beta", "gamma"}) {
		t.Fatalf("initial projects = %v", got)
	}

	sGamma, err := d.create(proto.CreateParams{Project: gamma.ID, URL: "localhost:3000"})
	if err != nil {
		t.Fatal(err)
	}
	if got := projectNames(d.state()); !slices.Equal(got, []string{"gamma", "alpha", "beta"}) {
		t.Fatalf("after create in gamma = %v, want [gamma alpha beta]", got)
	}

	if _, err := d.create(proto.CreateParams{Project: alpha.ID, URL: "localhost:3001"}); err != nil {
		t.Fatal(err)
	}
	if got := projectNames(d.state()); !slices.Equal(got, []string{"alpha", "gamma", "beta"}) {
		t.Fatalf("after create in alpha = %v, want [alpha gamma beta]", got)
	}

	if _, err := d.create(proto.CreateParams{Split: sGamma.Panes[0].ID, URL: "localhost:3002"}); err != nil {
		t.Fatal(err)
	}
	if got := projectNames(d.state()); !slices.Equal(got, []string{"gamma", "alpha", "beta"}) {
		t.Fatalf("after split in gamma = %v, want [gamma alpha beta]", got)
	}

	d.saveState()
	restored := &Daemon{
		dir:      d.dir,
		log:      log.New(io.Discard, "", 0),
		panes:    map[string]*pane{},
		changeCh: make(chan struct{}, 1),
		saveCh:   make(chan struct{}, 1),
	}
	restored.viewed.Store(new(string))
	restored.restore()
	if got := projectNames(restored.state()); !slices.Equal(got, []string{"gamma", "alpha", "beta"}) {
		t.Fatalf("after restore = %v, want [gamma alpha beta]", got)
	}

	writeConfigFile(t, cfg, "promote-active-project = false\n", time.Now().Add(2*time.Second))
	if _, err := d.create(proto.CreateParams{Project: beta.ID, URL: "localhost:3003"}); err != nil {
		t.Fatal(err)
	}
	if got := projectNames(d.state()); !slices.Equal(got, []string{"gamma", "alpha", "beta"}) {
		t.Fatalf("with promote-active-project=false, create in beta = %v, want [gamma alpha beta]", got)
	}

	raw, _ := json.Marshal(proto.MoveProjectParams{ID: beta.ID, Index: 1})
	if _, err := d.call(nil, "project.move", raw); err != nil {
		t.Fatal(err)
	}
	if got := projectNames(d.state()); !slices.Equal(got, []string{"gamma", "beta", "alpha"}) {
		t.Fatalf("after manual project.move = %v, want [gamma beta alpha]", got)
	}
}

func TestPromoteActiveProjectOnStreamInput(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), "config")
	writeConfigFile(t, cfg, "promote-active-project = true\n", time.Now())

	d := testDaemon(t)
	t.Setenv("KERO_CONFIG", cfg)
	d.clients = map[*proto.ClientInfo]struct{}{}
	p1 := proto.Project{ID: "p1", Name: "first", Dir: t.TempDir()}
	p2 := proto.Project{ID: "p2", Name: "second", Dir: t.TempDir()}
	d.projects = []proto.Project{p1, p2}

	s1, err := d.create(proto.CreateParams{Project: p1.ID, Command: []string{"cat"}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.removeSession(s1.ID) })
	s2, err := d.create(proto.CreateParams{Project: p2.ID, Command: []string{"cat"}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.removeSession(s2.ID) })
	// Creating s2 promoted p2; move p1 back to index 0 so we test input on s2.
	rawMove, _ := json.Marshal(proto.MoveProjectParams{ID: p1.ID, Index: 0})
	if _, err := d.call(nil, "project.move", rawMove); err != nil {
		t.Fatal(err)
	}

	st, err := keroclient.AttachVia(serveDialer{d}, s2.Panes[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	go io.Copy(io.Discard, st)

	waitOrder := func(want []string) {
		t.Helper()
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			if got := projectNames(d.state()); slices.Equal(got, want) {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("projects = %v, want %v", projectNames(d.state()), want)
	}

	// view RPC and protocol/mouse noise must not promote p2.
	rawView, _ := json.Marshal(proto.ViewParams{ID: s2.ID})
	if _, err := d.call(nil, "view", rawView); err != nil {
		t.Fatal(err)
	}
	for _, noise := range [][]byte{
		[]byte("\x1b[I"),
		[]byte("\x1b[<64;10;5M"),
		[]byte("\x1b[?62;22c"),
		[]byte("\x1b]11;rgb:0000/0000/0000\x1b\\"),
	} {
		if _, err := st.Write(noise); err != nil {
			t.Fatal(err)
		}
	}
	pn2 := d.findPane(s2.Panes[0].ID)
	if err := pn2.writeRaw([]byte("internal")); err != nil {
		t.Fatal(err)
	}
	time.Sleep(80 * time.Millisecond)
	if got := projectNames(d.state()); !slices.Equal(got, []string{"first", "second"}) {
		t.Fatalf("noise or writeRaw promoted project: %v", got)
	}

	// Real user typing promotes second to top.
	if _, err := st.Write([]byte("echo hi\r")); err != nil {
		t.Fatal(err)
	}
	waitOrder([]string{"second", "first"})

	// When disabled, real typing on first does not promote first.
	writeConfigFile(t, cfg, "promote-active-project = false\n", time.Now().Add(2*time.Second))
	st1, err := keroclient.AttachVia(serveDialer{d}, s1.Panes[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	defer st1.Close()
	go io.Copy(io.Discard, st1)
	if _, err := st1.Write([]byte("echo nope\r")); err != nil {
		t.Fatal(err)
	}
	time.Sleep(80 * time.Millisecond)
	if got := projectNames(d.state()); !slices.Equal(got, []string{"second", "first"}) {
		t.Fatalf("typing with promote-active-project=false promoted project: %v", got)
	}

	// Exited pane receiving FrameInput must not promote even when enabled.
	writeConfigFile(t, cfg, "promote-active-project = true\n", time.Now().Add(4*time.Second))
	pn1 := d.findPane(s1.Panes[0].ID)
	pn1.mu.Lock()
	pn1.proc = nil
	pn1.mu.Unlock()
	here, there := net.Pipe()
	done := make(chan struct{})
	go func() {
		defer close(done)
		d.serveFrames(pn1, newAttachment(nil), proto.NewFrameReader(there))
	}()
	if err := proto.WriteFrame(here, proto.FrameInput, []byte("x")); err != nil {
		t.Fatal(err)
	}
	here.Close()
	<-done
	if got := projectNames(d.state()); !slices.Equal(got, []string{"second", "first"}) {
		t.Fatalf("exited pane input promoted project: %v", got)
	}
}
