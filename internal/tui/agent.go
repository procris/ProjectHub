package tui

import (
	tea "charm.land/bubbletea/v2"
	"github.com/atotto/clipboard"
	"github.com/procris/ProjectHub/internal/application"
	. "github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/i18n"
	"os/exec"
	"slices"
	"strings"
)

func (m *Model) handoff(p *Project, t *Task) {
	if t == nil && m.page == "3" {
		if rows := m.taskRows(p); m.row < len(rows) {
			t = &rows[m.row]
		}
	}
	if t == nil {
		m.pickAgentTask(p)
		return
	}
	m.goPage(p, "4", 0)
	m.draft = application.NewDraft(p, *t, m.app.Home)
	m.agentRow = 0
}
func agentHelp() string {
	return i18n.T("E Edit    G Regenerate    P Preview    C Copy    Esc Back") + "   " + i18n.T("L Launch") + "   " + i18n.T("B Background")
}
func modeName(mode string) string {
	return i18n.T(map[string]string{"copy": "Copy only", "interactive": "Interactive", "run": "Foreground command"}[mode])
}
func (m *Model) agentDir(p *Project) string {
	if r := p.Repo(m.draft.Repo); r != nil && !r.Inactive {
		return r.Dir
	}
	return ""
}
func (m *Model) agentLines(p *Project) []string {
	d := m.draft
	repo := i18n.T("Choose repository")
	if r := p.Repo(d.Repo); r != nil && !r.Inactive {
		repo = r.Title + " · " + r.Branch + " · " + r.Dir
	}
	template := d.Templates[d.Template].Name
	if d.Template < 3 {
		template = i18n.T(template)
	}
	lines := []string{d.Task.Title, repo, modeName(d.Mode), template, i18n.T("Template language") + ": " + d.Language.Name}
	for _, r := range p.Docs() {
		box := "[ ] "
		if d.Selected[r.ID] != "" {
			box = "[x] "
		}
		if slices.Contains(d.Task.Resources, r.ID) {
			box += "★ "
		}
		lines = append(lines, box+r.Title)
	}
	return lines
}
func (v *canvas) agentPage(p *Project) {
	d := v.draft
	options := v.agentLines(p)
	h := v.H - 14
	w := v.w
	wide := v.W >= 120
	if wide {
		w = v.w/2 - 1
	} else {
		h /= 2
	}
	lines := make([]string, h)
	start := window(v.agentRow, len(options), h)
	for i := start; i < min(start+h, len(options)); i++ {
		lines[i-start] = mark(i == v.agentRow) + options[i]
		if i == v.agentRow {
			v.focus(8+i-start, 2, w-4)
		} else if i >= 5 && strings.HasPrefix(options[i], "[x] ") {
			v.paint(8+i-start, 4, 3, black, highlight, true)
		}
	}
	v.frame(0, 7, w, i18n.T("Context")+" · "+Short(d.Task.ID), lines, accent)
	x, y := w+2, 7
	if !wide {
		x = 0
		y = 9 + h
		h = v.H - y - 7
	}
	lines = make([]string, h)
	copy(lines, wrapped([]string{d.Text}, w-4))
	v.frame(x, y, w, i18n.T("Prompt"), lines, border)
	v.status = v.agentDir(p)
	if v.status == "" {
		v.status = i18n.T("Repository unavailable; preview and copy only")
	} else if _, err := exec.LookPath("opencode"); err != nil {
		v.status = i18n.T("OpenCode unavailable; preview and copy only")
	}
	v.put(v.H-5, 0, i18n.T("↑↓ Select · Enter Change · ★ Linked"))
	v.help = agentHelp()
}
func (m *Model) regenerate(p *Project) {
	d := m.draft
	if !d.Edited {
		d.Generate(p)
		return
	}
	m.confirm(i18n.T("Regenerate and replace edits?"), i18n.T("Back keeps the current draft."), func() tea.Cmd { d.Generate(p); m.modal = nil; return nil })
}
func (m *Model) selectReference(p *Project, id, path string) {
	d := m.draft
	if d.Edited && path == "" {
		m.confirm(i18n.T("Regenerate and replace edits?"), i18n.T("Back keeps the draft and the selected reference."), func() tea.Cmd {
			delete(d.Selected, id)
			d.Generate(p)
			m.modal = nil
			return nil
		})
		return
	}
	if path == "" {
		delete(d.Selected, id)
	} else {
		d.Selected[id] = path
	}
	m.regenerate(p)
}
func (m *Model) agentKey(p *Project, k string) tea.Cmd {
	d := m.draft
	if k == "b" && d != nil {
		j, _, e := m.app.Jobs.ForTask(m.ctx, p, d)
		if e != nil {
			return m.notify(e.Error())
		}
		return m.setupDelivery(j, d.Text)
	}
	n := len(p.Docs()) + 5
	m.agentRow = min(m.agentRow, n-1)
	switch k {
	case "l":
		return m.reviewLaunch(p)
	case "down", "tab":
		m.agentRow = (m.agentRow + 1) % n
	case "up", "shift+tab":
		m.agentRow = (m.agentRow + n - 1) % n
	case "g":
		m.regenerate(p)
	case "e":
		m.form(i18n.T("Prompt"), []string{"*" + i18n.T("Prompt")}, []string{d.Text}, func(s []string) tea.Cmd { d.Text = s[0]; d.Edited = true; m.modal = nil; return nil })
	case "p":
		m.details(i18n.T("Preview"), d.Text)
	case "c":
		return m.copyDraft(clipboard.WriteAll)
	case "enter", " ":
		switch m.agentRow {
		case 0:
			m.details(d.Task.Title, d.Task.ID, d.Task.Body)
		case 1:
			repos := p.Active()
			var names []string
			for _, r := range repos {
				names = append(names, r.Title+" · "+r.Branch+" · "+r.Dir)
			}
			m.menu(i18n.T("Choose repository"), names, func(i int) tea.Cmd { d.Repo = repos[i].ID; m.modal = nil; return nil })
		case 2:
			modes := []string{"copy", "interactive", "run"}
			m.menu(i18n.T("Launch mode"), []string{modeName("copy"), modeName("interactive"), modeName("run")}, func(i int) tea.Cmd { d.Mode = modes[i]; m.modal = nil; return nil })
		case 3:
			var names []string
			for i, t := range d.Templates {
				name := t.Name
				if i < 3 {
					name = i18n.T(name)
				}
				names = append(names, name)
			}
			m.menu(i18n.T("Template"), names, func(i int) tea.Cmd { d.Template = i; m.modal = nil; m.regenerate(p); return nil })
		case 4:
			var names []string
			for _, pack := range m.app.Packs {
				names = append(names, pack.Name)
			}
			m.menu(i18n.T("Template language"), names, func(i int) tea.Cmd { d.Language = m.app.Packs[i]; m.modal = nil; m.regenerate(p); return nil })
		default:
			r := p.Docs()[m.agentRow-5]
			if d.Selected[r.ID] != "" {
				m.selectReference(p, r.ID, "")
				return nil
			}
			path, warn := application.Reference(r, m.C.Machine.Roots, m.agentDir(p))
			if path == "" {
				m.details(r.Title, warn)
				return nil
			}
			if warn == "" {
				m.selectReference(p, r.ID, path)
			} else {
				m.confirm(r.Title, strings.TrimSpace(path+"\n"+warn), func() tea.Cmd { m.modal = nil; m.selectReference(p, r.ID, path); return nil })
			}
		}
	}
	return nil
}
func (m *Model) copyDraft(copyText func(string) error) tea.Cmd {
	text := m.draft.Text
	if err := copyText(text); err != nil {
		m.details(i18n.T("Clipboard unavailable; select text manually"), text)
		m.modal.manual = true
		return nil
	}
	return m.notify(i18n.T("Copied"))
}
