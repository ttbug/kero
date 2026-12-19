package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"rsc.io/qr"

	"kero/internal/proto"
	"kero/internal/qqbot"
	"kero/locales"
)

type fakeQQSecrets struct {
	mu     sync.Mutex
	values map[string][]byte
	fail   bool
}

func (s *fakeQQSecrets) Set(k string, b []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fail {
		return errors.New("keychain unavailable")
	}
	s.values[k] = append([]byte(nil), b...)
	return nil
}
func (s *fakeQQSecrets) Get(k string) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	b, ok := s.values[k]
	if !ok {
		return nil, errors.New("missing secret")
	}
	return append([]byte(nil), b...), nil
}
func (s *fakeQQSecrets) Delete(k string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.values, k)
	return nil
}

func waitQQView(t *testing.T, tt *ui.Tester, want func() bool) {
	t.Helper()
	until := time.Now().Add(3 * time.Second)
	for time.Now().Before(until) {
		tt.Frame()
		if want() {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("QQ view did not settle: %q", tt.Texts())
}

func TestQQSettingsManualSaveKeepsInputsAndSecretsOutOfMetadata(t *testing.T) {
	a := testApp(t)
	store := &fakeQQSecrets{values: map[string][]byte{}}
	a.qq.store = store
	validated := make(chan qqbot.Credentials, 1)
	a.qq.test = func(_ context.Context, c qqbot.Credentials) error { validated <- c; return nil }
	a.ss.page = "channels"
	tt := ui.NewTester(a.settingsView, 820, 1100)
	defer tt.Close()
	tt.Frame()
	if err := tt.Click(locales.QqManual()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click(locales.QqAppID()); err != nil {
		t.Fatal(err)
	}
	tt.Type("app-")
	a.qq.channel.Fail("fixture connection error")
	for range 3 {
		tt.Frame()
	}
	tt.Type("123") // A channel snapshot must not replace or unfocus the input.
	if err := tt.Click(locales.QqAppSecret()); err != nil {
		t.Fatal(err)
	}
	tt.Type("fixture-private-secret")
	if strings.Contains(strings.Join(tt.Texts(), "\n"), "fixture-private-secret") {
		t.Fatal("password exposed in rendered/accessibility text")
	}
	if err := tt.Click(locales.QqSave()); err != nil {
		t.Fatal(err)
	}
	waitQQView(t, tt, func() bool { return tt.HasText(locales.QqSaved()) })
	c := <-validated
	if c.AppID != "app-123" || c.Secret != "fixture-private-secret" {
		t.Fatalf("input lost: %+v", c)
	}
	meta, err := qqbot.LoadChannel(qqChannelPath())
	if err != nil || meta.AppID != "app-123" || meta.Enabled || meta.CredentialRef == "" {
		t.Fatalf("invalid persisted metadata: %+v %v", meta, err)
	}
	b, _ := os.ReadFile(qqChannelPath())
	if strings.Contains(string(b), "fixture-private-secret") {
		t.Fatal("plaintext secret persisted")
	}
	got, err := a.qq.credentials(meta)
	if err != nil || got.Secret != "fixture-private-secret" {
		t.Fatal("secret not stored in credential store")
	}
	shot(t, tt, "settings-qq-manual")
}

func TestQQSettingsScanCancellationAndAuthorizationScope(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(fmt.Sprint(dark), func(t *testing.T) {
			a := testApp(t)
			a.ss.page = "channels"
			a.qq.store = &fakeQQSecrets{values: map[string][]byte{}}
			cancelled := make(chan struct{})
			a.qq.scan = func(ctx context.Context, display func([]byte)) (qqbot.Credentials, error) {
				code, _ := qr.Encode("https://q.qq.com/qqbot/openclaw/connect.html?task_id=fixture", qr.M)
				display(code.PNG())
				<-ctx.Done()
				close(cancelled)
				return qqbot.Credentials{}, ctx.Err()
			}
			tt := ui.NewTesterWith(a.settingsView, 820, 900, ui.TesterOptions{Dark: dark})
			defer tt.Close()
			tt.Frame()
			if err := tt.Click(locales.QqStartScan()); err != nil {
				t.Fatal(err)
			}
			waitQQView(t, tt, func() bool { _, ok := tt.Find(locales.QqQRCode()); return ok })
			shot(t, tt, fmt.Sprintf("settings-qq-scan-%t", dark))
			if err := tt.Click(locales.QqManual()); err != nil {
				t.Fatal(err)
			}
			waitQQView(t, tt, func() bool {
				select {
				case <-cancelled:
					return true
				default:
					return false
				}
			})
			if _, err := os.Stat(qqChannelPath()); !os.IsNotExist(err) {
				t.Fatal("cancelled QR wrote configuration")
			}
			if a.qq.channel.Snapshot().Connection != "stopped" {
				t.Fatal("QR scan enabled project access")
			}
			for range 3 {
				tt.Frame()
			}
			if _, ok := tt.Find(locales.QqQRCode()); ok {
				t.Fatal("cancelled QR remained mounted")
			}
		})
	}
}

func TestQQSettingsScanSuccessSavesWithoutEnabling(t *testing.T) {
	a := testApp(t)
	a.ss.page = "channels"
	a.qq.store = &fakeQQSecrets{values: map[string][]byte{}}
	a.qq.test = func(context.Context, qqbot.Credentials) error { return nil }
	a.qq.scan = func(context.Context, func([]byte)) (qqbot.Credentials, error) {
		return qqbot.Credentials{AppID: "scanned-app", Secret: "fixture-secret", Owner: "scanned-owner"}, nil
	}
	tt := ui.NewTester(a.settingsView, 820, 1100)
	defer tt.Close()
	tt.Frame()
	if err := tt.Click(locales.QqStartScan()); err != nil {
		t.Fatal(err)
	}
	waitQQView(t, tt, func() bool { return tt.HasText(locales.QqSaved()) })
	if a.qq.meta.Owner != "scanned-owner" || a.qq.meta.Enabled || a.qq.channel.Snapshot().Connection != "stopped" {
		t.Fatal("scanning implicitly enabled access")
	}
	if err := tt.Click(locales.QqEnable()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText(locales.QqSelectProjectFirst()) {
		t.Fatal("channel enabled without project selection")
	}
}

func TestQQCredentialSaveRollbackAndUnavailableStore(t *testing.T) {
	a := testApp(t)
	store := &fakeQQSecrets{values: map[string][]byte{}}
	a.qq.store = store
	a.qq.test = func(context.Context, qqbot.Credentials) error { return nil }
	old := qqbot.ChannelConfig{AppID: "old", CredentialRef: "old-ref"}
	store.values["old-ref"] = []byte("previous")
	path := filepath.Join(t.TempDir(), "directory")
	os.Mkdir(path, 0700) // Renaming a metadata file onto a directory fails.
	if _, err := a.qq.saveCredentials(context.Background(), path, old, qqbot.Credentials{AppID: "new", Secret: "fixture-secret"}, []string{"repo"}, ""); err == nil {
		t.Fatal("metadata failure accepted")
	}
	if len(store.values) != 1 || string(store.values["old-ref"]) != "previous" {
		t.Fatal("failed save replaced old credentials")
	}
	store.fail = true
	if _, err := a.qq.saveCredentials(context.Background(), qqChannelPath(), old, qqbot.Credentials{AppID: "new", Secret: "fixture-secret"}, []string{"repo"}, ""); err == nil {
		t.Fatal("unavailable store accepted")
	}
	if _, err := os.Stat(qqChannelPath()); !os.IsNotExist(err) {
		t.Fatal("unavailable store fell back to plaintext")
	}
}

func TestQQSettingsMultipleProjectsPersistAndKeepSelection(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(fmt.Sprint(dark), func(t *testing.T) {
			a := testApp(t)
			a.st.Projects = append(a.st.Projects, proto.Project{ID: "p2", Name: "Second", Dir: "/tmp/second"})
			a.qq.meta = qqbot.ChannelConfig{AppID: "app", Project: "p1", Projects: []string{"p1", "removed-project"}}
			a.qq.store = &fakeQQSecrets{values: map[string][]byte{}}
			a.qq.test = func(context.Context, qqbot.Credentials) error { return nil }
			a.ss.page = "channels"
			tt := ui.NewTesterWith(a.settingsView, 820, 1280, ui.TesterOptions{Dark: dark})
			defer tt.Close()
			tt.Frame()
			if err := tt.Click("removed-project"); err != nil {
				t.Fatal(err)
			}
			if err := tt.Click("Second · p2"); err != nil {
				t.Fatal(err)
			}
			a.qq.channel.Fail("fixture connection error")
			bumpSig(a.signals().sidebarRev)
			for range 3 {
				tt.Frame()
			}
			if err := tt.Click(locales.QqAppSecret()); err != nil {
				t.Fatal(err)
			}
			tt.Type("test-multi-project-secret")
			if err := tt.Click(locales.QqSave()); err != nil {
				t.Fatal(err)
			}
			waitQQView(t, tt, func() bool { return tt.HasText(locales.QqSaved()) })
			meta, err := qqbot.LoadChannel(qqChannelPath())
			if err != nil || meta.Project != "p1" || !slices.Equal(meta.Projects, []string{"p1", "p2"}) || meta.Enabled {
				t.Fatalf("scope not retained: %+v %v", meta, err)
			}
			shot(t, tt, fmt.Sprintf("settings-qq-projects-%t", dark))
			// Removing the original default must not leave it authorized.
			if err := tt.Click("demo · p1"); err != nil {
				t.Fatal(err)
			}
			if err := tt.Click(locales.QqSave()); err != nil {
				t.Fatal(err)
			}
			waitQQView(t, tt, func() bool { return a.qq.meta.Project == "p2" })
			if !slices.Equal(a.qq.meta.Projects, []string{"p2"}) {
				t.Fatal("revoked project remained authorized")
			}
		})
	}
}

func TestQQSettingsProjectLabelRenameAndManualAppIDSwitchClearsOwner(t *testing.T) {
	a := testApp(t)
	a.qq.meta = qqbot.ChannelConfig{AppID: "old-app", CredentialRef: "qqbot-old", Project: "p1", Projects: []string{"p1"}, Owner: "old-owner"}
	store := &fakeQQSecrets{values: map[string][]byte{"qqbot-old": []byte(`{"appId":"old-app","appSecret":"old-secret"}`)}}
	a.qq.store = store
	a.qq.test = func(context.Context, qqbot.Credentials) error { return nil }
	a.ss.page = "channels"
	tt := ui.NewTester(a.settingsView, 820, 1280)
	defer tt.Close()
	tt.Frame()
	if !tt.HasText("demo · p1") {
		t.Fatalf("expected initial project label, got %q", tt.Texts())
	}
	// Rename project and confirm checkbox label updates dynamically.
	a.st.Projects[0].Name = "Renamed Demo"
	bumpSig(a.signals().sidebarRev)
	tt.Frame()
	if !tt.HasText("Renamed Demo · p1") {
		t.Fatalf("renamed project label not updated, got %q", tt.Texts())
	}
	// Switching AppID with the untouched old owner clears owner on save.
	if err := tt.Click(locales.QqAppID()); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(0, ui.KeyBackspace)
	tt.Type("new-app")
	if err := tt.Click(locales.QqAppSecret()); err != nil {
		t.Fatal(err)
	}
	tt.Type("new-secret")
	if err := tt.Click(locales.QqSave()); err != nil {
		t.Fatal(err)
	}
	waitQQView(t, tt, func() bool { return a.qq.meta.AppID == "new-app" })
	if a.qq.meta.Owner != "" {
		t.Fatalf("switching AppID retained old bot owner: %q", a.qq.meta.Owner)
	}
}

func holdFakeKerod(t *testing.T) {
	t.Helper()
	dir, err := os.MkdirTemp("", "kero-qq-test-")
	if err != nil {
		t.Fatal(err)
	}
	sock := filepath.Join(dir, "d.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		os.RemoveAll(dir)
		t.Fatal(err)
	}
	t.Setenv("KERO_SOCKET", sock)
	done := make(chan struct{})
	t.Cleanup(func() {
		close(done)
		ln.Close()
		os.RemoveAll(dir)
	})
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				<-done
				c.Close()
			}(conn)
		}
	}()
}

