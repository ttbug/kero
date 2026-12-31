# Program resume through OSC 7577

Kero accepts the [Program Resume Protocol](https://www.superlogical.com/rex/docs/build/program-resume) from local programs on macOS and Linux, with a supported POSIX shell and an unprivileged user. Pi and Codex are the trusted programs. This restores saved program sessions after kerod restarts; it does not restore process memory or report whether an agent is working.

The PTY-owning kerod generates a fresh `OSC7577_TOKEN` for each pane start. It never inherits a token from its parent or configured environment, saves it, or forwards it to another host. Windows and unsupported shells do not advertise the protocol. Programs must avoid passing their token to sandboxed children or remote programs, as specified by the protocol.

## Receiving and restoring

- The bounded OSC scanner accepts fragmented reports. The receiver checks the plain SHA-256 suffix MAC (not HMAC), a 60-second time window, per-owner timestamp ordering, strict fields, base64, UTF-8, command paths, and required extensions. Reports are limited to 4096 bytes and 64 arguments.
- Owners must be live descendants of the pane's initial process and run as the same user. Process start identities detect PID reuse. Each pane keeps one record, with the last accepted owner winning. Owner exit has a two-second grace period for logout/shutdown.
- Only commands accepted by a program's complete-argument trust policy are stored. Reports from programs not listed in `resumeTrust` are ignored on unmanaged panes so Hook-based recovery keeps working. Unknown/untrusted flags from a supported program, or a valid `clear`/rejected update from the owning program, revoke that record and suppress legacy restoration. Invalid authentication or stale reports leave records untouched.
- Resume records are separate from status reports and `AgentSession`. OSC 133 prompt markers, screen clearing and terminal resets cannot remove them. Updates and clears are saved in the existing private, atomic `state.json` storage. Tokens are never stored there.
- Restoration checks the current user, working directory, trust policy and `resume-agents` setting again. It consumes records on disk before launch, so a failed attempt without a fresh report cannot repeat on the next restart. If that write fails, protocol commands are not started.
- The shell initializes its environment, then changes to the recorded directory and receives the command as positional arguments. Reported arguments are never inserted into shell source. Missing directories or untrusted/consumed records restore a shell. Existing Hook-based restoration remains available for panes that have never reported through OSC 7577. A new conversation associated by a Hook or explicit resume arguments can use legacy recovery again after a clear; repeating the old Hook does not cancel revocation.

The existing shell startup uses an interactive login shell with `-c`, followed by a shell after the command exits. This retains its existing job-control limitations; full suspended-job restoration is not provided. The protocol does not capture environment variables, so profiles and resource restrictions must be carried in the reported command when needed.

## Pi policy

Pi must report `pi --session <id-or-absolute-file>`, with an optional absolute executable path. Each flag may occur once. The currently trusted additional flags are:

- Absolute directory values: `--agent-dir`, `--session-dir`.
- Tool allowlists: `--tools` with a simple comma-separated tool-name/pattern list.
- Restrictions: `--no-extensions`, `--no-mcp`, `--no-skills`, `--no-prompt-templates`, `--no-themes`, `--no-context-files`, `--no-tools`, `--no-builtin-tools`.

Explicit extension loading, system-prompt overrides, short flag aliases and other flags are not trusted yet. Such reports revoke the previous command instead of restoring the session with restrictions silently removed. Configured directories still contain the user's trusted settings and resources; this policy is not a sandbox.

## Codex policy

Codex must report `codex resume <session-id>`, with an optional absolute executable path and an optional single `--no-daemon` flag (before or after the session ID). The session ID must match Kero's strict session ID pattern and cannot start with `-`.

Other flags (such as `-c`/`--config`, `--sandbox`, `--model`, `--profile`, `--all`, `--last`, or `--dangerously-bypass-*`) and trailing prompts are rejected so untrusted or non-resuming commands are never replayed.

## Adding another program

1. Verify its real reports against the protocol and a released implementation. Check session switches, clears, ordinary quit, terminal loss, and preservation of restrictions/resources.
2. Add a full-argument validator to `resumeTrust` in `internal/daemon/resume.go`. Require a genuine resume operation, reject unknown/duplicate flags, and validate paths and all accepted values. No parser, persistence or executor changes are needed.
3. Add policy tests and an opt-in integration test that starts the real program, captures its record, restores through kerod, and verifies the same history and restrictions. Verify revocation prevents legacy fallback and that failures cannot loop.
4. Add agent-specific session metadata, title and icon support separately if needed. Protocol recovery does not require an `AgentSession` adapter or a Hook.

Run the common regression tests:

```sh
TMPDIR=/tmp go test -race ./internal/daemon -run 'TestParseProgramResume|TestPiResumeTrust|TestCodexResumeTrust|TestResume|TestCodexResume' -count=1
```

With Pi installed, run the actual PTY/persistence/restore test. It uses an offline v3 history fixture, temporary profiles and no model requests:

```sh
KERO_TEST_PI=1 TMPDIR=/tmp go test -race ./internal/daemon -run '^TestPiProgramResumeIntegration$' -count=1 -v
```

With Codex installed, run its actual PTY/persistence/restore test against a local mock responses server (with `CODEX_HOME` unset, as Codex suppresses OSC 7577 when it is set):

```sh
KERO_TEST_CODEX=1 TMPDIR=/tmp go test -race ./internal/daemon -run '^TestCodexProgramResumeIntegration$' -count=1 -v
```
