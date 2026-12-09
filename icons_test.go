package main

import (
	"testing"

	"kero/internal/proto"
)

func TestProgramIconPi(t *testing.T) {
	if programIcons["pi"] == nil {
		t.Fatal("pi icon is not registered")
	}
	got := programIcon(&proto.Pane{Agent: "pi", Process: "pi", Runtime: "node"})
	if got != programIcons["pi"] {
		t.Fatalf("got %p, want pi icon %p (node=%p)", got, programIcons["pi"], programIcons["node"])
	}
}

func TestProgramIconKimi(t *testing.T) {
	if programIcons["kimi"] == nil {
		t.Fatal("kimi icon is not registered")
	}
	if programIcons["kimi-code"] != programIcons["kimi"] {
		t.Fatal("kimi-code alias icon does not match kimi")
	}
	got := programIcon(&proto.Pane{Agent: "kimi", Process: "kimi"})
	if got != programIcons["kimi"] {
		t.Fatalf("got %p, want kimi icon %p", got, programIcons["kimi"])
	}
	if reviewMenuIcons["kimi"] == nil {
		t.Fatal("reviewMenuIcons[kimi] is nil")
	}
}
