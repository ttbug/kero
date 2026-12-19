package daemon

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"kero/internal/proto"
)

const maxAgentTurnBytes = 8 << 20

func structuredTurnAgent(agent string) bool {
	return agent == "codex" || agent == "claude" || agent == "antigravity"
}

func turnTranscriptPath(agent, id string) string {
	if agent == "antigravity" && id != "" && agentSessionRe.MatchString(id) {
		if path, _, err := findTranscript(id, filepath.Join(proto.Home(), ".gemini", "antigravity-cli", "brain", id, ".system_generated", "logs", "transcript_full.jsonl")); err == nil {
			return path
		}
	}
	return transcriptPath(agent, id)
}

func isCodexSystemUserItem(text string) bool {
	for _, prefix := range []string{
		"<environment_context>",
		"<permissions instructions>",
		"<collaboration_mode>",
		"<INSTRUCTIONS>",
		"<user_instructions>",
		"# AGENTS.md instructions",
		"<turn_aborted>",
	} {
		if strings.HasPrefix(text, prefix) {
			return true
		}
	}
	return false
}

func hasClaudeToolResult(raw json.RawMessage) bool {
	var parts []struct {
		Type string `json:"type"`
	}
	if json.Unmarshal(raw, &parts) != nil {
		return false
	}
	for _, part := range parts {
		if part.Type == "tool_result" {
			return true
		}
	}
	return false
}

func extractAntigravityUserPrompt(raw string) string {
	const openTag, closeTag = "<USER_REQUEST>", "</USER_REQUEST>"
	if start := strings.Index(raw, openTag); start >= 0 {
		rest := raw[start+len(openTag):]
		if end := strings.LastIndex(rest, closeTag); end >= 0 {
			return strings.TrimSpace(rest[:end])
		}
	}
	return strings.TrimSpace(raw)
}

// Transcript I/O runs outside daemon/pane locks. Recheck the binding after it.
func (d *Daemon) agentTurn(target proto.AgentTarget, params *proto.AgentTurnParams) (any, error) {
	if _, _, _, err := d.prepareAgentIO(target, nil); err != nil {
		return nil, err
	}
	path := turnTranscriptPath(target.AgentSession.Agent, target.AgentSession.ID)
	var result any
	var err error
	if params == nil {
		result = proto.AgentTurnCursor{}
		if structuredTurnAgent(target.AgentSession.Agent) && agentSessionRe.MatchString(target.AgentSession.ID) {
			// Missing/unsupported records do not prevent sending a prompt. A valid
			// brand-new session may not have created its transcript file yet.
			if path == "" {
				result = proto.AgentTurnCursor{Available: true}
			} else if cursor, e := checkpointAgentTurn(path); e == nil {
				result = cursor
			}
		}
	} else {
		if err = proto.ValidateAgentText(params.Prompt); err != nil {
			return nil, err
		}
		result, err = readAgentTurn(target.AgentSession.Agent, path, params.Cursor, params.Prompt)
	}
	if err != nil {
		return nil, err
	}
	if _, _, _, err = d.prepareAgentIO(target, nil); err != nil {
		return nil, err
	}
	return result, nil
}

func turnAnchor(f *os.File, offset int64) (string, error) {
	start := max(int64(0), offset-4096)
	b := make([]byte, offset-start)
	if _, err := f.ReadAt(b, start); err != nil {
		return "", err
	}
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:]), nil
}

func checkpointAgentTurn(path string) (proto.AgentTurnCursor, error) {
	if path == "" {
		return proto.AgentTurnCursor{Available: true}, nil
	}
	f, err := os.Open(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return proto.AgentTurnCursor{Available: true}, nil
		}
		return proto.AgentTurnCursor{}, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return proto.AgentTurnCursor{}, err
	}
	if !st.Mode().IsRegular() {
		return proto.AgentTurnCursor{}, errors.New("transcript not ready")
	}
	if st.Size() == 0 {
		return proto.AgentTurnCursor{Available: true}, nil
	}
	var last [1]byte
	if _, err := f.ReadAt(last[:], st.Size()-1); err != nil || last[0] != '\n' {
		return proto.AgentTurnCursor{}, errors.New("incomplete transcript boundary")
	}
	anchor, err := turnAnchor(f, st.Size())
	return proto.AgentTurnCursor{Available: err == nil, Offset: st.Size(), Anchor: anchor}, err
}

