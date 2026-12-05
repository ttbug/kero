package daemon

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"time"

	"kero/internal/proto"
)

// A bounded incremental reader: even a large transcript cannot stall PTY input.
// Only tickLoop owns this state; published usage values are immutable copies.
type contextReader struct {
	session proto.AgentSession
	path    string
	file    os.FileInfo
	offset  int64
	pending []byte
	skip    bool
	next    time.Time
	usage   *proto.ContextUsage
	episode uint64
}

func (p *pane) pollContext(now time.Time) bool {
	p.mu.Lock()
	as := proto.AgentSession{}
	if !p.closed && p.info.Status != proto.Exited && p.info.AgentSession != nil && p.info.Agent == p.info.AgentSession.Agent {
		as = *p.info.AgentSession
	}
	if p.info.ContextUsage != nil && (p.info.ContextUsage.Agent != as.Agent || p.info.ContextUsage.Session != as.ID) {
		p.setContextLocked(as, nil)
		p.mu.Unlock()
		p.context = contextReader{}
		return true
	}
	p.mu.Unlock()
	if as.Agent != "codex" || as.ID == "" {
		return false
	}
	r := &p.context
	if r.session != as {
		*r = contextReader{session: as}
	}
	if now.Before(r.next) {
		return false
	}
	r.next = now.Add(2 * time.Second)
	if r.path == "" {
		r.path = transcriptPath(as.Agent, as.ID)
	}
	if r.path == "" {
		return false
	}
	episode := r.episode
	u := r.read()
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed || p.info.AgentSession == nil || *p.info.AgentSession != as || p.info.Agent != as.Agent {
		return false
	}
	if r.episode != episode && p.info.ContextUsage.High() && u.High() {
		p.contextEpisode++
	}
	return p.setContextLocked(as, u)
}

func (p *pane) setContextLocked(as proto.AgentSession, u *proto.ContextUsage) bool {
	old := p.info.ContextUsage
	if old != nil && (old.Agent != as.Agent || old.Session != as.ID || old.High() && !u.High()) {
		p.contextEpisode++
	}
	if u == nil {
		p.info.ContextUsage = nil
		return old != nil
	}
	v := *u
	v.Agent, v.Session = as.Agent, as.ID
	v.Episode = p.contextEpisode
	if old != nil && *old == v {
		return false
	}
	p.info.ContextUsage = &v
	return true
}

func (r *contextReader) read() *proto.ContextUsage {
	f, err := os.Open(r.path)
	if err != nil {
		r.path = ""
		return nil
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil
	}
	if r.file == nil || !os.SameFile(r.file, st) || st.Size() < r.offset {
		r.offset, r.pending, r.skip, r.usage = 0, nil, false, nil
	}
	r.file = st
	if _, err := f.Seek(r.offset, io.SeekStart); err != nil {
		return nil
	}
	data, err := io.ReadAll(io.LimitReader(f, 2<<20))
	if err != nil {
		return nil
	}
	r.offset += int64(len(data))
	for len(data) > 0 {
		i := bytes.IndexByte(data, '\n')
		part := data
		if i >= 0 {
			part = data[:i]
		}
		if len(r.pending)+len(part) > 1<<20 {
			r.skip = true
			r.pending = nil
		}
		if !r.skip {
			r.pending = append(r.pending, part...)
		}
		if i < 0 {
			break
		}
		if !r.skip {
			r.consume(r.pending)
		}
		r.pending, r.skip = nil, false
		data = data[i+1:]
	}
	// Do not publish an old high-water mark while catching up to the tail.
	if r.offset < st.Size() {
		return nil
	}
	return r.usage
}

func (r *contextReader) consume(line []byte) {
	var event struct {
		Type    string `json:"type"`
		Payload struct {
			Type string `json:"type"`
			Info *struct {
				Last *struct {
					Total int64 `json:"total_tokens"`
				} `json:"last_token_usage"`
				Limit int64 `json:"model_context_window"`
			} `json:"info"`
		} `json:"payload"`
	}
	if json.Unmarshal(line, &event) != nil {
		return
	}
	if event.Type == "compacted" || event.Type == "event_msg" && event.Payload.Type == "context_compacted" {
		r.setUsage(nil)
		return
	}
	if event.Type != "event_msg" || event.Payload.Type != "token_count" || event.Payload.Info == nil {
		return
	}
	i := event.Payload.Info
	if i.Last == nil || i.Last.Total < 0 || i.Limit <= 0 {
		r.setUsage(nil)
		return
	}
	r.setUsage(&proto.ContextUsage{Used: i.Last.Total, Limit: i.Limit})
}

func (r *contextReader) setUsage(u *proto.ContextUsage) {
	if r.usage.High() && !u.High() {
		r.episode++
	}
	r.usage = u
}
