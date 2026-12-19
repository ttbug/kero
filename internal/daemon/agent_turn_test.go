package daemon

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kero/internal/proto"
)

func TestAgentTurnTranscriptBoundaries(t *testing.T) {
	const start = `{"type":"event_msg","payload":{"type":"task_started","turn_id":"t1"}}` + "\n"
	const user = `{"type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"hello"}]}}` + "\n"
	const final = `{"type":"response_item","payload":{"type":"message","role":"assistant","phase":"final_answer","content":[{"type":"output_text","text":"new answer"}]}}` + "\n"
	const done = `{"type":"event_msg","payload":{"type":"task_complete","turn_id":"t1","last_agent_message":"new answer"}}` + "\n"
	for _, tc := range []struct {
		name, agent, added, want string
		ready, fail              bool
	}{
		{"codex final", "codex", start + user + final + done, "new answer", true, false},
		{"codex ignores system user wrappers", "codex", start + `{"type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"# AGENTS.md instructions for repo\nrules"}]}}` + "\n" + `{"type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"<environment_context>\n<cwd>/repo</cwd>\n</environment_context>"}]}}` + "\n" + user + final + done, "new answer", true, false},
		{"completion carries answer", "codex", start + user + done, "new answer", true, false},
		{"commentary is not final", "codex", start + user + `{"type":"response_item","payload":{"role":"assistant","phase":"commentary","content":[{"type":"output_text","text":"working"}]}}` + "\n", "", false, false},
		{"unfinished final", "codex", start + user + final, "", false, false},
		{"partial json", "codex", start + user + final + strings.TrimSuffix(done, "\n"), "", false, false},
		{"local input first", "codex", start + strings.ReplaceAll(user, "hello", "local") + final + done, "", false, true},
		{"local steering", "codex", start + user + user + final + done, "", false, true},
		{"wrong completion", "codex", start + user + strings.ReplaceAll(done, "t1", "other"), "", false, true},
		{"next local turn", "codex", start + user + final + done + start + strings.ReplaceAll(user, "hello", "local"), "new answer", true, false},
		{"malformed record", "codex", start + user + "bad json\n" + final + done, "", false, true},
		{"claude final", "claude", `{"type":"user","uuid":"u","message":{"role":"user","content":"hello"}}` + "\n" + `{"type":"assistant","uuid":"a","parentUuid":"u","message":{"role":"assistant","stop_reason":"end_turn","content":[{"type":"thinking","thinking":"private"},{"type":"text","text":"new answer"}]}}` + "\n", "new answer", true, false},
		{"claude tool is not final", "claude", `{"type":"user","uuid":"u","message":{"role":"user","content":"hello"}}` + "\n" + `{"type":"assistant","uuid":"a","parentUuid":"u","message":{"role":"assistant","stop_reason":"tool_use","content":[{"type":"text","text":"working"}]}}` + "\n", "", false, false},
		{"claude wrong branch", "claude", `{"type":"user","uuid":"u","message":{"content":"hello"}}` + "\n" + `{"type":"assistant","uuid":"a","parentUuid":"other","message":{"stop_reason":"end_turn","content":"wrong"}}` + "\n", "", false, true},
		{"claude tool roundtrip", "claude", `{"type":"user","uuid":"u","message":{"content":"hello"}}` + "\n" + `{"type":"assistant","uuid":"tool","parentUuid":"u","message":{"stop_reason":"tool_use","content":[{"type":"tool_use","id":"call"}]}}` + "\n" + `{"type":"user","uuid":"result","parentUuid":"tool","message":{"content":[{"type":"tool_result","tool_use_id":"call","content":"private tool output"}]}}` + "\n" + `{"type":"assistant","uuid":"final","parentUuid":"result","message":{"stop_reason":"end_turn","content":[{"type":"text","text":"new answer"}]}}` + "\n", "new answer", true, false},
		{"claude tool result with text reminder", "claude", `{"type":"user","uuid":"u","message":{"content":"hello"}}` + "\n" + `{"type":"assistant","uuid":"tool","parentUuid":"u","message":{"stop_reason":"tool_use","content":[{"type":"tool_use","id":"call"}]}}` + "\n" + `{"type":"user","uuid":"result","parentUuid":"tool","message":{"content":[{"type":"tool_result","tool_use_id":"call","content":"private tool output"},{"type":"text","text":"<system-reminder>note</system-reminder>"}]}}` + "\n" + `{"type":"assistant","uuid":"final","parentUuid":"result","message":{"stop_reason":"end_turn","content":[{"type":"text","text":"new answer"}]}}` + "\n", "new answer", true, false},
		{"claude max tokens final", "claude", `{"type":"user","uuid":"u","message":{"role":"user","content":"hello"}}` + "\n" + `{"type":"assistant","uuid":"a","parentUuid":"u","message":{"role":"assistant","stop_reason":"max_tokens","content":[{"type":"text","text":"truncated answer"}]}}` + "\n", "truncated answer", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "transcript.jsonl")
			if err := os.WriteFile(path, []byte("{\"old\":\"history\"}\n"), 0600); err != nil {
				t.Fatal(err)
			}
			cursor, err := checkpointAgentTurn(path)
			if err != nil {
				t.Fatal(err)
			}
			f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0600)
			if err != nil {
				t.Fatal(err)
			}
			_, err = f.WriteString(tc.added)
			f.Close()
			if err != nil {
				t.Fatal(err)
			}
			got, err := readAgentTurn(tc.agent, path, cursor, "hello")
			if (err != nil) != tc.fail || got.Ready != tc.ready || got.Text != tc.want {
				t.Fatalf("got %+v, %v", got, err)
			}
		})
	}
}

