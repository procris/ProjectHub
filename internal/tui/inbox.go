package tui

import (
	tea "charm.land/bubbletea/v2"
	. "github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/i18n"
	"github.com/procris/ProjectHub/internal/storage/markdown"
	"slices"
	"strings"
	"time"
)

func (m *Model) inbox(query string) {
	var items []Idea
	for _, v := range m.C.Inbox {
		if v.State == "active" && strings.Contains(strings.ToLower(v.Title+"\n"+v.Body), strings.ToLower(query)) {
			items = append(items, v)
		}
	}
	lines := []string{i18n.T("N Capture idea"), "/ " + i18n.T("Search") + " " + query}
	for _, v := range items {
		lines = append(lines, v.Title)
	}
	m.menu(f(i18n.T("Inbox (%d)"), len(items)), lines, func(i int) tea.Cmd {
		if i < 2 {
			return m.modal.actions[[]string{"n", "/"}[i]]()
		}
		v := items[i-2]
		parent := m.modal
		m.menu(v.Title, []string{i18n.T("Open"), i18n.T("Edit"), i18n.T("Archive"), i18n.T("Assign as idea"), i18n.T("Convert to task"), i18n.T("Create project")}, func(j int) tea.Cmd {
			old := m.modal
			switch j {
			case 0:
				m.details(v.Title, v.Body)
			case 1:
				m.ideaForm(v)
			case 2:
				m.confirm(i18n.T("Archive"), v.Title, func() tea.Cmd {
					v.State = "archived"
					v.Updated = m.stamp()
					return m.write(func() error { return m.app.Save(&v) })
				})
			case 3, 4:
				var names []string
				for _, p := range m.C.Projects {
					names = append(names, p.Title+" · "+p.ID)
				}
				m.menu(i18n.T("Project"), names, func(index int) tea.Cmd {
					p := m.C.Projects[index]
					return m.convert(v, p.ID, []string{"idea", "todo"}[j-3])
				})
			case 5:
				return m.convert(v, "", "project")
			}
			m.modal.prev = old
			return nil
		})
		m.modal.prev = parent
		return nil
	})
	d := m.modal
	if len(items) > 0 {
		d.idx = 2
	}
	d.describe = func(i int) string {
		if i < 2 {
			return ""
		}
		return items[i-2].Body
	}
	d.actions["n"] = func() tea.Cmd { m.ideaForm(Idea{}); m.modal.prev = d; return nil }
	d.actions["/"] = func() tea.Cmd {
		m.form(i18n.T("Search"), []string{i18n.T("Search")}, []string{query}, func(s []string) tea.Cmd { m.inbox(s[0]); return nil })
		m.modal.prev = d
		return nil
	}
}
func (m *Model) ideaForm(v Idea) {
	m.form(i18n.T("Idea"), []string{i18n.T("Title"), "*" + i18n.T("Markdown description")}, []string{v.Title, v.Body}, func(s []string) tea.Cmd {
		at := m.stamp()
		return m.write(func() error {
			if v.ID == "" {
				_, err := m.app.Capture("", s[0], s[1], at)
				return err
			}
			v.Title = s[0]
			v.Body = s[1]
			v.Updated = at
			return m.app.Save(&v)
		})
	})
}
func (m *Model) convert(v Idea, project, status string) tea.Cmd {
	var dest markdown.Destination
	at := m.stamp()
	return m.async(func() error { var err error; dest, err = m.app.Convert(v, project, status, at); return err }, func() tea.Cmd {
		m.modal = nil
		m.deferred = nil
		m.destination = dest
		return m.scan()
	})
}

type minute time.Time

func reminderTick() tea.Cmd {
	return tea.Tick(time.Minute, func(t time.Time) tea.Msg { return minute(t) })
}
func (m *Model) checkReminders(now time.Time) tea.Cmd {
	m.now = now
	if m.notified == nil {
		m.notified = map[string]bool{}
	}
	var messages []string
	if m.app.Home != "" {
		keep := slices.DeleteFunc(m.C.WorkspaceReasons, func(r Reason) bool { return r.Task != "" && r.Project == "" })
		alerts, hidden := m.C.Warnings.Split(m.app.WorkspaceAlerts())
		m.C.HiddenWorkspaceReasons = append(slices.DeleteFunc(m.C.HiddenWorkspaceReasons, func(r Reason) bool { return r.Task != "" && r.Project == "" }), hidden...)
		m.C.WorkspaceReasons = append(keep, alerts...)
		for _, r := range alerts {
			key := f("workspace/%s/%v", r.Task, r.Facts)
			if r.Code == "DUE" && !m.notified[key] {
				m.notified[key] = true
				messages = append(messages, r.Message)
			}
		}
	}
	for _, p := range m.C.Projects {
		p.Reasons = append(p.Reasons, p.HiddenReasons...)
		p.Reminders(now)
		p.Reasons, p.HiddenReasons = m.C.Warnings.Split(p.Reasons)
		if p.Stage == "archived" {
			continue
		}
		for _, t := range p.Tasks {
			if t.Status == "done" || t.Status == "archived" || slices.ContainsFunc(p.HiddenReasons, func(r Reason) bool { return r.Task == t.ID }) {
				continue
			}
			for _, at := range []time.Time{t.NextReminder(), t.NextDeadline()} {
				if at.IsZero() || at.After(now) {
					continue
				}
				key := p.ID + "/" + t.ID + "/" + at.UTC().Format(time.RFC3339Nano)
				if !m.notified[key] {
					m.notified[key] = true
					messages = append(messages, t.Title+" · "+t.Schedule(now))
				}
			}
		}
	}
	if len(messages) > 0 {
		return m.notify("[!] " + strings.Join(messages, " · "))
	}
	return nil
}
func (m *Model) reminderMenu(p *Project, t Task) {
	prev := m.modal
	items := []string{i18n.T("Edit")}
	var deadlines []bool
	for index, at := range []time.Time{t.NextReminder(), t.NextDeadline()} {
		if at.IsZero() {
			continue
		}
		when := " · " + at.Local().Format(time.RFC3339)
		items = append(items, i18n.T("Snooze 10 minutes")+when, i18n.T("Dismiss occurrence")+when)
		deadlines = append(deadlines, index == 1)
	}
	m.menu(i18n.T("Reminder")+" · "+t.Title, items, func(i int) tea.Cmd {
		if i == 0 {
			m.editTask(p, &t)
			m.modal.focus(6)
			return nil
		}
		t.Updated = m.stamp()
		var until time.Time
		if i%2 == 1 {
			until = t.Updated.Add(10 * time.Minute)
		}
		t.Acknowledge(deadlines[(i-1)/2], until)
		return m.writeTask(t, 0)
	})
	m.modal.prev = prev
}
