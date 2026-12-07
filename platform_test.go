package main

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/egoist/mygo"
)

// The configuration does not open when the text editor cannot be
// started, and the Settings window says so — its own toast, not the
// main window's, which is not shown in it.
func TestOpenConfigSaysItCouldNotStart(t *testing.T) {
	if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
		// The editor's path is absolute there (or found through
		// Windows' own directories), not through PATH.
		t.Skip("the editor is not found through PATH")
	}
	t.Setenv("PATH", t.TempDir())
	a := testApp(t)
	a.openConfig()
	if a.ss.toast == "" {
		t.Error("the configuration did not open, and the Settings window said nothing")
	}
	if a.pendingToast != "" {
		t.Error("the toast went to the main window, where the Settings window does not show it")
	}
}

// The configuration that cannot be written is not opened either: the
// editor would open a file of its own making, and the Settings window
// says what happened instead.
func TestOpenConfigSaysItCouldNotBeWritten(t *testing.T) {
	a := testApp(t)
	// A file where the configuration's folder should be: there is no
	// folder to write the configuration in.
	blocker := filepath.Join(t.TempDir(), "blocker")
	if err := os.WriteFile(blocker, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("KERO_CONFIG", filepath.Join(blocker, "config"))
	a.openConfig()
	if a.ss.toast == "" {
		t.Error("the configuration could not be written, and the Settings window said nothing")
	}
}

func TestFramedDarwinUsesHiddenTitleBarWithoutToolbar(t *testing.T) {
	orig := ownControls
	t.Cleanup(func() { ownControls = orig })

	ownControls = false
	got := framed(mygo.WindowOptions{})
	if got.TitleBarStyle != mygo.TitleBarHidden {
		t.Fatalf("darwin TitleBarStyle = %q, want %q", got.TitleBarStyle, mygo.TitleBarHidden)
	}
	if got.TitleBarHeight != topBar {
		t.Fatalf("darwin TitleBarHeight = %d, want %d", got.TitleBarHeight, topBar)
	}
	wantLights := mygo.Point{X: 18, Y: barMid - 7}
	if got.TrafficLightPosition == nil || *got.TrafficLightPosition != wantLights {
		t.Fatalf("darwin TrafficLightPosition = %+v, want %+v", got.TrafficLightPosition, wantLights)
	}

	ownControls = true
	nonMac := framed(mygo.WindowOptions{})
	if nonMac.TitleBarStyle != mygo.TitleBarHidden || !nonMac.HideWindowButtons || !nonMac.AutoHideMenuBar || nonMac.TrafficLightPosition != nil {
		t.Fatalf("ownControls framed options = %+v, want hidden titlebar with hidden buttons, auto-hide menu bar, and nil TrafficLightPosition", nonMac)
	}
}

func TestAuxiliaryWindowOptions(t *testing.T) {
	origDarwin := darwinAuxiliaryWindow
	origControls := ownControls
	t.Cleanup(func() {
		darwinAuxiliaryWindow = origDarwin
		ownControls = origControls
	})

	parent := new(mygo.Window)

	darwinAuxiliaryWindow = true
	ownControls = false
	macOpts := auxiliaryWindowOptions(parent, mygo.WindowOptions{
		Title:  "Preview",
		Width:  960,
		Height: 720,
	})
	if macOpts.Parent != nil {
		t.Fatalf("darwin auxiliary Parent = %p, want nil", macOpts.Parent)
	}
	if !macOpts.DisableFullScreen {
		t.Fatalf("darwin auxiliary DisableFullScreen = false, want true")
	}
	if !macOpts.Hidden {
		t.Fatalf("darwin auxiliary Hidden = false, want true before NSWindow collectionBehavior setup")
	}
	if macOpts.TitleBarStyle != mygo.TitleBarHidden {
		t.Fatalf("darwin auxiliary TitleBarStyle = %q, want %q", macOpts.TitleBarStyle, mygo.TitleBarHidden)
	}

	darwinAuxiliaryWindow = false
	ownControls = true
	otherOpts := auxiliaryWindowOptions(parent, mygo.WindowOptions{
		Title:  "Preview",
		Width:  960,
		Height: 720,
	})
	if otherOpts.Parent != parent {
		t.Fatalf("non-darwin auxiliary Parent = %p, want %p", otherOpts.Parent, parent)
	}
	if !otherOpts.DisableFullScreen {
		t.Fatalf("non-darwin auxiliary DisableFullScreen = false, want true")
	}
	if otherOpts.Hidden {
		t.Fatalf("non-darwin auxiliary Hidden = true, want false")
	}
}