func readAgentTurn(agent, path string, cursor proto.AgentTurnCursor, prompt string) (proto.AgentTurnResult, error) {
	var empty proto.AgentTurnResult
	if !cursor.Available || cursor.Offset < 0 || (cursor.Offset > 0 && cursor.Anchor == "") || (cursor.Offset == 0 && cursor.Anchor != "") {
		return empty, errors.New("no reliable transcript boundary")
	}
	if path == "" {
		if cursor.Offset == 0 {
			return empty, nil
		}
		return empty, errors.New("transcript unavailable")
	}
	f, err := os.Open(path)
	if err != nil {
		if cursor.Offset == 0 && errors.Is(err, os.ErrNotExist) {
			return empty, nil
		}
		return empty, errors.New("transcript unavailable")
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return empty, errors.New("transcript unreadable")
	}
	if !st.Mode().IsRegular() || st.Size() < cursor.Offset || st.Size()-cursor.Offset > maxAgentTurnBytes {
		return empty, errors.New("transcript truncated or turn exceeds read limit")
	}
	if cursor.Offset > 0 {
		anchor, err := turnAnchor(f, cursor.Offset)
		if err != nil || anchor != cursor.Anchor {
			return empty, errors.New("transcript boundary changed")
		}
	} else if st.Size() == 0 {
		return empty, nil
	}
	data, err := io.ReadAll(io.NewSectionReader(f, cursor.Offset, st.Size()-cursor.Offset))
	if err != nil {
		return empty, errors.New("transcript unreadable")
	}
	// A writer may still be appending the last JSON record.
	data = data[:bytes.LastIndexByte(data, '\n')+1]
	return parseAgentTurn(agent, data, strings.TrimSpace(prompt))
}

