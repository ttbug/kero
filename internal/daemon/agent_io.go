package daemon

import (
	"errors"
	"time"

	"kero/internal/proto"
)

// agentIO deliberately has its own method names: an older daemon must reject
// guarded input, rather than silently ignoring new fields on the ordinary send.
func (d *Daemon) agentIO(target proto.AgentTarget, input *proto.AgentInputParams) (any, error) {
	result, proc, data, err := d.prepareAgentIO(target, input)
	if err != nil || proc == nil {
		return result, err
	}
	// As with local input, a PTY write must not hold the daemon/pane locks:
	// a program may stop consuming input. Write only to the checked process,
	// so replacing the pane's PTY cannot redirect this request to a new shell.
	_, err = proc.Write(data)
	if err == nil && !input.Interrupt {
		// Match the existing CLI/review paste path: let the TUI consume the
		// paste before Enter, otherwise some agents treat Enter as pasted text.
		time.Sleep(120 * time.Millisecond)
		_, current, _, checkErr := d.prepareAgentIO(target, input)
		if checkErr != nil {
			return nil, checkErr
		}
		if current != proc {
			return nil, errors.New("binding expired: terminal restarted before submission")
		}
		_, err = proc.Write([]byte("\r"))
	}
	return err == nil, err
}

func (d *Daemon) prepareAgentIO(target proto.AgentTarget, input *proto.AgentInputParams) (any, *ptyProc, []byte, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	s := d.findSessionLocked(target.Session)
	if s == nil || s.id != target.Session || s.project != target.Project {
		return nil, nil, nil, errors.New("binding expired: session or project changed")
	}
	p := d.panes[target.Pane]
	if p == nil || p.sid != s.id {
		return nil, nil, nil, errors.New("binding expired: pane closed")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.matchesAgentTarget(target); err != nil {
		return nil, nil, nil, err
	}
	// Check the live foreground, not only the daemon's 400ms-old snapshot.
	_, _, agent, _, _ := p.foregroundProgramLocked()
	if agent != target.AgentSession.Agent {
		return nil, nil, nil, errors.New("binding expired: agent is no longer in the foreground")
	}
	if input == nil {
		return proto.ReadResult{Text: p.readTextLocked(false, 80)}, nil, nil, nil
	}
	data := "\x03"
	if !input.Interrupt {
		if p.info.Status != proto.Idle {
			return nil, nil, nil, errors.New("agent is busy or waiting for local interaction")
		}
		if err := proto.ValidateAgentText(input.Text); err != nil {
			return nil, nil, nil, err
		}
		data = "\x1b[200~" + input.Text + "\x1b[201~"
	} else if input.Text != "" {
		return nil, nil, nil, errors.New("interrupt takes no text")
	}
	return nil, p.proc, []byte(data), nil
}

func (p *pane) matchesAgentTarget(t proto.AgentTarget) error {
	if t.Project == "" || t.Session == "" || t.Pane == "" || t.Dir == "" || t.AgentSession.Agent == "" || t.AgentSession.ID == "" {
		return errors.New("a complete agent binding is required")
	}
	if p.closed || p.ended || p.proc == nil || p.term == nil || p.info.Status == proto.Exited ||
		p.info.Agent != t.AgentSession.Agent || p.info.WorkDir() != t.Dir ||
		p.info.AgentSession == nil || *p.info.AgentSession != t.AgentSession {
		return errors.New("binding expired: agent conversation or working directory changed")
	}
	return nil
}
