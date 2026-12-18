package tui

import (
	tea "charm.land/bubbletea/v2"
	. "github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/i18n"
	"github.com/procris/ProjectHub/internal/storage/markdown"
	"time"
)

func decisionFields() []string {
	return []string{i18n.T("Title"), i18n.T("Context"), i18n.T("Alternatives"), i18n.T("Outcome"), i18n.T("Consequences"), i18n.T("Task ID"), i18n.T("Repository ID"), i18n.T("Resource ID"), i18n.T("Supersedes")}
}
func (m *Model) newDecision(p *Project, task, previous string) {
	old := m.modal
	fields := decisionFields()
	for i := 1; i <= 4; i++ {
		fields[i] = "*" + fields[i]
	}
	m.form(i18n.T("Decision"), fields, []string{"", "", "", "", "", task, "", "", previous}, func(s []string) tea.Cmd {
		d := Decision{Doc: markdown.Fresh("decision"), Project: p.ID, Title: s[0], Context: s[1], Alternatives: s[2], Outcome: s[3], Consequences: s[4], Task: s[5], Repo: s[6], Resource: s[7], Supersedes: s[8], Recorded: m.stamp()}
		return m.save(d.Doc, &d)
	})
	m.modal.prev = old
	ids := [][]string{{""}, {""}, {""}, {""}}
	for _, t := range p.Tasks {
		ids[0] = append(ids[0], t.ID)
	}
	for _, r := range p.Active() {
		ids[1] = append(ids[1], r.ID)
	}
	for _, r := range p.Docs() {
		ids[2] = append(ids[2], r.ID)
	}
	for _, d := range p.Decisions {
		ids[3] = append(ids[3], d.ID)
	}
	for i, values := range ids {
		m.modal.choices(i+5, values...)
	}
}
func (m *Model) showDecision(p *Project, id string) {
	old := m.modal
	d := p.Decision(id)
	if d == nil {
		m.details(i18n.T("Decision"), f(i18n.T("Missing or circular decision link: %s"), id))
		m.modal.prev = old
		return
	}
	lines := []string{d.ID + " · " + d.Recorded.Local().Format(time.RFC3339)}
	fields := decisionFields()
	for i, s := range []string{d.Title, d.Context, d.Alternatives, d.Outcome, d.Consequences, d.Task, d.Repo, d.Resource, d.Supersedes} {
		if s != "" {
			lines = append(lines, fields[i]+": "+s)
		}
	}
	m.details(d.Title, lines...)
	dlg := m.modal
	dlg.prev = old
	dlg.hint = i18n.T("S Supersede")
	dlg.actions = map[string]func() tea.Cmd{"s": func() tea.Cmd { m.newDecision(p, d.Task, d.ID); return nil }}
	if d.Supersedes != "" {
		dlg.hint += " · " + i18n.T("P Previous")
		dlg.actions["p"] = func() tea.Cmd { m.showDecision(p, d.Supersedes); return nil }
	}
	if task := p.Task(d.Task); task != nil {
		dlg.hint += " · " + i18n.T("T Task")
		dlg.actions["t"] = func() tea.Cmd { m.taskDetail(p, *task); m.modal.prev = dlg; return nil }
	}
}
