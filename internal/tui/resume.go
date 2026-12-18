package tui

import (
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/procris/ProjectHub/internal/application"
	. "github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/i18n"
)

func (m *Model) resumeHint(p *Project) string {
	if application.SuggestResume(p, m.C.Machine, m.now) {
		return i18n.T("U Resume project")
	}
	return ""
}

func (m *Model) resumeSettings() {
	machine := m.C.Machine
	m.form(i18n.T("Resume project"), []string{i18n.T("Inactive days (0 disables suggestions)")}, []string{strconv.Itoa(application.ResumeDays(machine))}, func(v []string) tea.Cmd {
		days, err := strconv.Atoi(strings.TrimSpace(v[0]))
		if err != nil || days < 0 || days > 36500 {
			m.modal.err = i18n.T("Enter 0–36500")
			return nil
		}
		machine.ResumeDays = &days
		return m.write(func() error { return m.app.Save(&machine) })
	})
}

func (m *Model) resume() tea.Cmd {
	p := m.C.Find(m.project)
	if p == nil {
		ps := m.visible()
		if m.row >= len(ps) {
			m.details(i18n.T("Resume project"), i18n.T("No records"))
			return nil
		}
		p = ps[m.row]
	}
	return m.resumeProject(p)
}
func (m *Model) resumeProject(p *Project) tea.Cmd {
	if m.app.Home == "" {
		m.resumeMenu(application.BuildResume(p, m.now, len(m.C.Diagnostics) > 0))
		return nil
	}
	app, ctx, id := m.app, m.ctx, p.ID
	m.details(i18n.T("Resume project"), p.Title)
	var report application.ResumeReport
	return m.async(func() error {
		var err error
		report, err = app.Resume(ctx, id)
		return err
	}, func() tea.Cmd { m.resumeMenu(report); return nil })
}

func (m *Model) resumeMenu(r application.ResumeReport) {
	var lines []string
	var open []func()
	add := func(label string, fn func()) { lines = append(lines, label); open = append(open, fn) }
	for _, s := range r.Sections {
		if len(s.Items) == 0 {
			add(s.Title+" · "+i18n.T("No records"), func() {})
		}
		for _, x := range s.Items[:min(3, len(s.Items))] {
			add(s.Title+" · "+x.Label(), func() { m.resumeOpen(r.Snapshot, x) })
		}
		if len(s.Items) > 3 {
			add(s.Title+" · "+i18n.T("Show all")+" ("+strconv.Itoa(len(s.Items))+")", func() {
				prev := m.modal
				var labels []string
				for _, x := range s.Items {
					labels = append(labels, x.Label())
				}
				m.menu(s.Title, labels, func(i int) tea.Cmd { m.resumeOpen(r.Snapshot, s.Items[i]); return nil })
				m.modal.prev = prev
			})
		}
	}
	title := r.Lines[0]
	if !r.Complete {
		title = "! " + i18n.T("Incomplete coverage") + " · " + title
	}
	m.menu(title, lines, func(i int) tea.Cmd { open[i](); return nil })
	m.modal.describe = func(i int) string { return lines[i] }
}

// Keep the catalog/Overview position intact: all targets are detail dialogs.
func (m *Model) resumeOpen(p *Project, x application.ResumeItem) {
	prev := m.modal
	switch x.Kind {
	case "batch":
		m.batchDetail(x.ID)
	case "command", "transfer":
		if m.app.Commands != nil {
			m.showCommand(x.ID)
		} else {
			m.details(i18n.T("Commands"), x.ID)
		}
	case "task":
		if t := p.Task(x.ID); t != nil {
			m.taskDetail(p, *t)
		}
	case "decision":
		if p.Decision(x.ID) != nil {
			m.showDecision(p, x.ID)
		}
	case "run":
		for _, run := range p.Runs {
			if run.ID == x.ID {
				m.showRun(p, run, false)
				break
			}
		}
	case "relationship":
		if l := p.Relationship(x.ID); l != nil {
			m.linkDetail(*l, l.Basis)
		}
	case "campaign":
		for _, v := range p.Campaigns {
			if v.Plan.ID != x.ID {
				continue
			}
			d := v.Find(x.Item)
			if d == nil {
				m.details(v.Summary(), v.Plan.ID, x.Label())
				break
			}
			row := deliveryRow{plan: v, item: *d}
			m.details(v.Summary(), v.Plan.ID, d.ID, d.Key(), d.State+" → "+d.Next, d.SHA, d.Actual, d.Tip, d.Attempt, d.Job, d.Run, d.Fact, d.Rollback)
			m.modal.hint = i18n.T("A Actions")
			m.modal.actions = map[string]func() tea.Cmd{"a": func() tea.Cmd {
				detail := m.modal
				m.planActions(row)
				m.modal.prev = detail
				return nil
			}}
			break
		}
	case "release":
		for _, e := range p.Events {
			if e.ID == x.ID {
				m.details(i18n.T("Release record"), e.ID, application.Describe(e))
				break
			}
		}
	case "repository":
		if repo := p.Repo(x.ID); repo != nil {
			m.repoDetail(p, *repo)
		}
	case "commit":
		if repo := p.Repo(x.Repo); repo != nil {
			for _, c := range repo.Log {
				if c.SHA == x.ID {
					m.details(repo.Title, c.SHA, c.Title, repo.Branch, c.At.Local().String())
					break
				}
			}
		}
	case "manual":
		m.details(i18n.T("Next step"), x.Text)
	case "empty":
		return
	}
	if m.modal == prev {
		m.details(i18n.T("Resume project"), i18n.T("No records"))
	}
	m.modal.prev = prev
}
