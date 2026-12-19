package cli

import (
	"errors"
	"testing"

	"kero/internal/proto"
)

func TestQQCommandValidationAndProjectScope(t *testing.T) {
	if !IsCommand("qq") || !localOnly["qq"] {
		t.Fatal("QQ must be a recognized local-only command")
	}
	for _, args := range [][]string{nil, {"--project"}, {"--project", "repo", "extra"}, {"--unknown"}} {
		if err := qqCmd(args); !errors.Is(err, errUsage) {
			t.Errorf("args %q: %v", args, err)
		}
	}
	t.Setenv("KERO_QQ_APP_ID", "")
	t.Setenv("KERO_QQ_APP_SECRET", "")
	if err := qqCmd([]string{"--project", "repo"}); !errors.Is(err, errUsage) {
		t.Fatal("missing credentials allowed connection")
	}
	st := proto.State{Projects: []proto.Project{{ID: "one", Name: "repo"}, {ID: "two", Name: "repo"}}}
	if _, err := qqProject(st, "repo"); err == nil {
		t.Fatal("ambiguous project accepted")
	}
	if p, err := qqProject(st, "two"); err != nil || p.ID != "two" {
		t.Fatal("exact project ID not resolved")
	}
	t.Setenv("KERO_QQ_APP_ID", "  app-id \n")
	t.Setenv("KERO_QQ_APP_SECRET", "\tsecret-val  ")
	id, secret := qqCredentials()
	if id != "app-id" || secret != "secret-val" {
		t.Fatalf("credentials not trimmed: %q %q", id, secret)
	}
	if len(qqSignals()) == 0 {
		t.Fatal("qqSignals returned empty list")
	}
}
