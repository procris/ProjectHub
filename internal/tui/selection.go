package tui

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/i18n"
	"github.com/procris/ProjectHub/internal/portfolio"
)

type selectionUI struct {
	selecting bool
	picks     []projectPick
}

type projectPick struct {
	id, title, hash string
	hints           []string
}

func (m *Model) selectProjects() {
	m.modal = nil
	m.selecting = true
}

func (m *Model) catalogRange(n int) (int, int) {
	size := m.capacity()
	row := min(m.row, n-1)
	start := max(0, min(m.top, row), row-size+1)
	return start, min(start+size, n)
}

func (m *Model) selectionKey(k string) (bool, tea.Cmd) {
	if k == "v" {
		m.selectProjects()
		return true, nil
	}
	if !m.selecting {
		return false, nil
	}
	switch k {
	case "esc":
		m.notice = f(i18n.T("Selection discarded: %d"), len(m.picks))
		m.selectionUI = selectionUI{}
	case "c":
		m.picks = nil
	case "space", " ":
		m.toggleProject(m.row)
	case "p", "a":
		ps := m.visible()
		start, end := 0, len(ps)
		if k == "p" {
			start, end = m.catalogRange(len(ps))
		}
		m.addProjects(ps[start:end])
	case "enter":
		if len(m.picks) == 0 {
			m.notice = i18n.T("Select projects with Space")
		} else {
			m.reviewProjects(0, nil)
		}
	default:
		return false, nil
	}
	return true, nil
}

func (m *Model) pickIndex(id string) int {
	return slices.IndexFunc(m.picks, func(p projectPick) bool { return p.id == id })
}

func (m *Model) toggleProject(row int) {
	if !m.selecting {
		return
	}
	ps := m.visible()
	if row < 0 || row >= len(ps) {
		return
	}
	m.row = row
	m.remember()
	if i := m.pickIndex(ps[row].ID); i >= 0 {
		m.picks = slices.Delete(m.picks, i, i+1)
	} else {
		m.addProjects(ps[row : row+1])
	}
}

func (m *Model) addProjects(ps []*domain.Project) {
	seen := make(map[string]bool, len(m.picks))
	for _, p := range m.picks {
		seen[p.id] = true
	}
	matches := make(map[string][]portfolio.Evidence)
	for _, r := range m.report().Results {
		matches[r.ID] = r.Matches
	}
	for _, p := range ps {
		if seen[p.ID] {
			continue
		}
		seen[p.ID] = true
		pick := projectPick{id: p.ID, title: p.Title, hash: p.Hash}
		for _, e := range matches[p.ID] {
			pick.hints = append(pick.hints, strings.TrimSpace(portfolio.Describe(e)+" "+e.Freshness))
		}
		m.picks = append(m.picks, pick)
	}
}

func (v *canvas) projectCheckbox(x, y, row int, id string) {
	box := "[ ]"
	if v.pickIndex(id) >= 0 {
		box = "[✓]"
		v.paint(y, x, 3, black, highlight, true)
	} else {
		v.paint(y, x, 3, accent, 0, true)
	}
	v.put(y, x, box)
	v.click(x, y, 3, 1, "checkbox", row, -1)
}

func (m *Model) hiddenPicks(ps []*domain.Project) map[string]bool {
	hidden := make(map[string]bool, len(m.picks))
	for _, p := range m.picks {
		hidden[p.id] = true
	}
	for _, p := range ps {
		delete(hidden, p.ID)
	}
	return hidden
}

func (v *canvas) selectionBar(ps []*domain.Project) {
	counts := f(i18n.T("Select projects · %d selected · %d hidden"), len(v.picks), len(v.hiddenPicks(ps)))
	clear := i18n.T("[C] Clear")
	v.put(7, 0, pair(counts, clear, v.w))
	v.action(7, clear, "c")
	v.help = i18n.T("Space Toggle   P Page   A All matching   Enter Review   Esc Cancel")
	if len(v.picks) > 1 {
		v.help += "   " + i18n.T("Ctrl+P Workspace commands")
	}
}

