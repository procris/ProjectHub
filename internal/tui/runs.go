package tui

import (
	tea "charm.land/bubbletea/v2"
	"context"
	"github.com/atotto/clipboard"
	"github.com/procris/ProjectHub/internal/application"
	. "github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/i18n"
	"github.com/procris/ProjectHub/internal/lease"
	"os/exec"
	"strings"
	"time"
)

type processExit struct {
	lease     *lease.Lease
	run       AgentRun
	repo      Repo
	cmd       *exec.Cmd
	err       error
	cancelled bool
}

func (m *Model) reviewLaunch(p *Project) tea.Cmd {
	d := m.draft
	if d.Mode == "copy" {
		return m.copyDraft(clipboard.WriteAll)
	}
	r := p.Repo(d.Repo)
	if r == nil || r.Inactive || r.Dir == "" || r.Head == "" {
		return m.notify(i18n.T("Repository unavailable; preview and copy only"))
	}
	if m.agent == nil {
		if _, err := exec.LookPath("opencode"); err != nil {
			return m.notify(i18n.T("OpenCode unavailable; preview and copy only"))
		}
	}
	if strings.TrimSpace(d.Text) == "" {
		return m.notify(i18n.T("Invalid directory or prompt"))
	}
	lines := []string{i18n.T("OpenCode can modify files and send context to its provider."), modeName(d.Mode), r.Dir + " · " + r.Branch}
	if d.Mode == "interactive" {
		lines = append(lines, i18n.T("Copy first with C. Paste the prompt in OpenCode after launch."))
	}
	for _, doc := range p.Docs() {
		if path := d.Selected[doc.ID]; path != "" {
			_, warning := application.Reference(doc, m.C.Machine.Roots, r.Dir)
			lines = append(lines, path+" "+warning)
		}
	}
	lines = append(lines, i18n.T("Prompt"), d.Text)
	m.confirm(i18n.T("Launch OpenCode?"), strings.Join(lines, "\n"), func() tea.Cmd { return m.launch(p, *r) })
	m.modal.hint = i18n.T("↑↓ Scroll to review the full prompt")
	return nil
}
func (m *Model) launch(p *Project, r Repo) tea.Cmd {
	agent := m.agent
	if agent == nil {
		agent = application.OpenCode{}
	}
	d := m.draft
	ctx, cancel := context.WithCancel(m.ctx)
	var run AgentRun
	var cmd *exec.Cmd
	var held *lease.Lease
	app := m.app
	return m.async(func() error {
		var err error
		held, err = lease.Acquire(r.Dir)
		if err == nil {
			run, cmd, err = app.BeginRun(ctx, p, d, agent)
		}
		if err != nil {
			held.Release()
			cancel()
		}
		return err
	}, func() tea.Cmd {
		m.cancelRun = cancel
		m.details(i18n.T("Agent run"), i18n.T("OpenCode running · Esc Cancel"))
		m.modal.wait = true
		finish := func(err error) tea.Msg { return processExit{held, run, r, cmd, err, ctx.Err() != nil} }
		if run.Mode == "interactive" {
			return tea.ExecProcess(cmd, finish)
		}
		return func() tea.Msg { return finish(cmd.Run()) }
	})
}
func (m *Model) finishProcess(e processExit) tea.Cmd {
	m.cancelRun()
	m.cancelRun = nil
	app, ctx := m.app, m.ctx
	if n := len(m.stack); n > 0 {
		m.position = m.stack[n-1]
		m.stack = m.stack[:n-1]
		m.restore()
	}
	m.details(i18n.T("Agent run"), runStatus(AgentRun{Status: "unverified"}))
	return m.async(func() error {
		var err error
		defer e.lease.Release()
		e.run, err = app.FinishRun(ctx, e.repo, e.run, e.cmd, e.err, e.cancelled)
		return err
	}, func() tea.Cmd {
		m.modal = nil
		m.deferred = nil
		m.completed = &e.run
		return m.scan()
	})
}
func runStatus(r AgentRun) string {
	return i18n.T(map[string]string{"unverified": "Unverified", "success": "Process exited successfully", "cancelled": "Cancelled", "interrupted": "Interrupted", "failed": "Process failed", "launch_failed": "Launch failed"}[r.Status])
}
func (m *Model) showRun(p *Project, r AgentRun, offer bool) {
	prev := m.modal
	lines := []string{runStatus(r) + " · " + modeName(r.Mode), r.ID, r.Task + " · " + r.Repo, r.Start.Local().Format(time.RFC3339)}
	if !r.End.IsZero() {
		lines = append(lines, r.End.Local().Format(time.RFC3339))
		if r.DirtyAfter < 0 {
			lines = append(lines, i18n.T("Working tree unavailable after exit"))
		} else {
			lines = append(lines, "HEAD "+r.Before+" → "+r.After, f(i18n.T("Observed working tree changes: %d → %d files"), r.DirtyBefore, r.DirtyAfter))
		}
		if r.Exit != nil {
			lines = append(lines, f(i18n.T("Exit code: %d"), *r.Exit))
		}
	}
	m.details(i18n.T("Agent run"), lines...)
	m.modal.prev = prev
	if p == nil {
		return
	}
	if t := p.Task(r.Task); t != nil {
		d := m.modal
		d.hint = i18n.T("T Task")
		d.actions = map[string]func() tea.Cmd{"t": func() tea.Cmd { m.taskDetail(p, *t); m.modal.prev = d; return nil }}
		if offer && r.Status == "success" && t.Status != "review" && t.Status != "done" && t.Status != "archived" {
			d.hint += " · " + i18n.T("R Move to review")
			d.actions["r"] = func() tea.Cmd {
				next := *t
				next.Status = "review"
				next.Updated = m.stamp()
				return m.writeTask(next, 0)
			}
		}
	}
}
