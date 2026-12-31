package daemon

import (
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

func signedResume(body, token string) string {
	return fmt.Sprintf("%s:mac=%x", body, sha256.Sum256([]byte(body+":"+token)))
}

func encodedResume(args ...string) string {
	parts := make([]string, len(args))
	for i, a := range args {
		parts[i] = base64.StdEncoding.EncodeToString([]byte(a))
	}
	return strings.Join(parts, ",")
}

func TestParseProgramResume(t *testing.T) {
	now := time.Unix(1796433440, 0)
	prefix := "pid=123:time=1796433440:"
	valid := prefix + "argv=" + encodedResume("pi", "--session", "abc")
	for _, tt := range []struct {
		name, body string
		want       resumeDisposition
	}{
		{"valid", valid, resumeAccepted},
		{"clear", prefix + "clear=1", resumeAccepted},
		{"unknown optional", valid + ":future=value", resumeAccepted},
		{"known need", valid + ":need=argv,cwd", resumeAccepted},
		{"unknown required", valid + ":need=future", resumeRejected},
		{"duplicate", valid + ":pid=123", resumeRejected},
		{"empty argument", prefix + "argv=" + encodedResume("pi", ""), resumeAccepted},
		{"empty executable", prefix + "argv=", resumeRejected},
		{"relative executable", prefix + "argv=" + encodedResume("./pi"), resumeRejected},
		{"relative cwd", valid + ":cwd=" + encodedResume("relative"), resumeRejected},
		{"control", prefix + "argv=" + encodedResume("pi", "bad\nvalue"), resumeRejected},
		{"invalid utf8", prefix + "argv=cGk=,/w==", resumeRejected},
		{"bad base64", valid + ":cwd=bad=padding", resumeRejected},
		{"both operations", valid + ":clear=1", resumeRejected},
		{"missing operation", prefix[:len(prefix)-1], resumeRejected},
		{"too many args", prefix + "argv=" + encodedResume(append([]string{"pi"}, slices.Repeat([]string{"a"}, 64)...)...), resumeRejected},
		{"invalid key", valid + ":BAD=x", resumeRejected},
		{"invalid value", valid + ":future=hello world", resumeRejected},
		{"stale", "pid=123:time=1796433379:clear=1", resumeIgnored},
		{"future", "pid=123:time=1796433501:clear=1", resumeIgnored},
		{"huge time", "pid=123:time=999999999999999999999:clear=1", resumeIgnored},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r, got := parseProgramResume(signedResume(tt.body, "test-token"), "test-token", now)
			if got != tt.want {
				t.Fatalf("got %v, want %v: %+v", got, tt.want, r)
			}
		})
	}
	for _, body := range []string{signedResume(valid, "wrong"), signedResume(valid, "test-token") + ":extra=1", "?"} {
		if _, got := parseProgramResume(body, "test-token", now); got != resumeIgnored {
			t.Fatal("unverified report was not ignored")
		}
	}
}

func TestPiResumeTrust(t *testing.T) {
	for _, tt := range []struct {
		args []string
		want bool
	}{
		{[]string{"pi", "--session", "abc-123"}, true},
		{[]string{"pi", "--agent-dir", "/tmp/profile", "--session-dir", "/tmp/sessions", "--session", "abc", "--no-extensions", "--no-mcp", "--tools", "read"}, true},
		{[]string{"pi", "--session", "abc", "--extension", "/tmp/run.js"}, false},
		{[]string{"pi", "--session", "abc", "--system-prompt", "do something"}, false},
		{[]string{"pi", "--session", "abc", "--agent-dir", "relative"}, false},
		{[]string{"pi", "--session", "abc", "--session", "other"}, false},
		{[]string{"pi", "--session", "abc", "--unknown"}, false},
		{[]string{"pi", "--session", "abc", "--tools"}, false},
		{[]string{"pi", "--session", "abc", "--tools", "read;touch /tmp/bad"}, false},
		{[]string{"pi", "--help"}, false},
		{[]string{"sh", "-c", "pi --session abc"}, false},
	} {
		if got := trustedResumeCommand(tt.args); got != tt.want {
			t.Errorf("%q: got %v, want %v", tt.args, got, tt.want)
		}
	}
}

func TestCodexResumeTrust(t *testing.T) {
	const id = "01a2cafc-c917-7070-a37d-87499b7a5321"
	for _, tt := range []struct {
		args []string
		want bool
	}{
		{[]string{"codex", "resume", id}, true},
		{[]string{"/opt/homebrew/Caskroom/codex/0.180.0/bin/codex", "resume", id}, true},
		{[]string{"/opt/homebrew/Caskroom/codex/0.180.0/bin/codex", "resume", id, "--no-daemon"}, true},
		{[]string{"codex", "resume", "--no-daemon", id}, true},
		{[]string{"codex", "resume"}, false},
		{[]string{"codex", "resume", "--last"}, false},
		{[]string{"codex", "resume", "--all", id}, false},
		{[]string{"codex", "resume", id, "--no-daemon", "--no-daemon"}, false},
		{[]string{"codex", "resume", id, "extra prompt"}, false},
		{[]string{"codex", "resume", "../bad"}, false},
		{[]string{"codex", "resume", "-bad"}, false},
		{[]string{"codex", "resume", id, "--dangerously-bypass-approvals-and-sandbox"}, false},
		{[]string{"codex", "resume", id, "-c", "shell=bad"}, false},
		{[]string{"codex", "resume", id, "--sandbox", "read-only"}, false},
		{[]string{"codex", "exec", "hi"}, false},
		{[]string{"codex", "--help"}, false},
		{[]string{"sh", "-c", "codex resume " + id}, false},
	} {
		if got := trustedResumeCommand(tt.args); got != tt.want {
			t.Errorf("%q: got %v, want %v", tt.args, got, tt.want)
		}
	}
}