func (m *Model) projectBlocker(pick projectPick) string {
	var found *domain.Project
	for _, p := range m.C.Projects {
		if p.ID == pick.id {
			if found != nil {
				return i18n.T("Ambiguous ID")
			}
			found = p
		}
	}
	switch {
	case found == nil:
		return i18n.T("Missing")
	case found.Stage == "archived":
		return i18n.T("Archived")
	case found.Invalid || pick.id == "":
		return i18n.T("Unavailable")
	case found.Hash != pick.hash || found.Title != pick.title:
		return i18n.T("Stale · select again")
	}
	return ""
}

func (m *Model) reviewProjects(row int, acknowledged map[string]bool) {
	m.reviewSelection(row, acknowledged, false)
}

func (m *Model) reviewSelection(row int, acknowledged map[string]bool, commands bool) {
	if len(m.picks) == 0 {
		m.modal = nil
		return
	}
	if acknowledged == nil {
		acknowledged = make(map[string]bool)
	}
	hidden := m.hiddenPicks(m.visible())
	lines := make([]string, len(m.picks))
	for i, p := range m.picks {
		status := m.projectBlocker(p)
		if hidden[p.id] {
			check := "[ ]"
			if acknowledged[p.id] {
				check = "[✓]"
			}
			status += " " + check + " " + i18n.T("Hidden")
		}
		if status != "" {
			status = strings.TrimSpace(status) + " · "
		}
		lines[i] = f("%d. %s%s · %s", i+1, status, p.id, p.title)
	}
	m.menu(i18n.T("Review projects"), lines, func(i int) tea.Cmd {
		p := m.picks[i]
		parent := m.modal
		m.details(i18n.T("Project"), append([]string{lines[i]}, p.hints...)...)
		m.modal.prev = parent
		return nil
	})
	d := m.modal
	d.idx = min(row, len(lines)-1)
	d.describe = func(i int) string {
		return strings.Join(m.picks[i].hints, "\n")
	}
	d.hint = i18n.T("Space Review hidden · - Up · + Down · D Remove · Ctrl+S Continue")
	d.actions["space"] = func() tea.Cmd {
		id := m.picks[d.idx].id
		if hidden[id] {
			acknowledged[id] = !acknowledged[id]
			m.reviewSelection(d.idx, acknowledged, commands)
		}
		return nil
	}
	d.actions[" "] = d.actions["space"]
	for key, step := range map[string]int{"-": -1, "+": 1} {
		d.actions[key] = func() tea.Cmd {
			i, j := d.idx, d.idx+step
			if j >= 0 && j < len(m.picks) {
				m.picks[i], m.picks[j] = m.picks[j], m.picks[i]
				m.reviewSelection(j, nil, commands)
			}
			return nil
		}
	}
	d.actions["d"] = func() tea.Cmd {
		m.picks = slices.Delete(m.picks, d.idx, d.idx+1)
		m.reviewSelection(d.idx, nil, commands)
		return nil
	}
	d.actions["ctrl+s"] = func() tea.Cmd {
		ids, blocked := m.freezeProjects(acknowledged)
		if blocked >= 0 {
			m.reviewSelection(blocked, acknowledged, commands)
			m.modal.err = i18n.T("Review hidden projects or remove blocked targets")
			return nil
		}
		if commands {
			m.workspacePalette(ids)
		} else {
			m.batchActions(ids)
		}
		return nil
	}
}

func (m *Model) freezeProjects(acknowledged map[string]bool) ([]string, int) {
	hidden := m.hiddenPicks(m.visible())
	ids := make([]string, len(m.picks))
	for i, p := range m.picks {
		if m.projectBlocker(p) != "" || hidden[p.id] && !acknowledged[p.id] {
			return nil, i
		}
		ids[i] = p.id
	}
	return ids, -1
}
