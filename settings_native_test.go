//go:build darwin && nativeui

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/updater/native"
)

// Opt in with go test -tags nativeui -run TestNativeSettingsOverFullScreenParent.
// This creates real windows and temporarily enters a full-screen Space.
func TestMain(m *testing.M) {
	mygo.App.SetName("Kero Settings Native Test")
	mygo.Use(native.Plugin)
	mygo.App.OnWindowAllClosed(func() {})
	code := 1
	mygo.App.WhenReady(func() {
		go func() {
			code = m.Run()
			mygo.App.Quit()
		}()
	})
	if err := mygo.App.Run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(code)
}

func TestNativeSettingsOverFullScreenParent(t *testing.T) {
	a := testApp(t)
	mygo.App.SetWindowStateStore(&windowStateStore{path: filepath.Join(t.TempDir(), "window-state.json")})
	a.win = mygo.NewWindow(mygo.WindowOptions{
		Title: "Settings full-screen regression", Width: 400, Height: 300, X: 80, Y: 80,
	})
	defer a.win.Destroy()
	wait := func(label string, ready func() bool) {
		t.Helper()
		deadline := time.Now().Add(10 * time.Second)
		for time.Now().Before(deadline) {
			if ready() {
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatalf("timed out: %s", label)
	}
	a.win.Show()
	mygo.App.Focus()
	wait("main window is on screen", func() (visible bool) {
		mygo.RunOnMain(func() {
			native := objc.ID(a.win.NativeHandle())
			visible = native.Send(objc.RegisterName("occlusionState"))&(1<<1) != 0
		})
		return visible
	})
	entered := make(chan struct{}, 1)
	a.win.OnEnterFullScreen(func() { entered <- struct{}{} })
	a.win.SetFullScreen(true)
	select {
	case <-entered:
	case <-time.After(10 * time.Second):
		t.Fatal("main window did not finish entering full screen")
	}
	for i := range 2 {
		opened := make(chan *mygo.Window, 1)
		a.win.Update(func() {
			a.openSettings("")
			opened <- a.setWin
		})
		var win *mygo.Window
		select {
		case win = <-opened:
		case <-time.After(10 * time.Second):
			t.Fatal("settings did not open")
		}
		wait("settings becomes visible", win.IsVisible)
		var parent uintptr
		var active, fullScreenAllowed bool
		mygo.RunOnMain(func() {
			native := objc.ID(win.NativeHandle())
			parent = uintptr(native.Send(objc.RegisterName("parentWindow")))
			active = native.Send(objc.RegisterName("isOnActiveSpace")) != 0
			fullScreenAllowed = native.Send(objc.RegisterName("collectionBehavior"))&(1<<7) != 0
		})
		bounds := win.Bounds()
		t.Logf("open %d: bounds=%+v fullscreen=%v onActiveSpace=%v parent=%v", i+1, bounds, win.IsFullScreen(), active, parent == a.win.NativeHandle())
		if win.IsFullScreen() || fullScreenAllowed || bounds.Width != 820 || bounds.Height != 620 ||
			parent != a.win.NativeHandle() || !active || !a.win.IsFullScreen() {
			win.Destroy()
			t.Fatal("settings must stay at normal bounds above its full-screen parent")
		}
		win.Close()
	}
	a.win.SetFullScreen(false)
	wait("main window leaves full screen", func() bool { return !a.win.IsFullScreen() })
}
