package daemon

import (
	"slices"

	"kero/internal/proto"
	"kero/internal/settings"
)

// promoteProjectLocked moves project id to index 0 of d.projects; d.mu is held.
func (d *Daemon) promoteProjectLocked(id string) bool {
	if id == "" || len(d.projects) < 2 {
		return false
	}
	i := slices.IndexFunc(d.projects, func(pr proto.Project) bool { return pr.ID == id })
	if i <= 0 {
		return false
	}
	pr := d.projects[i]
	copy(d.projects[1:i+1], d.projects[0:i])
	d.projects[0] = pr
	return true
}

// promoteSessionProject promotes the project of session sid to the top of
// d.projects when PromoteActiveProject is enabled.
func (d *Daemon) promoteSessionProject(sid string) bool {
	d.mu.Lock()
	s := d.sessionByIDLocked(sid)
	if s == nil || s.project == "" || len(d.projects) < 2 || d.projects[0].ID == s.project {
		d.mu.Unlock()
		return false
	}
	d.mu.Unlock()

	if !settings.Load().PromoteActiveProject {
		return false
	}

	d.mu.Lock()
	s = d.sessionByIDLocked(sid)
	moved := false
	if s != nil && s.project != "" {
		moved = d.promoteProjectLocked(s.project)
	}
	d.mu.Unlock()
	if moved {
		d.changed()
	}
	return moved
}

// isUserActionInput reports whether p contains at least one user typing,
// navigation, or paste action, filtering out terminal protocol responses,
// focus reports, and mouse tracking reports.
func isUserActionInput(p []byte) bool {
	if len(p) == 0 {
		return false
	}
	for i := 0; i < len(p); {
		if p[i] != 0x1b {
			return true
		}
		if i+1 == len(p) {
			return true
		}
		switch p[i+1] {
		case '[':
			if i+2 < len(p) && p[i+2] == 'M' {
				i = min(len(p), i+6)
				continue
			}
			j := i + 2
			for j < len(p) && p[j] >= 0x20 && p[j] <= 0x3f {
				j++
			}
			if j >= len(p) || p[j] < 0x40 || p[j] > 0x7e {
				return true
			}
			params := p[i+2 : j]
			final := p[j]
			if isNonUserCSI(params, final) {
				i = j + 1
				continue
			}
			return true
		case ']':
			end := findStringTerminator(p, i+2, true)
			if end < 0 {
				return false
			}
			i = end
		case 'P', '_':
			end := findStringTerminator(p, i+2, false)
			if end < 0 {
				return false
			}
			i = end
		default:
			return true
		}
	}
	return false
}

func isNonUserCSI(params []byte, final byte) bool {
	switch final {
	case 'I', 'O':
		return len(params) == 0
	case 'M', 'm':
		if len(params) > 1 && params[0] == '<' && allDigitsSemi(params[1:]) {
			return true
		}
		return final == 'M' && len(params) > 0 && allDigitsSemi(params) && countSemi(params) >= 2
	case 'c':
		return len(params) > 0 && (params[0] == '?' || params[0] == '>') && allDigitsSemi(params[1:])
	case 'n':
		return isOptQDigitsSemi(params)
	case 'R':
		return isOptQDigitsSemi(params) && countSemi(params) >= 1
	case 'y':
		return len(params) > 1 && params[len(params)-1] == '$' && isOptQDigitsSemi(params[:len(params)-1])
	case 'u':
		return len(params) > 0 && params[0] == '?' && allDigitsSemi(params[1:])
	case 't':
		return len(params) > 0 && allDigitsSemi(params)
	default:
		return false
	}
}

func findStringTerminator(p []byte, start int, allowBEL bool) int {
	for j := start; j < len(p); j++ {
		if allowBEL && p[j] == 0x07 {
			return j + 1
		}
		if p[j] == 0x9c {
			return j + 1
		}
		if p[j] == 0x1b && j+1 < len(p) && p[j+1] == '\\' {
			return j + 2
		}
	}
	return -1
}

func allDigitsSemi(b []byte) bool {
	if len(b) == 0 {
		return false
	}
	for _, c := range b {
		if (c < '0' || c > '9') && c != ';' {
			return false
		}
	}
	return true
}

func isOptQDigitsSemi(b []byte) bool {
	if len(b) > 0 && b[0] == '?' {
		b = b[1:]
	}
	return allDigitsSemi(b)
}

func countSemi(b []byte) int {
	n := 0
	for _, c := range b {
		if c == ';' {
			n++
		}
	}
	return n
}
