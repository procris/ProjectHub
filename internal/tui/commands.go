package tui

import (
	tea "charm.land/bubbletea/v2"
	"context"
	"errors"
	"github.com/procris/ProjectHub/internal/application"
	"github.com/procris/ProjectHub/internal/command"
	. "github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/i18n"
	"github.com/procris/ProjectHub/internal/lease"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

type commandUI struct {
	shortcuts    shortcutIndex
	entries      []command.Entry
	commandScope *command.TaskRef
	job          *commandJob
}

func (m *Model) commandHelp() string {
	if m.row >= 0 && m.row < len(m.entries) && m.entries[m.row].Problem == "DISABLED" {
		return i18n.T("N New · E Edit · D Enable · O File · R Reload · H Runs") + " · " + i18n.T("K Set shortcut")
	}
	return i18n.T("N New · E Edit · D Disable · O File · R Reload · H Runs") + " · " + i18n.T("K Set shortcut")
}
func (m *Model) commandTask(p *Project) *command.TaskRef {
	if m.page == "6" {
		return m.commandScope
	}
	if m.page == "3" || m.page == "1" && m.block == 3 {
		if ids := m.ids(); m.row < len(ids) && p.Task(ids[m.row]) != nil {
			return &command.TaskRef{Scope: "project", Owner: p.ID, ID: ids[m.row]}
		}
	}
	return nil
}
func (m *Model) loadCommands(p *Project) {
	if m.app.Commands != nil {
		m.entries = m.app.Commands.List(p)
		m.shortcuts = m.shortcutIndex(p, m.entries)
	}
}
func entryText(e command.Entry) string {
	state := "✓"
	if e.Problem != "" {
		state = "× " + e.Problem
	}
	return state + " · " + e.Title + " · " + e.Key
}
func (v *canvas) commands(p *Project) {
	v.put(7, 0, pair(i18n.T("Commands")+" · "+p.Title, i18n.T("Ctrl+P / : Commands"), v.w))
	size := max(2, v.H-19)
	start := window(v.row, len(v.entries), size)
	for i := start; i < min(start+size, len(v.entries)); i++ {
		v.table(9+i-start, v.shortcuts.row(v.entries[i]), i)
		if v.shortcuts.pairs[v.entries[i].Key] != "" {
			v.paint(9+i-start, 2, 3, special, 0, true)
		}
	}
	var lines []string
	for _, s := range p.Commands {
		lines = append(lines, s.Title+" · "+s.State+" · "+s.ID)
		if len(lines) == 3 {
			break
		}
	}
	if len(lines) == 0 {
		lines = []string{i18n.T("No records")}
	}
	v.frame(0, v.H-11, v.w, i18n.T("Recent commands"), lines, border)
	help := v.commandHelp()
	if v.row < len(v.entries) {
		e := v.entries[v.row]
		if e.Hash != "" && e.Path != "" && e.Key != "" {
			del := i18n.T("Del Delete")
			help += " · " + del
		}
		v.status = e.Path + " · " + Safe(e.Description)
	}
	for i, line := range hintLines(help, v.w) {
		v.put(v.H-5+i, 0, line)
		v.hotkeys(v.H-5+i, 0, line)
		v.action(v.H-5+i, i18n.T("Del Delete"), "delete")
	}
	if v.shortcuts.warning != "" {
		v.status = v.shortcuts.warning
	}
	v.help = i18n.T("Enter Preview    Ctrl+P Search    Esc Back    ? Help") + "    " + i18n.T("F1 Shortcuts")
}
func (m *Model) palette(p *Project, task *command.TaskRef) {
	entries := m.app.Commands.List(p)
	entries = append(entries, command.Entry{Key: "5/relationships", Title: i18n.T("Relationships")})
	s := &commandPalette{project: p, task: task, entries: entries, index: m.shortcutIndex(p, entries), page: m.page, row: m.row}
	m.menu("", []string{""}, func(i int) tea.Cmd { s.activate(m, i); return nil })
	m.modal.palette = s
	s.update(m.modal)
}
func (m *Model) commandHistory(p *Project) {
	var lines []string
	for _, v := range p.Commands {
		lines = append(lines, v.Title+" · "+v.State+" · "+v.ID)
	}
	m.menu(i18n.T("Recent commands"), lines, func(i int) tea.Cmd { m.showCommand(p.Commands[i].ID); return nil })
}
func (m *Model) commandKey(p *Project, k string) tea.Cmd {
	switch k {
	case "f1":
		m.shortcutHelp(p, m.shortcuts)
		return nil
	case "n":
		m.editCommand(p, command.Entry{})
		return nil
	case "r":
		return m.scan()
	case "h":
		m.commandHistory(p)
		return nil
	}
	if m.row >= len(m.entries) {
		return nil
	}
	e := m.entries[m.row]
	if k == "k" && e.Key != "" {
		m.editShortcut(p, e)
		return nil
	}
	if k == "enter" {
		m.preview(command.Request{Project: p.ID, Name: e.Key, Task: m.commandScope}, nil)
		return nil
	}
	if e.Path == "" || e.Key == "" {
		return nil
	}
	switch k {
	case "delete":
		if e.Hash != "" {
			m.confirmDeleteCommand(e)
		}
	case "e":
		m.editCommand(p, e)
	case "o":
		return m.open(filepath.Join(m.app.Home, e.Path))
	case "d":
		change := m.app.Commands.Disable
		if e.Problem == "DISABLED" {
			change = m.app.Commands.Enable
		}
		m.details(e.Key, i18n.T("Working…"))
		return m.write(func() error { return change(e) })
	}
	return nil
}

func (m *Model) confirmDeleteCommand(e command.Entry) {
	m.confirm(i18n.T("Delete command?"), e.Key+"\n"+e.Path+"\n"+i18n.T("The file, run history and errors for this command will be permanently deleted from all projects."), func() tea.Cmd {
		return m.write(func() error { return m.app.Commands.Delete(e) })
	})
}
func (m *Model) editCommand(p *Project, e command.Entry) {
	m.commandBuilder(p, e)
}
func (m *Model) preview(q command.Request, parent *dialog) {
	if p := m.C.Find(q.Project); p != nil && m.app.Commands != nil {
		for _, e := range m.app.Commands.List(p) {
			if e.Key == q.Name && e.Problem == "" && (e.Def.Executor == "internal" || e.Def.Executor == "prompt") {
				m.interactivePreview(q, e, parent, "interactive")
				return
			}
		}
	}
	plan, err := m.app.Commands.Plan(m.ctx, q)
	if err != nil {
		m.details(i18n.T("Preview"), err.Error())
		m.modal.prev = parent
		return
	}
	m.details(i18n.T("Preview")+" · "+plan.Title, plan.Lines()...)
	d := m.modal
	d.prev = parent
	d.hint = i18n.T("E Inputs · F Files · R Repository · M Message")
	d.actions = map[string]func() tea.Cmd{}
	d.actions["m"] = func() tea.Cmd {
		m.form(i18n.T("Commit message"), []string{i18n.T("Commit message")}, []string{q.Message}, func(s []string) tea.Cmd { q.Message = s[0]; m.preview(q, parent); return nil })
		m.modal.prev = d
		return nil
	}
	d.actions["e"] = func() tea.Cmd {
		var branches []string
		for id, b := range q.Branches {
			branches = append(branches, id+"="+b)
		}
		m.form(i18n.T("Inputs"), []string{i18n.T("Comma-separated repository IDs"), i18n.T("Skip bump: repository IDs"), "*" + i18n.T("repo=refs/heads/local:remote:refs/heads/target")}, []string{strings.Join(q.Repos, ","), strings.Join(q.SkipBump, ","), strings.Join(branches, "\n")}, func(s []string) tea.Cmd {
			q.Repos = csv(s[0])
			q.SkipBump = csv(s[1])
			q.Branches = map[string]string{}
			for _, line := range csv(s[2]) {
				id, v, _ := strings.Cut(line, "=")
				q.Branches[id] = v
			}
			m.preview(q, parent)
			return nil
		})
		m.modal.prev = d
		return nil
	}
	d.actions["r"] = func() tea.Cmd {
		var lines []string
		repos := m.C.Find(q.Project).Active()
		for _, r := range repos {
			lines = append(lines, r.Title+" · "+r.ID+" · "+r.Path)
		}
		m.menu(i18n.T("Choose repository"), lines, func(i int) tea.Cmd { q.Repos = []string{repos[i].ID}; q.Files = nil; m.preview(q, parent); return nil })
		m.modal.prev = d
		return nil
	}
	d.actions["f"] = func() tea.Cmd {
		var keys, lines []string
		for _, t := range slices.Concat(plan.Participants, plan.Excluded) {
			if t.Git != nil {
				for _, file := range t.Git.Files {
					key := t.ID + ":" + file.Path
					keys = append(keys, key)
					lines = append(lines, mark(slices.Contains(q.Files, key))+key+" "+file.Reason)
				}
			}
		}
		m.menu(i18n.T("Explicit files"), lines, func(i int) tea.Cmd {
			if j := slices.Index(q.Files, keys[i]); j >= 0 {
				q.Files = slices.Delete(q.Files, j, j+1)
			} else {
				q.Files = append(q.Files, keys[i])
			}
			m.preview(q, parent)
			return nil
		})
		m.modal.prev = d
		return nil
	}
	if (command.Result{Plan: plan}).NeedsMessage() && q.Message == "" {
		d.lines = append([]string{i18n.T("M Enter a commit message before running")}, d.lines...)
	} else if len(plan.Blockers) == 0 && len(plan.Participants) > 0 {
		d.hint += " · " + i18n.T("L Run")
		d.actions["l"] = func() tea.Cmd { return m.startCommand(plan, "", q.Message) }
	}
}
func (m *Model) showCommand(id string) {
	old := m.modal
	r, err := m.app.Commands.Show(id)
	if err != nil {
		m.details(i18n.T("Commands"), id, err.Error())
	} else {
		m.details(i18n.T("Commands"), append(r.Lines(), r.Plan.Lines()...)...)
		if r.Plan.Copy != nil && r.State == "succeeded" {
			m.modal.hint = i18n.T("A Compare and confirm adoption")
			m.modal.actions = map[string]func() tea.Cmd{"a": func() tea.Cmd {
				var labels []string
				for _, row := range r.Plan.Copy.Inputs {
					labels = append(labels, row.Link.Source+" · "+row.Link.Label(false)+" · "+row.ID)
				}
				m.menu(i18n.T("Relationships"), labels, func(i int) tea.Cmd {
					link, e := m.app.CompareLink(m.ctx, r.Project, r.Plan.Copy.Inputs[i].ID, "applied")
					if e != nil {
						return m.bad(e)
					}
					link.Run = id
					m.linkDetail(link, "applied")
					return nil
				})
				return nil
			}}
		}
		if m.app.Commands.MissingDefinition(r.Command) {
			m.modal.hint = i18n.T("Del Clear history of deleted command")
			m.modal.actions = map[string]func() tea.Cmd{"delete": func() tea.Cmd {
				m.confirm(i18n.T("Clear command history?"), r.Command+"\n"+i18n.T("All runs and errors for this deleted command will be removed from all projects. This does not stop running processes."), func() tea.Cmd {
					return m.write(func() error { return m.app.Commands.DeleteOrphanHistory(r.Command) })
				})
				return nil
			}}
		} else if r.Plan.Has("internal") || r.Plan.Has("prompt") {
			if r.State == "uncertain" {
				m.modal.hint = i18n.T("Review outcome before starting another run")
				if r.Plan.Has("internal") {
					m.modal.hint = i18n.T("R Reconcile published task")
					m.modal.actions = map[string]func() tea.Cmd{"r": func() tea.Cmd {
						return m.write(func() error { _, err := m.app.Commands.ReconcileInteractive(id); return err })
					}}
				}
			}
		} else if r.State != "succeeded" && r.State != "finished_local" {
			m.modal.hint = i18n.T("R Resume")
			m.modal.actions = map[string]func() tea.Cmd{"r": func() tea.Cmd {
				if !r.NeedsMessage() {
					return m.startCommand(r.Plan, id, "")
				}
				prev := m.modal
				m.form(i18n.T("Resume"), []string{i18n.T("Commit message")}, []string{""}, func(s []string) tea.Cmd { return m.startCommand(r.Plan, id, s[0]) })
				m.modal.prev = prev
				return nil
			}}
		}
	}
	m.modal.prev = old
}

type commandJob struct {
	batch   string
	cancel  context.CancelFunc
	screen  *dialog
	updates chan commandUpdate
	start   time.Time
	states  map[string]string
	last    command.Progress
}
type commandUpdate struct {
	batchErr error
	job      *commandJob
	review   *command.Review
	answer   chan bool
	progress command.Progress
	result   *command.Result
}

func (j *commandJob) wait() tea.Msg {
	select {
	case msg := <-j.updates:
		return msg
	case <-time.After(time.Second):
		return commandUpdate{job: j}
	}
}
func (m *Model) startCommand(p command.Plan, id, message string) tea.Cmd {
	return m.startJob(p, id, message, nil)
}
func (m *Model) startJob(p command.Plan, id, message string, b *BatchView) tea.Cmd {
	return m.launchJob(p, id, message, b, false)
}
func (m *Model) launchJob(p command.Plan, id, message string, b *BatchView, runAll bool) tea.Cmd {
	if m.job != nil {
		return nil
	}
	ctx, cancel := context.WithCancel(m.ctx)
	m.details(i18n.T("Commands"), i18n.T("Working…"))
	j := &commandJob{cancel: cancel, screen: m.modal, updates: make(chan commandUpdate, 8), start: time.Now(), states: map[string]string{}}
	m.job = j
	if b != nil {
		j.batch = b.ID
	}
	app, agent := m.app, m.agent
	if agent == nil {
		agent = application.OpenCode{}
	}
	s := m.app.Commands
	return func() tea.Msg {
		go func() {
			approve := command.ConfirmRisks(func(ctx context.Context, r command.Review) bool {
				ch := make(chan bool, 1)
				j.updates <- commandUpdate{job: j, review: &r, answer: ch}
				select {
				case ok := <-ch:
					return ok
				case <-ctx.Done():
					return false
				}
			})
			progress := func(v command.Progress) {
				select {
				case j.updates <- commandUpdate{job: j, progress: v}:
				default:
				}
			}
			var result command.Result
			if b != nil {
				view := *b
				var err error
				for {
					i := view.Next()
					if ctx.Err() != nil || i < 0 {
						break
					}
					err = app.BatchStep(ctx, view, message, agent, approve, progress)
					if err != nil || !runAll {
						break
					}
					view, err = app.Batch(b.ID)
					if err != nil || view.Batch.Fingerprint != b.Batch.Fingerprint || i+1 >= len(view.Items) {
						break
					}
					if view.Items[i].State != "succeeded" || view.Next() != i+1 || view.Items[i+1].State != "ready" {
						break
					}
				}
				j.updates <- commandUpdate{job: j, result: &result, batchErr: err}
				return
			}
			if id == "" {
				result = s.Execute(ctx, p, approve, progress)
			} else {
				result = s.Resume(ctx, id, message, approve, progress)
			}
			j.updates <- commandUpdate{job: j, result: &result}
		}()
		return j.wait()
	}
}
func (m *Model) cancelCommand() {
	j := m.job
	m.confirm(i18n.T("Cancel command?"), i18n.T("Completed effects will remain."), func() tea.Cmd { m.modal = j.screen; j.cancel(); return nil })
}
func (m *Model) commandUpdate(u commandUpdate) tea.Cmd {
	j := m.job
	if j == nil || j != u.job {
		return nil
	}
	if r := u.result; r != nil {
		j.cancel()
		m.job = nil
		m.modal = nil
		m.deferred = nil
		if j.batch != "" {
			m.batchDetail(j.batch)
			var conflict *lease.Conflict
			if errors.As(u.batchErr, &conflict) {
				m.showConflict(conflict)
			} else if u.batchErr != nil {
				m.modal.err = u.batchErr.Error()
			}
			return m.scan()
		}
		if r.ID != "" {
			m.showCommand(r.ID)
			m.modal.lines = append([]string{r.State + " · " + r.Code}, m.modal.lines...)
			if r.Detail != "" {
				m.modal.lines = append([]string{r.Detail}, m.modal.lines...)
			}
		} else {
			m.details(i18n.T("Commands"), r.Lines()...)
		}
		if r.Conflict != nil {
			m.showConflict(r.Conflict)
		}
		return m.scan()
	}
	if r := u.review; r != nil {
		finish := func(ok bool) tea.Cmd { m.modal = j.screen; u.answer <- ok; return j.wait }
		m.confirm(i18n.T("Potentially dangerous action"), strings.Join(r.Lines(), "\n"), func() tea.Cmd { return finish(true) })
		m.modal.choose = func(i int) tea.Cmd { return finish(i == 1) }
		m.modal.cancel = func() tea.Cmd { return finish(false) }
		return nil
	}
	if u.progress.Step != "" {
		j.last = u.progress
	}
	v := j.last
	j.screen.lines = []string{v.Run, v.Repo + " · " + v.Step + " · " + time.Since(j.start).Round(time.Second).String(), v.Output, i18n.T("Esc Cancel")}
	if v.Repo != "" {
		j.states[v.Repo] = v.Repo + " · " + v.Step
	}
	var ids []string
	for id := range j.states {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	for _, id := range ids {
		j.screen.lines = append(j.screen.lines, j.states[id])
	}
	return j.wait
}

func (m *Model) showConflict(c *lease.Conflict) {
	m.details("ROOT_BUSY", c.Error())
	if !c.CanClear() {
		return
	}
	m.modal.hint = i18n.T("C Clear stale locks")
	m.modal.actions = map[string]func() tea.Cmd{"c": func() tea.Cmd {
		m.confirm(i18n.T("Clear stale locks?"), i18n.T("Check that no child process, Git or agent is still writing. Clearing locks during a write can cause data loss.")+"\n"+c.Error(), func() tea.Cmd {
			return m.async(c.Clear, func() tea.Cmd {
				m.modal = nil
				return m.notify(i18n.T("Locks cleared. Start the operation again."))
			})
		})
		return nil
	}}
}
