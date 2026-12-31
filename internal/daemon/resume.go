package daemon

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Program Resume Protocol: https://www.superlogical.com/rex/docs/build/program-resume.
// These records belong to the PTY, independently of status reports and AgentSession.
// One record per pane, last accepted owner wins. Never replay them from scrollback.
type programResume struct {
	Argv      []string `json:"argv"`
	Cwd       string   `json:"cwd"`
	User      string   `json:"user"`
	Attempted bool     `json:"attempted,omitempty"`
}

type resumeOwner struct {
	PID      int
	Identity string
	Time     int64
	Gone     time.Time
}

type resumeReport struct {
	PID   int
	Time  int64
	Argv  []string
	Cwd   string
	Clear bool
}

type resumeDisposition int

const (
	resumeIgnored resumeDisposition = iota
	resumeRejected
	resumeAccepted
)

var (
	resumeKey   = regexp.MustCompile(`^[a-z]+$`)
	resumeValue = regexp.MustCompile(`^[A-Za-z0-9_.,+/=-]*$`)
	resumeInt   = regexp.MustCompile(`^[1-9][0-9]*$`)
	resumeTools = regexp.MustCompile(`^[A-Za-z0-9_*,.-]+$`)
)

// Verify authentication and freshness before parsing untrusted command fields.
// A verified but invalid update revokes its owner's old record; an unverified
// report must have no effect at all.
func parseProgramResume(body, token string, now time.Time) (r resumeReport, result resumeDisposition) {
	if token == "" {
		return r, resumeIgnored
	}
	i := strings.LastIndex(body, ":mac=")
	if i < 0 {
		return r, resumeIgnored
	}
	mac := body[i+5:]
	expected := sha256.Sum256([]byte(body[:i] + ":" + token))
	if len(mac) != 64 || mac != strings.ToLower(mac) || subtle.ConstantTimeCompare([]byte(mac), []byte(hex.EncodeToString(expected[:]))) != 1 {
		return r, resumeIgnored
	}
	pairs := strings.Split(body[:i], ":")
	for _, p := range pairs {
		k, v, _ := strings.Cut(p, "=")
		if k == "pid" && r.PID == 0 && resumeInt.MatchString(v) {
			r.PID, _ = strconv.Atoi(v)
		}
		if k == "time" && r.Time == 0 && resumeInt.MatchString(v) {
			r.Time, _ = strconv.ParseInt(v, 10, 64)
		}
	}
	if r.Time == 0 || r.Time < now.Unix()-60 || r.Time > now.Unix()+60 {
		return r, resumeIgnored
	}
	fields := map[string]string{}
	for _, p := range pairs {
		k, v, ok := strings.Cut(p, "=")
		_, duplicate := fields[k]
		if !ok || !resumeKey.MatchString(k) || !resumeValue.MatchString(v) || duplicate || k == "mac" {
			return r, resumeRejected
		}
		fields[k] = v
	}
	if r.PID <= 0 || len(body)+9 > maxOSC {
		return r, resumeRejected
	}
	if need, ok := fields["need"]; ok {
		for _, k := range strings.Split(need, ",") {
			if !slices.Contains([]string{"pid", "time", "mac", "argv", "cwd", "clear", "need"}, k) {
				return r, resumeRejected
			}
		}
	}
	argv, hasArgv := fields["argv"]
	clear, hasClear := fields["clear"]
	if hasArgv == hasClear || hasClear && clear != "1" {
		return r, resumeRejected
	}
	if cwd, ok := fields["cwd"]; ok {
		var valid bool
		r.Cwd, valid = decodeResumeText(cwd)
		if !valid || !filepath.IsAbs(r.Cwd) {
			return r, resumeRejected
		}
	}
	if hasClear {
		r.Clear = true
		return r, resumeAccepted
	}
	args := strings.Split(argv, ",")
	if len(args) > 64 {
		return r, resumeRejected
	}
	for _, a := range args {
		decoded, ok := decodeResumeText(a)
		if !ok {
			return r, resumeRejected
		}
		r.Argv = append(r.Argv, decoded)
	}
	if !resumeExecutable(r.Argv[0]) {
		return r, resumeRejected
	}
	return r, resumeAccepted
}

func decodeResumeText(v string) (string, bool) {
	encoding := base64.StdEncoding.Strict()
	if !strings.Contains(v, "=") {
		encoding = base64.RawStdEncoding.Strict()
	}
	b, err := encoding.DecodeString(v)
	if err != nil || !validResumeText(string(b)) {
		return "", false
	}
	return string(b), true
}

func validResumeText(s string) bool {
	if !utf8.ValidString(s) {
		return false
	}
	for _, r := range s {
		if r < 0x20 || r >= 0x7f && r <= 0x9f {
			return false
		}
	}
	return true
}

func resumeExecutable(s string) bool {
	return s != "" && (filepath.IsAbs(s) || !strings.HasPrefix(s, "-") && !strings.ContainsAny(s, `/\:`))
}

// Add a program's full-argument policy here; protocol, storage and execution
// never need to know its session-id format. Unknown programs/flags fail closed.
var resumeTrust = map[string]func([]string) bool{
	"pi":    trustPiResume,
	"codex": trustCodexResume,
}

func resumePolicy(argv []string) func([]string) bool {
	if len(argv) == 0 || len(argv) > 64 || !resumeExecutable(argv[0]) {
		return nil
	}
	return resumeTrust[filepath.Base(argv[0])]
}

func trustedResumeCommand(argv []string) bool {
	policy := resumePolicy(argv)
	if policy == nil {
		return false
	}
	for _, a := range argv {
		if !validResumeText(a) {
			return false
		}
	}
	return policy(argv[1:])
}

