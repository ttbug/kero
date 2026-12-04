package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo"
)

func TestSettingsWindowRestoresOnlyBounds(t *testing.T) {
	path := filepath.Join(t.TempDir(), "window-state.json")
	main := mygo.WindowState{X: 50, Y: 70, Width: 1180, Height: 760, FullScreen: true, Maximized: true}
	want := mygo.WindowState{X: 454, Y: 149, Width: 820, Height: 620,
		PixelX: 908, PixelY: 298, PixelWidth: 1640, PixelHeight: 1240}
	full := want
	full.FullScreen, full.Maximized = true, true
	b, err := json.Marshal(map[string]mygo.WindowState{"main": main, "settings": full})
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
	check := func(states map[string]mygo.WindowState) {
		t.Helper()
		if states["settings"] != want || states["main"] != main {
			t.Fatalf("unexpected window states: %+v", states)
		}
	}
	check(loaded)
	// MyGo captures a manually fullscreened window into the loaded map,
	// then saves a snapshot when it closes. Reopening uses the loaded map.
	loaded["settings"] = full
	if err := s.SaveWindowStates(map[string]mygo.WindowState{"main": main, "settings": full}); err != nil {
		t.Fatal(err)
	}
	check(loaded)
	restarted := &windowStateStore{path: path}
	saved, err := restarted.LoadWindowStates()
	if err != nil {
		t.Fatal(err)
	}
	check(saved)
	if err := s.SaveWindowStates(map[string]mygo.WindowState{}); err != nil {
		t.Fatal(err)
	}
	cleared, err := restarted.LoadWindowStates()
	if err != nil || len(cleared) != 0 {
		t.Fatalf("cleared state: %+v, %v", cleared, err)
	}
}

func TestWindowStateDefaults(t *testing.T) {
	for _, data := range []string{"", "{broken", "null", `{"main":{"width":1180,"height":760}}`} {
		t.Run(data, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "window-state.json")
			if data != "" {
				if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			s := &windowStateStore{path: path}
			loaded, err := s.LoadWindowStates()
			if err != nil || loaded == nil {
				t.Fatalf("defaults: %+v, %v", loaded, err)
			}
			if _, ok := loaded["settings"]; ok {
				t.Fatal("invented settings state")
			}
		})
	}
}
