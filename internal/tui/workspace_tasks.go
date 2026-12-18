package tui

import (
	"errors"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	. "github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/i18n"
	"github.com/procris/ProjectHub/internal/storage/markdown"
)

func (m *Model) workspaceTasks(id string) {
	tasks, err := m.app.WorkspaceTasks()
	lines := []string{"+ " + i18n.T("New task")}
	selected := 0
	for i, t := range tasks {
		lines = append(lines, label(t.Status)+" · "+label(t.Priority)+" · "+t.Title)
		if t.ID == id {
			selected = i + 1
		}
	}
	m.menu(i18n.T("Workspace tasks"), lines, func(i int) tea.Cmd {
		if i == 0 {
			m.editWorkspaceTask(WorkspaceTask{Meta: Meta{Doc: markdown.Fresh("workspace_task")}, Status: "todo", Priority: "normal"})
		} else {
			m.workspaceTaskDetail(tasks[i-1])
		}
		return nil
	})
	m.modal.actions["n"] = func() tea.Cmd { return m.modal.choose(0) }
	m.modal.hint = "N " + i18n.T("New task")
	if err != nil {
		m.bad(err)
	}
	if selected > 0 {
		m.modal.idx = selected
		m.modal.choose(selected)
	} else if id != "" && err == nil {
		m.bad(errors.New(i18n.T("Broken task link")))
	}
}

func (m *Model) saveWorkspaceTask(t WorkspaceTask) tea.Cmd {
	store := m.app.Store
	return m.async(func() error { return store.SaveWorkspaceTask(&t) }, func() tea.Cmd {
		m.workspaceTasks(t.ID)
		m.checkReminders(time.Now())
		return m.notify(i18n.T("Saved"))
	})
}

func (m *Model) editWorkspaceTask(t WorkspaceTask) {
	prev := m.modal
	date := func(at time.Time) string {
		if at.IsZero() {
			return ""
		}
		return at.Local().Format(time.RFC3339Nano)
	}
	zone := " · " + time.Local.String()
	m.form(i18n.T("Workspace tasks")+" · "+t.ID,
		[]string{i18n.T("Title"), i18n.T("Priority"), i18n.T("Linked projects"), "*" + i18n.T("Markdown description and criteria · - [ ] or - [x]"), i18n.T("Due YYYY-MM-DD HH:MM") + zone, i18n.T("Reminder YYYY-MM-DD HH:MM") + zone},
		[]string{t.Title, t.Priority, strings.Join(t.Links, ", "), t.Body, date(t.Due), date(t.Remind)}, func(s []string) tea.Cmd {
			due, err := ParseLocal(s[4], time.Local)
			if err != nil {
				return m.bad(err)
			}
			rem, err := ParseLocal(s[5], time.Local)
			if err != nil {
				return m.bad(err)
			}
			t.Title, t.Priority, t.Links, t.Body, t.Due, t.Remind = s[0], s[1], csv(s[2]), s[3], due, rem
			return m.saveWorkspaceTask(t)
		})
	d := m.modal
	d.prev = prev
	d.choices(1, "low", "normal", "high")
	d.hint = "Ctrl+G " + i18n.T("Link / unlink")
	d.actions["ctrl+g"] = func() tea.Cmd {
		ids := csv(d.fields[2].input.Value())
		options := slices.Clone(ids)
		for _, p := range m.C.Projects {
			if p.Stage != "archived" && !slices.Contains(options, p.ID) {
				options = append(options, p.ID)
			}
		}
		var lines []string
		for _, id := range options {
			lines = append(lines, mark(slices.Contains(ids, id))+m.workspaceProject(id))
		}
		m.menu(i18n.T("Link / unlink"), lines, func(i int) tea.Cmd {
			if i < len(ids) {
				ids = slices.Delete(ids, i, i+1)
			} else {
				ids = append(ids, options[i])
			}
			d.fields[2].input.SetValue(strings.Join(ids, ", "))
			m.modal = d
			d.focus(2)
			return nil
		})
		m.modal.prev = d
		return nil
	}
}

func (m *Model) workspaceProject(id string) string {
	p := m.C.Find(id)
	if p == nil {
		return "! " + i18n.T("Project not found") + " · " + id
	}
	if p.Stage == "archived" {
		return "! " + label("archived") + " · " + p.Title + " · " + id
	}
	return p.Title + " · " + id
}