func TestAgentTurnRejectsReplacedAndTruncatedHistory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "transcript.jsonl")
	for _, replacement := range []string{"", "{\"other\":\"history\"}\n"} {
		if err := os.WriteFile(path, []byte("{\"old\":\"history\"}\n"), 0600); err != nil {
			t.Fatal(err)
		}
		cursor, err := checkpointAgentTurn(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(replacement), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := readAgentTurn("codex", path, cursor, "hello"); err == nil {
			t.Fatal("accepted changed history")
		}
	}
}

func TestAgentTurnClaudeRealFormatAndFreshTranscript(t *testing.T) {
	path := filepath.Join(t.TempDir(), "new-session.jsonl")
	// 1. Fresh session: transcript does not exist before first prompt.
	cursor, err := checkpointAgentTurn(path)
	if err != nil || !cursor.Available || cursor.Offset != 0 || cursor.Anchor != "" {
		t.Fatalf("unexpected fresh cursor: %+v, %v", cursor, err)
	}
	if got, err := readAgentTurn("claude", path, cursor, "summary please"); err != nil || got.Ready {
		t.Fatalf("missing fresh file should stay pending: %+v, %v", got, err)
	}

	// 2. Real Claude Code tree: SessionStart attachment -> user -> attachments ->
	// parallel tool_use + branched tool_result -> attachments -> split thinking/text
	// final assistant sharing message.id -> system stop_hook_summary/turn_duration.
	const prefix = `{"type":"attachment","uuid":"att0","parentUuid":null,"isSidechain":false,"attachment":{"type":"hook_success"}}` + "\n" +
		`{"type":"user","uuid":"u1","parentUuid":"att0","isSidechain":false,"message":{"role":"user","content":"summary please"}}` + "\n" +
		`{"type":"attachment","uuid":"att1","parentUuid":"u1","isSidechain":false,"attachment":{"type":"environment"}}` + "\n" +
		`{"type":"attachment","uuid":"att2","parentUuid":"att1","isSidechain":false,"attachment":{"type":"instructions"}}` + "\n" +
		`{"type":"assistant","uuid":"a-think1","parentUuid":"att2","isSidechain":false,"message":{"id":"m1","role":"assistant","stop_reason":"tool_use","content":[{"type":"thinking","thinking":"plan"}]}}` + "\n" +
		`{"type":"assistant","uuid":"a-tool1","parentUuid":"a-think1","isSidechain":false,"message":{"id":"m1","role":"assistant","stop_reason":"tool_use","content":[{"type":"tool_use","id":"c1"}]}}` + "\n" +
		`{"type":"assistant","uuid":"a-tool2","parentUuid":"a-tool1","isSidechain":false,"message":{"id":"m1","role":"assistant","stop_reason":"tool_use","content":[{"type":"tool_use","id":"c2"}]}}` + "\n" +
		`{"type":"user","uuid":"tr1","parentUuid":"a-tool1","isSidechain":false,"message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"c1","content":"private1"}]}}` + "\n" +
		`{"type":"user","uuid":"tr2","parentUuid":"a-tool2","isSidechain":false,"message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"c2","content":"private2"}]}}` + "\n" +
		`{"type":"attachment","uuid":"att3","parentUuid":"tr2","isSidechain":false,"attachment":{"type":"deferred_tools"}}` + "\n"
	const finalThink = `{"type":"assistant","uuid":"a-final-think","parentUuid":"att3","isSidechain":false,"message":{"id":"m-final","role":"assistant","stop_reason":"end_turn","content":[{"type":"thinking","thinking":"private reasoning"}]}}` + "\n"
	const finalText = `{"type":"assistant","uuid":"a-final-text","parentUuid":"a-final-think","isSidechain":false,"message":{"id":"m-final","role":"assistant","stop_reason":"end_turn","content":[{"type":"text","text":"final answer"}]}}` + "\n"
	const systemEnd = `{"type":"system","subtype":"stop_hook_summary","uuid":"sys1","parentUuid":"a-final-text","isSidechain":false}` + "\n" +
		`{"type":"system","subtype":"turn_duration","uuid":"sys2","parentUuid":"sys1","isSidechain":false}` + "\n"

	// Thinking-only end_turn must wait for the sibling text block.
	if err := os.WriteFile(path, []byte(prefix+finalThink), 0600); err != nil {
		t.Fatal(err)
	}
	if got, err := readAgentTurn("claude", path, cursor, "summary please"); err != nil || got.Ready {
		t.Fatalf("thinking-only end_turn should wait: %+v, %v", got, err)
	}

	// Sibling text block + system end produces the final answer.
	if err := os.WriteFile(path, []byte(prefix+finalThink+finalText+systemEnd), 0600); err != nil {
		t.Fatal(err)
	}
	if got, err := readAgentTurn("claude", path, cursor, "summary please"); err != nil || !got.Ready || got.Text != "final answer" {
		t.Fatalf("expected final answer, got %+v, %v", got, err)
	}

	// Thinking-only end_turn followed by turn_duration with no text fails explicitly.
	const onlyThinkEnded = prefix + finalThink +
		`{"type":"system","subtype":"turn_duration","uuid":"sys2","parentUuid":"a-final-think","isSidechain":false}` + "\n"
	if err := os.WriteFile(path, []byte(onlyThinkEnded), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := readAgentTurn("claude", path, cursor, "summary please"); err == nil {
		t.Fatal("expected error for turn ended without text")
	}

	// Multiple text blocks sharing message.id are joined, and a subsequent local
	// user turn does not contaminate the current turn's final answer.
	const multiText = prefix +
		finalThink +
		`{"type":"assistant","uuid":"a-final-text1","parentUuid":"a-final-think","isSidechain":false,"message":{"id":"m-final","role":"assistant","stop_reason":"end_turn","content":[{"type":"text","text":"part 1"}]}}` + "\n" +
		`{"type":"assistant","uuid":"a-final-text2","parentUuid":"a-final-text1","isSidechain":false,"message":{"id":"m-final","role":"assistant","stop_reason":"end_turn","content":[{"type":"text","text":"part 2"}]}}` + "\n" +
		`{"type":"user","uuid":"u2","parentUuid":"a-final-text2","isSidechain":false,"message":{"role":"user","content":"next local prompt"}}` + "\n"
	if err := os.WriteFile(path, []byte(multiText), 0600); err != nil {
		t.Fatal(err)
	}
	if got, err := readAgentTurn("claude", path, cursor, "summary please"); err != nil || !got.Ready || got.Text != "part 1\npart 2" {
		t.Fatalf("expected joined answer without next turn, got %+v, %v", got, err)
	}

	// 3. Empty existing file (0 bytes) checkpoints and stays pending.
	emptyPath := filepath.Join(t.TempDir(), "empty.jsonl")
	if err := os.WriteFile(emptyPath, nil, 0600); err != nil {
		t.Fatal(err)
	}
	emptyCursor, err := checkpointAgentTurn(emptyPath)
	if err != nil || !emptyCursor.Available || emptyCursor.Offset != 0 || emptyCursor.Anchor != "" {
		t.Fatalf("unexpected empty file cursor: %+v, %v", emptyCursor, err)
	}
	if got, err := readAgentTurn("claude", emptyPath, emptyCursor, "summary please"); err != nil || got.Ready {
		t.Fatalf("empty file should stay pending: %+v, %v", got, err)
	}

	// 4. Non-zero offset whose file disappears fails without leaking path.
	missingDir := t.TempDir()
	missingPath := filepath.Join(missingDir, "gone.jsonl")
	_, err = readAgentTurn("claude", missingPath, proto.AgentTurnCursor{Available: true, Offset: 12, Anchor: "abc"}, "summary please")
	if err == nil || strings.Contains(err.Error(), missingPath) {
		t.Fatalf("expected redacted unavailable error, got %v", err)
	}

	// 5. Malformed cursor combinations fail closed.
	for _, bad := range []proto.AgentTurnCursor{
		{Available: true, Offset: 0, Anchor: "unexpected"},
		{Available: true, Offset: 10, Anchor: ""},
		{Available: true, Offset: -1, Anchor: ""},
	} {
		if _, err := readAgentTurn("claude", path, bad, "summary please"); err == nil {
			t.Fatalf("accepted invalid cursor %+v", bad)
		}
	}
}

func TestAgentTurnAntigravityRealFormatAndFreshTranscript(t *testing.T) {
	path := filepath.Join(t.TempDir(), "transcript.jsonl")
	// 1. Fresh session: transcript does not exist before first prompt.
	cursor, err := checkpointAgentTurn(path)
	if err != nil || !cursor.Available || cursor.Offset != 0 || cursor.Anchor != "" {
		t.Fatalf("unexpected fresh cursor: %+v, %v", cursor, err)
	}
	if got, err := readAgentTurn("antigravity", path, cursor, "check status"); err != nil || got.Ready {
		t.Fatalf("missing fresh file should stay pending: %+v, %v", got, err)
	}

	const userInput = `{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","content":"<USER_REQUEST>\ncheck status\n</USER_REQUEST>\n<ADDITIONAL_METADATA>\nThe current local time is: 2026-12-19T18:15:00+08:00.\n</ADDITIONAL_METADATA>\n<USER_SETTINGS_CHANGE>\nModel set\n</USER_SETTINGS_CHANGE>"}` + "\n"
	const sessionStart = `{"step_index":1,"source":"SYSTEM_SDK","type":"SYSTEM_MESSAGE","status":"DONE","content":"SessionStart hook"}` + "\n"
	const planCall = `{"step_index":2,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","content":"Inspecting files first.","thinking":"plan","tool_calls":[{"name":"read_file","args":{"Path":"a.go"}}]}` + "\n"
	const toolRun = `{"step_index":3,"source":"MODEL","type":"GENERIC","status":"RUNNING","content":"running..."}` + "\n"
	const toolDone = `{"step_index":4,"source":"MODEL","type":"GENERIC","status":"DONE","content":"file contents"}` + "\n"
	const exitPlan = `{"step_index":5,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","tool_calls":[{"name":"exit_plan_mode","args":{"plan":"do it"}}]}` + "\n"
	const planOff = `{"step_index":6,"source":"SYSTEM","type":"SYSTEM_MESSAGE","status":"DONE","content":"Plan mode is off"}` + "\n"
	const execYield = `{"step_index":7,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","content":"Waiting for background task."}` + "\n"
	const wakeMsg = `{"step_index":8,"source":"SYSTEM","type":"SYSTEM_MESSAGE","status":"DONE","content":"background task finished"}` + "\n"
	const execTool = `{"step_index":9,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","tool_calls":[{"name":"run_command","args":{"CommandLine":"go test"}}]}` + "\n"
	const finalResp = `{"step_index":10,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","content":"all checks passed"}` + "\n"

	// 2. Incomplete states (tool_calls / RUNNING) stay pending.
	for _, partial := range []string{
		userInput + sessionStart + planCall + toolRun,
		userInput + sessionStart + planCall + toolDone + `{"step_index":5,"source":"MODEL","type":"PLANNER_RESPONSE","status":"RUNNING","content":"draft"}` + "\n",
	} {
		if err := os.WriteFile(path, []byte(partial), 0600); err != nil {
			t.Fatal(err)
		}
		if got, err := readAgentTurn("antigravity", path, cursor, "check status"); err != nil || got.Ready {
			t.Fatalf("incomplete state should stay pending: %+v, %v", got, err)
		}
	}

	// 3. Full multi-stage transcript returns only the final PLANNER_RESPONSE after wakeup.
	full := userInput + sessionStart + planCall + toolRun + toolDone + exitPlan + planOff + execYield + wakeMsg + execTool + toolDone + finalResp
	if err := os.WriteFile(path, []byte(full), 0600); err != nil {
		t.Fatal(err)
	}
	if got, err := readAgentTurn("antigravity", path, cursor, "check status"); err != nil || !got.Ready || got.Text != "all checks passed" {
		t.Fatalf("expected final answer, got %+v, %v", got, err)
	}

	// 3b. SYSTEM_SDK after final PLANNER_RESPONSE preserves answer; SYSTEM wakeup resets it.
	postSDK := `{"step_index":11,"source":"SYSTEM_SDK","type":"SYSTEM_MESSAGE","status":"DONE","content":"post hook"}` + "\n"
	if err := os.WriteFile(path, []byte(full+postSDK), 0600); err != nil {
		t.Fatal(err)
	}
	if got, err := readAgentTurn("antigravity", path, cursor, "check status"); err != nil || !got.Ready || got.Text != "all checks passed" {
		t.Fatalf("SYSTEM_SDK cleared final answer: %+v, %v", got, err)
	}
	postWake := `{"step_index":11,"source":"SYSTEM","type":"SYSTEM_MESSAGE","status":"DONE","content":"wakeup"}` + "\n"
	if err := os.WriteFile(path, []byte(full+postWake), 0600); err != nil {
		t.Fatal(err)
	}
	if got, err := readAgentTurn("antigravity", path, cursor, "check status"); err != nil || got.Ready {
		t.Fatalf("SYSTEM wakeup did not reset final answer: %+v, %v", got, err)
	}

	// 4. Subsequent local user turn does not contaminate the completed turn.
	nextUser := `{"step_index":11,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","content":"<USER_REQUEST>\nnext local\n</USER_REQUEST>"}` + "\n"
	if err := os.WriteFile(path, []byte(full+nextUser), 0600); err != nil {
		t.Fatal(err)
	}
	if got, err := readAgentTurn("antigravity", path, cursor, "check status"); err != nil || !got.Ready || got.Text != "all checks passed" {
		t.Fatalf("next local turn contaminated result: %+v, %v", got, err)
	}

	// 5. Error, cancelled, empty DONE, and correlation failures fail explicitly.
	for _, bad := range []struct {
		name string
		data string
	}{
		{"error", userInput + `{"step_index":2,"source":"MODEL","type":"PLANNER_RESPONSE","status":"ERROR","content":"boom"}` + "\n"},
		{"cancelled", userInput + `{"step_index":2,"source":"MODEL","type":"PLANNER_RESPONSE","status":"CANCELLED","content":"stopped"}` + "\n"},
		{"empty done", userInput + `{"step_index":2,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","content":"   "}` + "\n"},
		{"local first", `{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","content":"<USER_REQUEST>\nlocal first\n</USER_REQUEST>"}` + "\n" + finalResp},
		{"interrupted by local input", userInput + planCall + nextUser},
		{"planner before user", planCall + userInput + finalResp},
	} {
		t.Run(bad.name, func(t *testing.T) {
			if err := os.WriteFile(path, []byte(bad.data), 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := readAgentTurn("antigravity", path, cursor, "check status"); err == nil {
				t.Fatalf("expected error for %s", bad.name)
			}
		})
	}
}
