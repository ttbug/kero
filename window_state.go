package main

import (
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/egoist/mygo"
)

// windowStateStore keeps MyGo's window-state.json format and location, but
// restores Settings to its normal bounds rather than full screen or maximized.
type windowStateStore struct {
	path   string
	loaded map[string]mygo.WindowState
}

func settingsNormalState(states map[string]mygo.WindowState) {
	for _, key := range []string{"settings", "doc-preview"} {
		if st, ok := states[key]; ok {
			st.FullScreen, st.Maximized = false, false
			states[key] = st
		}
	}
}

func (s *windowStateStore) LoadWindowStates() (map[string]mygo.WindowState, error) {
	b, err := os.ReadFile(s.path)
	s.loaded = map[string]mygo.WindowState{}
	if err == nil {
		var states map[string]mygo.WindowState
		if json.Unmarshal(b, &states) == nil && states != nil {
			s.loaded = states
		}
	}
	// Missing, unreadable or damaged state uses defaults, as MyGo's store does.
	settingsNormalState(s.loaded)
	return s.loaded, nil
}

func (s *windowStateStore) SaveWindowStates(states map[string]mygo.WindowState) error {
	settingsNormalState(states)
	// MyGo keeps the map returned by LoadWindowStates for this run. Filter
	// that map too, so closing and reopening Settings or doc preview cannot restore full screen.
	for _, key := range []string{"settings", "doc-preview"} {
		if st, ok := states[key]; ok && s.loaded != nil {
			s.loaded[key] = st
		}
	}
	b, err := json.MarshalIndent(states, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(s.path+".tmp", b, 0o644); err != nil {
		return err
	}
	return os.Rename(s.path+".tmp", s.path)
}