func (m *Model) workspaceTaskDetail(t WorkspaceTask) {
	prev := m.modal
	lines := []string{t.ID, label(t.Status) + " · " + label(t.Priority)}
	if r, ok := t.Alert(m.stamp()); ok {
		lines = append(lines, r.Short)
	}
	for _, id := range t.Links {
		lines = append(lines, m.workspaceProject(id))
	}
	lines = append(lines, "", t.Body)
	m.details(t.Title, lines...)
	d := m.modal
	d.prev = prev
	d.actions = map[string]func() tea.Cmd{}
	var keys, names []string
	add := func(key, name string, fn func() tea.Cmd) {
		keys = append(keys, key)
		names = append(names, strings.ToUpper(key)+" "+i18n.T(name))
		d.actions[key] = fn
	}
	move := func(status string) tea.Cmd { v := t; v.Status = status; return m.saveWorkspaceTask(v) }
	if t.Status == "archived" {
		add("r", "Restore", func() tea.Cmd {
			if t.ArchivedFrom == "" {
				return move("todo")
			}
			return move(t.ArchivedFrom)
		})
	} else {
		add("e", "Edit", func() tea.Cmd { m.editWorkspaceTask(t); return nil })
		add("s", "Status", func() tea.Cmd {
			var statuses []string
			for _, code := range Columns {
				statuses = append(statuses, label(code))
			}
			m.menu(i18n.T("Status · ")+t.Title, statuses, func(i int) tea.Cmd { return move(Columns[i]) })
			m.modal.idx = slices.Index(Columns, t.Status)
			m.modal.prev = d
			return nil
		})
		if t.Status == "done" {
			add("r", "Reopen", func() tea.Cmd { return move("todo") })
		} else {
			add("d", "Complete", func() tea.Cmd { return move("done") })
			if r, ok := t.Alert(m.stamp()); ok {
				add("m", "Reminder", func() tea.Cmd {
					var options []string
					var deadlines []bool
					for i, key := range []string{"scheduled", "deadline"} {
						if r.Facts[key].(time.Time).IsZero() {
							continue
						}
						name := []string{i18n.T("Reminder"), i18n.T("Due")}[i]
						options = append(options, name+" · "+i18n.T("Snooze")+" 1h", name+" · "+i18n.T("Dismiss"))
						deadlines = append(deadlines, i == 1, i == 1)
					}
					m.menu(i18n.T("Reminder"), options, func(i int) tea.Cmd {
						var until time.Time
						if i%2 == 0 {
							until = m.stamp().Add(time.Hour)
						}
						v := t
						v.Acknowledge(deadlines[i], until)
						return m.saveWorkspaceTask(v)
					})
					m.modal.prev = d
					return nil
				})
			}
		}
		add("a", "Archive", func() tea.Cmd {
			m.confirm(i18n.T("Archive"), t.Title, func() tea.Cmd { return move("archived") })
			return nil
		})
	}
	add("h", "History", func() tea.Cmd {
		events, err := m.app.WorkspaceHistory(t.ID)
		var rows []string
		for _, e := range events {
			var fields []string
			for _, field := range e.Fields {
				fields = append(fields, i18n.T(field))
			}
			state := label(e.To)
			if e.From != "" && e.From != e.To {
				state = label(e.From) + " → " + state
			}
			rows = append(rows, e.Recorded.Local().Format(time.RFC3339)+" · "+e.Actor+" · "+strings.Join(fields, ", ")+" · "+state)
		}
		m.details(i18n.T("History"), rows...)
		m.modal.prev = d
		if err != nil {
			return m.bad(err)
		}
		return nil
	})
	add("c", "Child tasks", func() tea.Cmd { m.workspaceChildren(t.ID); return nil })
	d.hint = "Enter " + i18n.T("Actions") + " · C " + i18n.T("Child tasks")
	d.actions["enter"] = func() tea.Cmd {
		m.menu(i18n.T("Actions"), names, func(i int) tea.Cmd {
			m.modal = d
			return d.actions[keys[i]]()
		})
		m.modal.prev = d
		return nil
	}
}
