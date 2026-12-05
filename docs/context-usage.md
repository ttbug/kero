# Context usage warnings

An agent pane shows a warning above its terminal when its latest reported context usage exceeds 80%. **Hand Off** opens the existing handoff dialog for that pane. **Not Now** hides the current warning until usage drops to 80% or below and rises again. Each pane and conversation has its own warning. Narrow panes use two rows.

Codex usage is read automatically from the associated conversation's JSONL transcript. Kero uses `info.last_token_usage.total_tokens` and `info.model_context_window`, never accumulated session usage. Reads run in the daemon every two seconds, consume at most 2 MiB per poll, and skip records larger than 1 MiB. Large histories may take multiple polls to catch up; no historical warning is published before reaching the tail. Compaction clears the old measurement. Unavailable or invalid measurements hide the warning.

Claude Code supplies an explicit context window size through its status line JSON. Configure its `statusLine.command` to run `kero hook claude-context`, optionally followed by the previous status line command as **one shell-quoted argument**. The wrapper forwards the original JSON and stdout to that command unchanged. It only reports inside Kero, never starts a daemon, and limits socket reporting to 500 ms including connection establishment. Restart with the updated Kero application/daemon before expecting warnings.

Claude usage is `current_usage.input_tokens + cache_read_input_tokens + cache_creation_input_tokens`, divided by `context_window_size`. Output tokens and accumulated billing usage are excluded. Missing/null current usage is empty after compaction. The percentage is against the reported full window, not an estimate of the agent's auto-compaction threshold. No model capacity is hardcoded.

Neither adapter reads terminal screen text or changes conversation records. Measurements and dismissals are transient and are not restored across application/daemon restarts. Claude requires a reliable agent session association from Kero's existing session hook. Remote hosts need the updated daemon and the hook configured on that host.

Protocol references: [Codex token usage implementation](https://github.com/openai/codex/blob/main/codex-rs/tui/src/token_usage.rs) and [Claude Code status line fields](https://code.claude.com/docs/en/statusline#context-window-fields).
