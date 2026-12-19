package tui

import (
	tea "charm.land/bubbletea/v2"
	"github.com/procris/ProjectHub/internal/application"
	"github.com/procris/ProjectHub/internal/command"
	. "github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/i18n"
	"github.com/procris/ProjectHub/internal/storage/markdown"
	"slices"
	"strings"
	"time"
)

func (m *Model) workspacePalette(ids []string) {
	p := m.C.Find(ids[0])
	s := &commandPalette{project: p, page: m.page, row: m.row}
	for _, id := range ids {
		target := m.C.Find(id)
		s.targets = append(s.targets, BatchTarget{Project: id, ProjectHash: target.Hash})
	}
	for _, e := range m.app.Commands.List(p) {
		if strings.HasPrefix(e.Key, "workspace/") {
			s.entries = append(s.entries, e)
		}
	}
	s.index = m.paletteIndex(p, s.entries, true)
	m.menu("", []string{""}, func(i int) tea.Cmd { s.activate(m, i); return nil })
	m.modal.palette = s
	s.update(m.modal)
}

func (m *Model) workspaceBatch(key string, targets []BatchTarget) {
	b := Batch{Doc: markdown.Fresh("batch"), Action: "command", Command: key, Created: time.Now().UTC(), Targets: slices.Clone(targets)}
	m.bindTargets(b, true)
}