func parseAgentTurn(agent string, data []byte, prompt string) (proto.AgentTurnResult, error) {
	var empty proto.AgentTurnResult
	var turnID, answer string
	matched, eventUser, responseUser := false, false, false
	var claudeNodes map[string]bool
	var claudeMsgTexts map[string][]string
	var claudeFinalID string
	var claudeFinal, claudeEnded bool
	var agyAnswer string
	var agyFinal bool
	var agyErr error
	claudeAnswer := func() string {
		return strings.TrimSpace(strings.Join(claudeMsgTexts[claudeFinalID], "\n"))
	}
	ambiguous := errors.New("turn cannot be reliably correlated with remote input")
	for _, line := range bytes.Split(data, []byte{'\n'}) {
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		var e struct {
			Type      string          `json:"type"`
			Subtype   string          `json:"subtype"`
			Source    string          `json:"source"`
			Status    string          `json:"status"`
			UUID      string          `json:"uuid"`
			Parent    string          `json:"parentUuid"`
			Sidechain bool            `json:"isSidechain"`
			IsMeta    bool            `json:"isMeta"`
			APIError  bool            `json:"isApiErrorMessage"`
			Content   json.RawMessage `json:"content"`
			ToolCalls json.RawMessage `json:"tool_calls"`
			Payload   struct {
				Type    string          `json:"type"`
				TurnID  string          `json:"turn_id"`
				Role    string          `json:"role"`
				Phase   string          `json:"phase"`
				Message string          `json:"message"`
				Last    string          `json:"last_agent_message"`
				Error   json.RawMessage `json:"error"`
				Content json.RawMessage `json:"content"`
			} `json:"payload"`
			Message struct {
				ID      string          `json:"id"`
				Content json.RawMessage `json:"content"`
				Stop    string          `json:"stop_reason"`
			} `json:"message"`
		}
		if json.Unmarshal(line, &e) != nil {
			return empty, errors.New("malformed transcript record")
		}
		switch agent {
		case "codex":
			p := e.Payload
			if e.Type == "event_msg" {
				switch p.Type {
				case "task_started", "turn_started":
					if turnID != "" || p.TurnID == "" {
						return empty, ambiguous
					}
					turnID = p.TurnID
				case "user_message":
					if turnID == "" || eventUser || strings.TrimSpace(p.Message) != prompt {
						return empty, ambiguous
					}
					eventUser, matched = true, true
				case "task_complete", "turn_complete":
					if turnID == "" {
						continue
					} // a late flush of the preceding turn
					if p.TurnID != turnID || !matched {
						return empty, ambiguous
					}
					if len(p.Error) > 0 && string(p.Error) != "null" {
						return empty, errors.New("agent turn failed")
					}
					if p.Last != "" {
						answer = p.Last
					}
					if strings.TrimSpace(answer) == "" {
						return empty, errors.New("turn completed without a final answer")
					}
					return proto.AgentTurnResult{Ready: true, Text: strings.TrimSpace(answer)}, nil
				case "turn_aborted":
					if turnID != "" {
						return empty, errors.New("agent turn interrupted")
					}
				}
			} else if e.Type == "response_item" {
				if p.Role == "user" {
					text := strings.TrimSpace(extractJSONTextContent(p.Content))
					if isCodexSystemUserItem(text) {
						continue
					}
					if turnID == "" || responseUser || text != prompt {
						return empty, ambiguous
					}
					responseUser, matched = true, true
				} else if turnID != "" && matched && p.Role == "assistant" && p.Phase == "final_answer" {
					answer = extractJSONTextContent(p.Content)
				}
			}
		case "claude":
			if e.Sidechain {
				continue
			}
			if e.Type != "user" && e.Type != "assistant" {
				if matched && e.UUID != "" && claudeNodes[e.Parent] {
					claudeNodes[e.UUID] = true
					if e.Type == "system" && e.Subtype == "turn_duration" {
						claudeEnded = true
					}
				}
				continue
			}
			text := strings.TrimSpace(extractJSONTextContent(e.Message.Content))
			isToolResult := e.Type == "user" && hasClaudeToolResult(e.Message.Content)
			if e.Type == "user" && !e.IsMeta && !isToolResult && text != "" {
				if matched {
					if claudeFinal {
						if ans := claudeAnswer(); ans != "" {
							return proto.AgentTurnResult{Ready: true, Text: ans}, nil
						}
						return empty, errors.New("turn completed without text")
					}
					return empty, ambiguous
				}
				if text != prompt || e.UUID == "" {
					return empty, ambiguous
				}
				matched = true
				claudeNodes = map[string]bool{e.UUID: true}
				claudeMsgTexts = map[string][]string{}
				continue
			}
			if !matched {
				return empty, ambiguous
			}
			if e.UUID == "" || !claudeNodes[e.Parent] {
				return empty, ambiguous
			}
			claudeNodes[e.UUID] = true
			if e.APIError {
				return empty, errors.New("agent returned an API error")
			}
			if e.Type == "user" {
				claudeFinal, claudeFinalID = false, ""
				continue
			}
			msgKey := e.Message.ID
			if msgKey == "" {
				msgKey = e.UUID
			}
			if text != "" {
				claudeMsgTexts[msgKey] = append(claudeMsgTexts[msgKey], text)
			}
			if e.Message.Stop == "end_turn" || e.Message.Stop == "stop_sequence" || e.Message.Stop == "max_tokens" {
				claudeFinal, claudeFinalID = true, msgKey
			} else if e.Message.Stop == "tool_use" {
				claudeFinal, claudeFinalID = false, ""
			}
		case "antigravity":
			switch e.Type {
			case "USER_INPUT":
				text := extractAntigravityUserPrompt(extractJSONTextContent(e.Content))
				if matched {
					if agyErr != nil {
						return empty, agyErr
					}
					if agyFinal {
						if agyAnswer != "" {
							return proto.AgentTurnResult{Ready: true, Text: agyAnswer}, nil
						}
						return empty, errors.New("turn completed without text")
					}
					return empty, ambiguous
				}
				if text == "" || text != prompt {
					return empty, ambiguous
				}
				matched = true
			case "PLANNER_RESPONSE":
				if !matched {
					return empty, ambiguous
				}
				var calls []json.RawMessage
				hasToolCalls := len(bytes.TrimSpace(e.ToolCalls)) > 0 && json.Unmarshal(e.ToolCalls, &calls) == nil && len(calls) > 0
				switch e.Status {
				case "ERROR", "FAILED":
					agyErr = errors.New("agent turn failed")
					agyFinal, agyAnswer = false, ""
				case "CANCELLED", "CANCELED", "ABORTED":
					agyErr = errors.New("agent turn interrupted")
					agyFinal, agyAnswer = false, ""
				case "DONE":
					agyErr = nil
					if hasToolCalls {
						agyFinal, agyAnswer = false, ""
					} else {
						agyFinal = true
						agyAnswer = strings.TrimSpace(extractJSONTextContent(e.Content))
					}
				default:
					agyFinal, agyAnswer = false, ""
				}
			case "SYSTEM_MESSAGE":
				if matched && agyFinal && e.Source != "SYSTEM_SDK" {
					agyFinal, agyAnswer = false, ""
				}
			}
		default:
			return empty, errors.New("structured turn output unsupported for this agent")
		}
	}
	if agent == "claude" && claudeFinal {
		if ans := claudeAnswer(); ans != "" {
			return proto.AgentTurnResult{Ready: true, Text: ans}, nil
		}
		if claudeEnded {
			return empty, errors.New("turn completed without text")
		}
		return empty, nil
	}
	if agent == "antigravity" {
		if agyErr != nil {
			return empty, agyErr
		}
		if agyFinal {
			if agyAnswer != "" {
				return proto.AgentTurnResult{Ready: true, Text: agyAnswer}, nil
			}
			return empty, errors.New("turn completed without text")
		}
	}
	return empty, nil
}