func trustCodexResume(args []string) bool {
	if len(args) < 2 || args[0] != "resume" {
		return false
	}
	id := ""
	seenNoDaemon := false
	for _, a := range args[1:] {
		if strings.HasPrefix(a, "-") {
			if a != "--no-daemon" || seenNoDaemon {
				return false
			}
			seenNoDaemon = true
			continue
		}
		if id != "" || !agentSessionRe.MatchString(a) {
			return false
		}
		id = a
	}
	return id != ""
}

func trustPiResume(args []string) bool {
	seen := map[string]bool{}
	for i := 0; i < len(args); i++ {
		flag := args[i]
		if seen[flag] {
			return false
		}
		seen[flag] = true
		switch flag {
		case "--no-extensions", "--no-mcp", "--no-skills", "--no-prompt-templates", "--no-themes", "--no-context-files", "--no-tools", "--no-builtin-tools":
		case "--session", "--agent-dir", "--session-dir", "--tools":
			i++
			if i == len(args) {
				return false
			}
			v := args[i]
			switch flag {
			case "--session":
				if !agentSessionRe.MatchString(v) && !filepath.IsAbs(v) {
					return false
				}
			case "--tools":
				if !resumeTools.MatchString(v) {
					return false
				}
			default:
				if !filepath.IsAbs(v) {
					return false
				}
			}
		default:
			return false
		}
	}
	return seen["--session"]
}

func resumeSupported(shell string) bool {
	return (runtime.GOOS == "darwin" || runtime.GOOS == "linux") && os.Geteuid() > 0 && posixShell(shellName(shell))
}

func newResumeToken() string {
	var b [24]byte
	rand.Read(b[:])
	return base64.RawURLEncoding.EncodeToString(b[:])
}

func processUnder(pid, ancestor int) bool {
	for range 128 {
		if pid <= 0 || ancestor <= 0 {
			return false
		}
		if pid == ancestor {
			return true
		}
		parent := procParent(pid)
		if parent == pid {
			return false
		}
		pid = parent
	}
	return false
}

// s.mu is held. Authentication does not replace local process ownership checks.
func (s *pane) handleResume(body string) {
	r, disposition := parseProgramResume(body, s.resumeToken, time.Now())
	if disposition == resumeIgnored {
		return
	}
	identity := procResumeIdentity(r.PID)
	if identity == "" || !processUnder(r.PID, s.shellPID) {
		return
	}
	if old, ok := s.resumeTimes[r.PID]; ok && old.Identity == identity && r.Time < old.Time {
		return
	}
	owner := s.resumeOwner.PID == r.PID && s.resumeOwner.Identity == identity
	knownProgram := disposition == resumeAccepted && !r.Clear && resumePolicy(r.Argv) != nil
	trusted := knownProgram && trustedResumeCommand(r.Argv)
	if !trusted {
		// Do not let unsupported speakers (or spurious clear/reject reports on
		// unmanaged panes) suppress legacy Hook-based restoration.
		if !s.resumeManaged && s.resume == nil && !knownProgram {
			return
		}
		if s.resume != nil && !owner {
			return
		}
	}
	if s.resumeTimes == nil {
		s.resumeTimes = map[int]resumeOwner{}
	}
	if _, ok := s.resumeTimes[r.PID]; !ok && len(s.resumeTimes) >= 64 {
		return
	}
	s.resumeTimes[r.PID] = resumeOwner{PID: r.PID, Identity: identity, Time: r.Time}
	if !trusted {
		dirty := s.resume != nil || !s.resumeManaged
		s.resume = nil
		s.resumeOwner = s.resumeTimes[r.PID]
		s.resumeManaged = true
		if dirty {
			s.resumeDirty = true
		}
		return
	}
	cwd := r.Cwd
	if cwd == "" {
		cwd = procCwd(r.PID)
	}
	if !filepath.IsAbs(cwd) {
		return
	}
	s.resume = &programResume{Argv: r.Argv, Cwd: cwd, User: strconv.Itoa(os.Geteuid())}
	s.resumeOwner = s.resumeTimes[r.PID]
	s.resumeManaged = true
	s.resumeDirty = true
}

// A short grace period preserves records when logout kills the program just
// before kerod. PID start identity also catches PID reuse. No OSC can clear this.
func (s *pane) checkResumeOwner(now time.Time) {
	for pid, owner := range s.resumeTimes {
		if procResumeIdentity(pid) != owner.Identity {
			delete(s.resumeTimes, pid)
		}
	}
	if s.resume == nil || s.resumeOwner.PID == 0 {
		return
	}
	if procResumeIdentity(s.resumeOwner.PID) == s.resumeOwner.Identity {
		s.resumeOwner.Gone = time.Time{}
		return
	}
	if s.resumeOwner.Gone.IsZero() {
		s.resumeOwner.Gone = now
	} else if now.Sub(s.resumeOwner.Gone) >= 2*time.Second {
		s.resume = nil
		s.resumeDirty = true
	}
}

func (sp savedPane) programResumeCommand(enabled bool) ([]string, string) {
	r := sp.Resume
	if !enabled || r == nil || r.Attempted || r.User != strconv.Itoa(os.Geteuid()) || !resumeSupported(userShell()) || !trustedResumeCommand(r.Argv) {
		return nil, "program resume unavailable or not trusted"
	}
	if st, err := os.Stat(r.Cwd); err != nil || !st.IsDir() || !filepath.IsAbs(r.Cwd) || !validResumeText(r.Cwd) {
		return nil, "program resume directory unavailable"
	}
	return slices.Clone(r.Argv), ""
}