func TestQQSettingsEnableRollbackAndPairAgainUsesCurrentScope(t *testing.T) {
	holdFakeKerod(t)
	a := testApp(t)
	a.st.Projects = append(a.st.Projects, proto.Project{ID: "p2", Name: "Second", Dir: "/tmp/second"})
	prev := qqbot.ChannelConfig{AppID: "app", CredentialRef: "qqbot-ref", Project: "p1", Projects: []string{"p1"}, Owner: "owner", Enabled: false}
	a.qq.meta = prev
	if err := qqbot.SaveChannel(qqChannelPath(), prev); err != nil {
		t.Fatal(err)
	}
	store := &fakeQQSecrets{values: map[string][]byte{"qqbot-ref": []byte(`{"appId":"app","appSecret":"secret"}`)}}
	a.qq.store = store
	a.ss.page = "channels"
	tt := ui.NewTester(a.settingsView, 820, 1280)
	defer tt.Close()
	tt.Frame()
	// Start the channel without pumping a UI frame so Enable invokes Start and fails.
	if err := a.qq.channel.Start(prev, qqbot.Credentials{AppID: "app", Secret: "secret"}); err != nil {
		t.Fatal(err)
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = a.qq.channel.StopAndWait(ctx)
	}()
	if err := tt.Click(locales.QqEnable()); err != nil {
		t.Fatal(err)
	}
	waitQQView(t, tt, func() bool { return tt.HasText(locales.QqOperationFailed()) })
	loaded, err := qqbot.LoadChannel(qqChannelPath())
	if err != nil || loaded.Enabled {
		t.Fatalf("failed Start left Enabled=true on disk: %+v %v", loaded, err)
	}
	// Select p2 and click Pair Again: saved scope must include p2 and clear owner.
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_ = a.qq.channel.StopAndWait(ctx)
	waitQQView(t, tt, func() bool { return a.qq.channel.Snapshot().Connection == "stopped" })
	if err := tt.Click("Second · p2"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click(locales.QqPairAgain()); err != nil {
		t.Fatal(err)
	}
	waitQQView(t, tt, func() bool { return a.qq.meta.Enabled && a.qq.meta.Owner == "" })
	if !slices.Equal(a.qq.meta.Projects, []string{"p1", "p2"}) {
		t.Fatalf("pair again ignored selected projects: %+v", a.qq.meta.Projects)
	}
}

func TestQQSettingsPaneFilterAndResetOnClose(t *testing.T) {
	holdFakeKerod(t)
	a := testApp(t)
	meta := qqbot.ChannelConfig{AppID: "app", CredentialRef: "qqbot-ref", Project: "p1", Projects: []string{"p1"}, Owner: "owner", Enabled: true}
	a.qq.meta = meta
	if err := a.qq.channel.Start(meta, qqbot.Credentials{AppID: "app", Secret: "secret"}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = a.qq.channel.StopAndWait(ctx)
	})
	a.st.Sessions = []proto.Session{
		{
			ID: "s1", Project: "p1", Name: "Work",
			Panes: []proto.Pane{
				{ID: "valid", Dir: "/tmp/p1", Agent: "codex", Status: proto.Idle, AgentSession: &proto.AgentSession{Agent: "codex", ID: "t1"}},
				{ID: "nosess", Dir: "/tmp/p1", Agent: "codex", Status: proto.Idle},
				{ID: "exited", Dir: "/tmp/p1", Agent: "codex", Status: proto.Exited, AgentSession: &proto.AgentSession{Agent: "codex", ID: "t2"}},
			},
		},
	}
	a.ss.page = "channels"
	tt := ui.NewTester(a.settingsView, 820, 1280)
	defer tt.Close()
	tt.Frame()
	if err := tt.Click(locales.QqChooseSession()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tt.HasText("Work · codex · nosess") || tt.HasText("Work · codex · exited") {
		t.Fatalf("unmatched panes appeared in bind dropdown: %q", tt.Texts())
	}
	if !tt.HasText("Work · codex · valid") {
		t.Fatalf("valid pane missing from dropdown: %q", tt.Texts())
	}
	// Selecting the pane then closing it resets the dropdown cleanly.
	if err := tt.Click("Work · codex · valid"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	a.st.Sessions[0].Panes[0].Status = proto.Exited
	bumpSig(a.signals().sidebarRev)
	tt.Frame()
	if !tt.HasText(locales.QqChooseSession()) {
		t.Fatalf("closed pane selection was not reset: %q", tt.Texts())
	}
}

func TestRestoreQQIsIdempotent(t *testing.T) {
	holdFakeKerod(t)
	a := testApp(t)
	meta := qqbot.ChannelConfig{AppID: "app", CredentialRef: "qqbot-ref", Project: "p1", Projects: []string{"p1"}, Owner: "owner", Enabled: true}
	a.qq.meta = meta
	store := &fakeQQSecrets{values: map[string][]byte{"qqbot-ref": []byte(`{"appId":"app","appSecret":"secret"}`)}}
	a.qq.store = store
	if err := a.qq.channel.Start(meta, qqbot.Credentials{AppID: "app", Secret: "secret"}); err != nil {
		t.Fatal(err)
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = a.qq.channel.StopAndWait(ctx)
	}()
	// Calling restoreQQ while already active must not fail or overwrite connection state.
	a.restoreQQ()
	time.Sleep(50 * time.Millisecond)
	if st := a.qq.channel.Snapshot(); st.Connection == "failed" || st.Problem != "" {
		t.Fatalf("restoreQQ disrupted active channel: %+v", st)
	}
}
