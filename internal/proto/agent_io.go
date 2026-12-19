package proto

// AgentTarget pins a remote chat to one live conversation, independently of
// the desktop's focus. All fields are required by the guarded agent RPCs.
type AgentTarget struct {
	Project      string       `json:"project"`
	Session      string       `json:"session"`
	Pane         string       `json:"pane"`
	Dir          string       `json:"dir"`
	AgentSession AgentSession `json:"agentSession"`
}

type AgentInputParams struct {
	Target    AgentTarget `json:"target"`
	Text      string      `json:"text,omitempty"`
	Interrupt bool        `json:"interrupt,omitempty"`
}

// AgentTurnCursor marks the transcript boundary before remote input. It never
// contains message text or an arbitrary filesystem path.
type AgentTurnCursor struct {
	Available bool   `json:"available"`
	Offset    int64  `json:"offset"`
	Anchor    string `json:"anchor"`
}

type AgentTurnParams struct {
	Target AgentTarget     `json:"target"`
	Cursor AgentTurnCursor `json:"cursor"`
	Prompt string          `json:"prompt"`
}

type AgentTurnResult struct {
	Ready bool   `json:"ready"`
	Text  string `json:"text,omitempty"`
}
