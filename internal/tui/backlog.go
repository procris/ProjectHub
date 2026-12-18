package tui

import (
	tea "charm.land/bubbletea/v2"
	"context"
	"errors"
	"github.com/procris/ProjectHub/internal/backlog"
	"github.com/procris/ProjectHub/internal/i18n"
	"strings"
)

func (m *Model) importIntro() {
	intro := i18n.T("Import a local task collection created by the Backlog.md tool into a separate ProjectHub workspace. Choose the folder containing tasks/. Preview the mapping before saving. Your current projects and source files stay unchanged.")
	more := i18n.T("Use a new empty home or a previous import destination. A single Markdown file or Inbox is not a Backlog.md collection. Review counts and exclusions, confirm, then use the displayed phub --home command. No automatic synchronization.")
	m.menu(i18n.T("Import tasks from Backlog.md…"), []string{i18n.T("Back"), i18n.T("Learn more"), i18n.T("Continue")}, func(i int) tea.Cmd {
		parent := m.modal
		switch i {
		case 0:
			m.modal = parent.prev
			return nil
		case 1:
			m.details(i18n.T("Learn more"), intro, more)
		case 2:
			m.importForm()
		}
		m.modal.prev = parent
		return nil
	})
	m.modal.describe = func(int) string { return intro }
}
func (m *Model) importForm() {
	m.form(i18n.T("Import Backlog.md"), []string{i18n.T("Source backlog directory"), i18n.T("Separate destination home"), "*" + i18n.T("Mappings and decisions (one key=value per line)")}, []string{"", "", ""}, func(v []string) tea.Cmd {
		mapping := map[string]string{}
		for _, line := range strings.Split(v[2], "\n") {
			if strings.TrimSpace(line) == "" {
				continue
			}
			k, val, ok := strings.Cut(line, "=")
			k, val = strings.TrimSpace(k), strings.TrimSpace(val)
			if !ok || k == "" || val == "" || mapping[k] != "" {
				return m.bad(errors.New("Expected one unique key=value per line"))
			}
			mapping[k] = val
		}
		app := m.app
		return m.portfolioPreview(func(ctx context.Context) (func(), error) {
			if _, e := app.ReadOnly(); e != nil {
				return nil, e
			}
			plan, e := backlog.Preview(ctx, app.Home, v[0], v[1], mapping)
			return func() {
				form := m.modal
				m.details(i18n.T("Import preview"), plan.Lines...)
				m.modal.prev = form
				if !plan.Complete {
					m.modal.hint = i18n.T("Esc Edit mappings and resolve findings")
					return
				}
				m.modal.hint = i18n.T("Enter Review · Esc Back")
				m.modal.actions = map[string]func() tea.Cmd{"enter": func() tea.Cmd {
					ctx := m.ctx
					m.confirm(i18n.T("Apply import to the separate home?"), v[1]+"\n"+strings.Join(plan.Lines, "\n"), func() tea.Cmd {
						return m.async(func() error { return backlog.Apply(ctx, plan) }, func() tea.Cmd {
							m.details(i18n.T("Import complete"), plan.Lines...)
							return nil
						})
					})
					return nil
				}}
			}, e
		})
	})
	m.modal.review = true
	m.modal.hint = i18n.T("Ctrl+M Add mapping · Ctrl+S Preview")
	d := m.modal
	d.actions["ctrl+m"] = func() tea.Cmd {
		m.form(i18n.T("Add mapping"), []string{i18n.T("Source status or decision key"), i18n.T("Mapping")}, []string{"", "todo"}, func(v []string) tea.Cmd {
			if strings.TrimSpace(v[0]) == "" {
				return m.bad(errors.New("Expected one unique key=value per line"))
			}
			d.fields[2].input.SetValue(strings.TrimSpace(d.fields[2].input.Value() + "\n" + v[0] + "=" + v[1]))
			m.modal = d
			return nil
		})
		m.modal.choices(1, "idea", "todo", "doing", "review", "done", "archived", "exclude", "skip", "UTC")
		m.modal.hint = i18n.T("Ready=review · file:tasks/bad.md=exclude · task:T-1=skip · timezone=UTC")
		m.modal.prev = d
		return nil
	}
}
