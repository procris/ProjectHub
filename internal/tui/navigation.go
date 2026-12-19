package tui

import (
	tea "charm.land/bubbletea/v2"
	. "github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/i18n"
	"slices"
	"strings"
)

func (m *Model) mouse(x, y int) tea.Cmd {
	if m.modal != nil && m.modal.wait {
		return nil
	}
	for i := len(m.hits) - 1; i >= 0; i-- {
		h := m.hits[i]
		if x < h.x || x >= h.x+h.w || y < h.y || y >= h.y+h.h {
			continue
		}
		if m.modal != nil {
			if h.key == "back" || h.key == "forward" {
				m.modal.idx = h.row
				return nil
			}
			if h.key == "field" {
				m.modal.focus(h.row)
				if len(m.modal.fields[h.row].options) > 0 {
					return m.dialogKey("enter", nil)
				}
				return nil
			}
			if h.key == "option" {
				m.modal.idx = h.row
				if m.modal.picker {
					return m.dialogKey("enter", nil)
				}
				return nil
			}
			return m.input(h.key, nil)
		}
		switch h.key {
		case "checkbox":
			m.toggleProject(h.row)
			return nil
		case "heading", "header-action":
			m.focusBlock(h.block)
			if h.key == "header-action" {
				return m.input(overviewBlocks[h.block-1].key, nil)
			}
			return nil
		case "select":
			m.row = h.row
			return nil
		case "open":
			m.row = h.row
			return m.input("enter", nil)
		case "banner":
			m.block = 0
			m.row = 0
			return m.input("enter", nil)
		case "block":
			m.block = h.block
			m.row = h.row
			return m.input("enter", nil)
		case "objects":
			m.focusBlock(h.block)
			m.objects(m.C.Find(m.project), h.block)
			return nil
		case "source":
			m.source = historyOrder[h.row]
			m.row = 0
			return nil
		}
		return m.input(h.key, nil)
	}
	return nil
}
func (m *Model) input(k string, msg tea.Msg) tea.Cmd {
	if m.job != nil && m.modal == m.job.screen {
		if k == "esc" || k == "ctrl+c" {
			m.cancelCommand()
		}
		return nil
	}
	if m.cancelRun != nil {
		if k == "esc" || k == "ctrl+c" {
			m.cancelRun()
		}
		return nil
	}
	if m.modal != nil {
		return m.dialogKey(k, msg)
	}
	if m.W < 80 || m.H < 24 {
		if k == "q" {
			return m.builtin("quit", nil)
		}
		return nil
	}
	m.notice = ""
	p := m.C.Find(m.project)
	if p == nil {
		if k == "ctrl+e" {
			if rows := m.visible(); m.row >= 0 && m.row < len(rows) {
				p = rows[m.row]
			}
			m.openActionInput(p)
			return nil
		}
		if handled, cmd := m.selectionKey(k); handled {
			return cmd
		}
		switch k {
		case "shift+w":
			return m.builtin("open workspace tasks", nil)
		case "v":
			m.selectProjects()
			return nil
		}
	}
	if p != nil && m.page == "1" {
		if m.chord {
			m.chord = false
			d := k
			if len(d) == 1 && d[0] >= '1' && int(d[0]-'0') <= len(overviewBlocks) {
				m.focusBlock(int(d[0] - '0'))
			}
			return nil
		}
		if k == "g" {
			m.chord = true
			return m.notify(i18n.T("1–5 Focus block · Esc Cancel"))
		}
	}
	if k == "ctrl+p" || k == ":" {
		if p == nil && len(m.picks) > 1 {
			ids, blocked := m.freezeProjects(nil)
			if blocked >= 0 {
				m.reviewSelection(blocked, nil, true)
				m.modal.err = i18n.T("Review hidden projects or remove blocked targets")
			} else {
				m.workspacePalette(ids)
			}
			return nil
		}
		if p == nil {
			if a := m.visible(); m.row < len(a) {
				p = a[m.row]
			}
		}
		if p != nil {
			m.palette(p, m.commandTask(p))
		}
		return nil
	}
	if k == "i" && (p == nil || m.page == "1") {
		m.inbox("")
		return nil
	}
	switch k {
	case "4":
		if p != nil && m.page != "4" {
			return m.builtin("open agent", p)
		}
		return nil
	case "s":
		return m.builtin("open settings", p)
	case "t":
		return m.builtin("cycle theme", p)
	case "ctrl+r":
		return m.builtin("refresh catalog", p)
	case "?":
		return m.builtin("open help", p)
	case "!":
		return m.builtin("open attention", p)
	case "esc":
		if n := len(m.stack); n > 0 {
			m.position = m.stack[n-1]
			m.stack = m.stack[:n-1]
			m.restore()
		} else {
			m.query = ""
			m.filter = ""
			m.row = 0
			m.top = 0
		}
		return nil
	case "0":
		if p != nil {
			m.home()
			m.restore()
		}
		return nil
	case "6":
		if p != nil && m.page != "6" {
			m.commandScope = m.commandTask(p)
			m.loadCommands(p)
			m.goPage(p, k, 0)
		}
		return nil
	case "1", "2", "3", "5", "7":
		if p != nil && k != m.page {
			m.goPage(p, k, 0)
		}
		return nil
	}
	if p != nil && m.page == "4" {
		return m.agentKey(p, k)
	}
	if p != nil && m.page == "1" && (k == "tab" || k == "shift+tab") {
		low := 0
		if len(p.Reasons) == 0 {
			low = 1
		}
		step := 1
		if k == "shift+tab" {
			step = -1
		}
		n := len(overviewBlocks) + 1 - low
		next := low + (m.block-low+step+n)%n
		if next == 0 {
			m.block, m.row = 0, 0
		} else {
			m.focusBlock(next)
		}
		return nil
	}
	if m.page == "3" && p != nil {
		if k == "k" {
			m.remember()
			m.board = !m.board
			if m.boards == nil {
				m.boards = map[string]bool{}
			}
			m.boards[p.ID] = m.board
			if m.boardFilter == "" {
				m.boardFilter = "all"
			}
			if !m.board && m.taskFilter == "" && m.selected != "" && !slices.Contains(m.ids(), m.selected) {
				m.taskFilter = "all"
			}
			m.restore()
			return nil
		}
		if m.board && (k == "left" || k == "right" || k == "shift+left" || k == "shift+right") {
			step := 1
			if strings.HasSuffix(k, "left") {
				step = -1
			}
			next := m.column + step
			if strings.HasPrefix(k, "shift+") {
				if a := m.taskRows(p); m.row < len(a) && next >= 0 && next < len(Columns) {
					t := a[m.row]
					t.Status = Columns[next]
					t.Updated = m.stamp()
					m.details(i18n.T("Status"), t.Title)
					return m.writeTask(t, 0)
				}
				return nil
			}
			if next >= 0 && next < len(Columns) && m.inBoard(Columns[next]) {
				m.column = next
				m.row = 0
				m.remember()
			}
			return nil
		}
	}
	if m.page == "7" && (k == "left" || k == "right") {
		d := 1
		if k == "left" {
			d = -1
		}
		n := len(sources())
		m.source = historyOrder[(slices.Index(historyOrder, m.source)+d+n)%n]
		m.row = 0
		return nil
	}
	n := len(m.ids())
	size := 5
	if p == nil {
		size = m.capacity()
	}
	switch k {
	case "up":
		if m.row > 0 {
			m.row--
		}
	case "down":
		if m.row+1 < n {
			m.row++
		}
	case "left", "right":
		return nil
	case "home":
		m.row = 0
	case "end":
		m.row = max(0, n-1)
	case "pgup":
		m.row = max(0, m.row-size)
	case "pgdown":
		m.row = max(0, min(n-1, m.row+size))
	default:
		if p == nil {
			return m.catalogKey(k)
		}
		return m.projectKey(p, k)
	}
	m.remember()
	m.restore()
	return nil
}