func (m *Model) batchActions(ids []string) {
	parent := m.modal
	m.menu(i18n.T("Batches"), []string{i18n.T("Create tasks only"), i18n.T("Create tasks and run sequentially"), i18n.T("Run workspace command")}, func(i int) tea.Cmd {
		b := Batch{Doc: markdown.Fresh("batch"), Action: []string{"tasks", "agent", "command"}[i], Created: time.Now().UTC()}
		for _, id := range ids {
			p := m.C.Find(id)
			if p == nil {
				return m.notify("BATCH_DRIFT")
			}
			b.Targets = append(b.Targets, BatchTarget{Project: id, ProjectHash: p.Hash})
		}
		if i == 2 {
			var items []choice
			for _, e := range m.app.Commands.List(m.C.Find(ids[0])) {
				if e.Key == "builtin/push-git" || strings.HasPrefix(e.Key, "workspace/") {
					items = append(items, choice{id: e.Key, caption: e.Key + " · " + e.Title, disabled: e.Problem})
				}
			}
			m.pick(i18n.T("Commands"), "", items, func(key string) tea.Cmd { b.Command = key; m.batchBindings(b); return nil })
			return nil
		}
		ts, err := m.app.WorkspaceTasks()
		if err != nil {
			return m.bad(err)
		}
		values := []string{i18n.T("One-off TODO")}
		for _, t := range ts {
			values = append(values, t.Title+" · "+t.ID)
		}
		prev := m.modal
		m.menu(i18n.T("Workspace tasks"), values, func(i int) tea.Cmd {
			old := m.modal
			if i == 0 {
				m.form(values[0], []string{i18n.T("Title"), i18n.T("Priority: low normal high"), "*Markdown"}, []string{"", "normal", ""}, func(s []string) tea.Cmd {
					b.Source, b.Title, b.Priority, b.Body, b.Revision = b.ID, s[0], s[1], s[2], Seal(s)
					m.batchBindings(b)
					return nil
				})
			} else {
				t := ts[i-1]
				b.Source, b.Title, b.Priority, b.Body, b.Revision = t.ID, t.Title, t.Priority, t.Body, t.Hash
				m.form(t.Title, []string{i18n.T("Copy due date"), i18n.T("Copy reminder")}, []string{"false", "false"}, func(s []string) tea.Cmd {
					b.Due, b.Remind = time.Time{}, time.Time{}
					if s[0] == "true" {
						b.Due = t.Due
					}
					if s[1] == "true" {
						b.Remind = t.Remind
					}
					m.batchBindings(b)
					return nil
				})
				m.modal.choices(0, "false", "true")
				m.modal.choices(1, "false", "true")
			}
			m.modal.prev = old
			return nil
		})
		m.modal.prev = prev
		return nil
	})
	m.modal.prev = parent
}
func (m *Model) batchBindings(b Batch) {
	m.bindTargets(b, false)
}
func (m *Model) bindTargets(b Batch, runAll bool) {
	parent := m.modal
	if b.Action == "agent" && m.agent == nil {
		_, hash, err := application.BatchLauncher()
		if err != nil {
			m.bad(err)
			return
		}
		b.Launcher = hash
	}
	var labels, values []string
	var choices [][]string
	for _, t := range b.Targets {
		p := m.C.Find(t.Project)
		if p == nil || p.Hash != t.ProjectHash {
			m.details(t.Project, "BATCH_DRIFT")
			return
		}
		labels = append(labels, t.Project)
		var ids []string
		if b.Action != "agent" || len(p.Active()) > 1 {
			ids = append(ids, "")
		}
		for _, r := range p.Active() {
			ids = append(ids, r.ID)
		}
		if len(ids) == 0 {
			m.details(t.Project, "SELECT_REPOSITORY")
			m.modal.prev = parent
			return
		}
		choices = append(choices, ids)
		values = append(values, ids[0])
	}
	if b.Action == "command" {
		labels = append(labels, i18n.T("Commit message"))
		values = append(values, "")
	}
	refs := map[int]int{}
	if b.Action == "agent" {
		for i, t := range b.Targets {
			var docs []string
			for _, r := range m.C.Find(t.Project).Docs() {
				if r.Type == "file" || r.Type == "obsidian" {
					docs = append(docs, r.ID)
				}
			}
			if len(docs) > 0 {
				refs[len(labels)] = i
				labels = append(labels, t.Project+" · "+i18n.T("Resources"))
				values = append(values, "")
				choices = append(choices, docs)
			}
		}
	}
	m.form(i18n.T("Repositories"), labels, values, func(s []string) tea.Cmd {
		for i := range b.Targets {
			b.Targets[i].Repo = s[i]
		}
		for j, i := range refs {
			b.Targets[i].References = strings.Join(csv(s[j]), " ")
		}
		msg := ""
		if b.Action == "command" {
			msg = s[len(s)-1]
		}
		d := m.modal
		app, ctx := m.app, m.ctx
		var frozen Batch
		var lines []string
		var blocked error
		return m.async(func() error {
			frozen, lines, blocked = app.PreviewBatch(ctx, b, msg)
			if b.Action != "command" {
				for _, date := range []struct {
					name string
					at   time.Time
				}{{i18n.T("Due"), b.Due}, {i18n.T("Reminder"), b.Remind}} {
					value := i18n.T("Unset")
					if !date.at.IsZero() {
						value = date.at.Format(time.RFC3339)
					}
					lines = append(lines, date.name+": "+value)
				}
				if views, e := app.Batches(); e == nil {
					for _, v := range views {
						if v.Source == b.Source || v.Batch.Title == b.Title {
							lines = append(lines, i18n.T("Possible duplicate")+" · "+v.ID)
						}
					}
				}
			}
			return nil
		}, func() tea.Cmd {
			if blocked != nil {
				m.details(i18n.T("Preview"), append([]string{blocked.Error()}, lines...)...)
				m.modal.prev = d
				return nil
			}
			save := func() tea.Cmd {
				return m.async(func() error { return app.ConfirmBatch(ctx, frozen, msg) }, func() tea.Cmd {
					m.selectionUI = selectionUI{}
					m.modal = nil
					if runAll {
						view, err := app.Batch(frozen.ID)
						if err != nil {
							m.details(i18n.T("Batches"), err.Error())
							return m.scan()
						}
						return m.launchJob(command.Plan{}, "", msg, &view, true)
					}
					m.batchDetail(frozen.ID)
					return m.scan()
				})
			}
			if runAll {
				m.details(i18n.T("Preview")+" · "+b.Command, lines...)
				m.modal.prev = d
				m.modal.hint = i18n.T("L Run sequentially")
				m.modal.actions = map[string]func() tea.Cmd{"l": save}
			} else {
				m.confirm(i18n.T("Save batch"), strings.Join(lines, "\n"), save)
			}
			return nil
		})
	})
	for i, ids := range choices {
		if _, ok := refs[i]; ok {
			m.modal.multiChoices(i, ids)
		} else {
			m.modal.choices(i, ids...)
			for j, id := range ids {
				if id != "" {
					if r := m.C.Find(b.Targets[i].Project).Repo(id); r != nil {
						m.modal.fields[i].options[j].caption = r.Title + " · " + id
					}
				}
			}
		}
	}
	m.modal.prev = parent
}
func (m *Model) workspaceChildren(id string) { m.batches(id) }
func (m *Model) batches(source string) {
	parent := m.modal
	views, err := m.app.Batches()
	if err != nil {
		m.details(i18n.T("Batches"), err.Error())
		return
	}
	var labels, ids []string
	for _, v := range views {
		if source != "" && source != v.Source {
			continue
		}
		labels = append(labels, f("%s · %d/%d · %s", batchCaption(v.Action), v.Counts["succeeded"], len(v.Items), v.ID))
		ids = append(ids, v.ID)
	}
	m.menu(i18n.T("Batches"), labels, func(i int) tea.Cmd { m.batchDetail(ids[i]); return nil })
	m.modal.prev = parent
}
func (m *Model) batchDetail(id string) {
	parent := m.modal
	v, err := m.app.Batch(id)
	if err != nil {
		m.details(i18n.T("Batches"), err.Error())
		return
	}
	var rows []string
	for i, it := range v.Items {
		status := ""
		if it.Status != "" {
			status = choiceLabel(it.Status)
		}
		rows = append(rows, f("%d · %s · %s · %s · %s", i+1, it.Project, choiceLabel(it.State), status, it.Reason))
	}
	m.menu(i18n.T("Batches")+" · "+batchCaption(v.Action), rows, func(i int) tea.Cmd {
		it := v.Items[i]
		old := m.modal
		m.details(it.Project, id, v.Batch.Command, v.Source, it.Repo, it.Child, it.Status, it.Run, it.State, it.Reason)
		m.modal.prev = old
		m.modal.hint = i18n.T("T Task · R Run · Esc Back")
		m.modal.actions = map[string]func() tea.Cmd{"t": func() tea.Cmd {
			if p := m.app.Load().Find(it.Project); p != nil {
				if t := p.Task(it.Child); t != nil {
					m.taskDetail(p, *t)
					m.modal.prev = old
				}
			}
			return nil
		},
			"r": func() tea.Cmd {
				if it.Run != "" {
					if v.Action == "command" {
						m.showCommand(it.Run)
					} else if p := m.app.Load().Find(it.Project); p != nil {
						for _, r := range p.Runs {
							if r.ID == it.Run {
								m.showRun(p, r, false)
							}
						}
					}
				}
				return nil
			}}
		return nil
	})
	d := m.modal
	d.prev = parent
	if v.Next() < 0 {
		return
	}
	d.idx = v.Next()
	it := v.Items[d.idx]
	d.hint = i18n.T("N Next / review · S Skip · C Cancel remaining · Esc Pause")
	apply := func(action, reason string) tea.Cmd {
		app := m.app
		return m.async(func() error { return app.BatchDecision(v, action, reason) }, func() tea.Cmd { m.modal = parent; m.batchDetail(id); return m.scan() })
	}
	d.actions["s"] = func() tea.Cmd {
		m.form(i18n.T("Skip")+" · "+it.Project, []string{i18n.T("Reason")}, []string{""}, func(s []string) tea.Cmd { return apply("skipped", s[0]) })
		m.modal.prev = d
		return nil
	}
	d.actions["c"] = func() tea.Cmd {
		m.confirm(i18n.T("Cancel remaining"), i18n.T("Completed effects will remain."), func() tea.Cmd { return apply("cancelled", "") })
		return nil
	}
	d.actions["n"] = func() tea.Cmd {
		if it.State == "running" || it.State == "uncertain" && v.Action == "agent" {
			return apply("reconcile", "")
		}
		if it.State == "review" {
			m.confirm(i18n.T("Record outcome and continue"), it.Project+" · "+it.Run+" · "+it.Reason, func() tea.Cmd { return apply("review", "") })
			return nil
		}
		start := func(msg string) tea.Cmd {
			text := it.Project + " · " + it.Repo + " · " + v.Batch.Command + " · " + it.Run
			if v.Action == "agent" {
				p := m.C.Find(it.Project)
				if p == nil || p.Repo(it.Repo) == nil {
					return m.notify("BATCH_DRIFT")
				}
				draft, e := application.BatchDraft(p, v.Batch.Child(v.Batch.Targets[v.Next()]), m.app.Home, m.C.Machine.Roots)
				if e != nil {
					return m.bad(e)
				}
				text += "\n" + p.Repo(it.Repo).Dir + "\nopencode run\n" + i18n.T("OpenCode can modify files and send context to its provider.") + "\n" + draft.Text
				if command.Dangerous(draft.Text) {
					m.confirm(i18n.T("Potentially dangerous action"), text, func() tea.Cmd { return m.startJob(command.Plan{}, "", msg, &v) })
					return nil
				}
			}
			return m.startJob(command.Plan{}, "", msg, &v)
		}
		if v.Batch.MessageHash != Seal("") {
			m.form(i18n.T("Commit message"), []string{i18n.T("Commit message")}, []string{""}, func(s []string) tea.Cmd { return start(s[0]) })
			m.modal.prev = d
			return nil
		}
		return start("")
	}
}
