package tui

import (
	"errors"
	"os/exec"
	"path/filepath"

	tea "charm.land/bubbletea/v2"
	"github.com/procris/ProjectHub/internal/application"
	. "github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/i18n"
	"github.com/procris/ProjectHub/internal/lease"
)

func (m *Model) pickAgentTask(p *Project) {
	tasks := p.Filter("all")
	var names []string
	for _, q := range tasks {
		names = append(names, q.Title+" · "+q.ID)
	}
	m.menu(i18n.T("Choose a task"), names, func(i int) tea.Cmd {
		m.modal = nil
		m.handoff(p, &tasks[i])
		return nil
	})
}

func (m *Model) agentChooser(p *Project) {
	task := i18n.T("Run a task with the agent")
	if len(p.Tasks) == 0 {
		task += " · " + i18n.T("Add a task first")
	}
	m.menu(i18n.T("Agent"), []string{task, i18n.T("Open OpenCode in a repository")}, func(i int) tea.Cmd {
		if i == 0 {
			if len(p.Tasks) == 0 {
				m.modal.err = i18n.T("Add a task first")
				return nil
			}
			prev := m.modal
			m.pickAgentTask(p)
			m.modal.prev = prev
			return nil
		}
		return m.interactiveRepos(p)
	})
}

func sourceLabel(r Repo) string {
	branch := r.Branch
	if r.WithoutGit() {
		branch = i18n.T("No Git")
	}
	return r.Title + " · " + branch + " · " + r.Dir
}

func interactiveProblem(r Repo) string {
	if !filepath.IsAbs(r.Dir) || r.Head == "" && (!r.WithoutGit() || r.Problem != "") {
		if r.Problem != "" {
			return r.Problem
		}
		return i18n.T("Repository directory unavailable")
	}
	return ""
}

func (m *Model) interactiveRepos(p *Project) tea.Cmd {
	prev := m.modal
	repos := p.Active()
	switch {
	case len(repos) == 0:
		m.menu(i18n.T("Choose repository"), []string{i18n.T("Add repository")}, func(int) tea.Cmd {
			menu := m.modal
			m.editRepo(p, nil)
			m.modal.prev = menu
			return nil
		})
	case len(repos) == 1 && interactiveProblem(repos[0]) == "":
		return m.openInteractive(p, repos[0])
	default:
		var rows []string
		for _, r := range repos {
			row := sourceLabel(r)
			if problem := interactiveProblem(r); problem != "" {
				row = r.Title + " · " + problem
			}
			rows = append(rows, row)
		}
		m.menu(i18n.T("Choose repository"), rows, func(i int) tea.Cmd {
			if problem := interactiveProblem(repos[i]); problem != "" {
				m.modal.err = problem
				return nil
			}
			return m.openInteractive(p, repos[i])
		})
	}
	m.modal.prev = prev
	return nil
}

func (m *Model) openInteractive(p *Project, r Repo) tea.Cmd {
	cmd, err := (application.OpenCode{}).Interactive(m.ctx, r.Dir)
	if err != nil {
		if m.modal == nil {
			return m.notify(err.Error())
		}
		return m.bad(err)
	}
	m.details("OpenCode", cmd.Path, r.Dir)
	app, ctx := m.app, m.ctx
	var held *lease.Lease
	var session *exec.Cmd
	return m.async(func() error {
		var err error
		session, held, err = app.BeginInteractive(ctx, p, r, cmd.Path)
		return err
	}, func() tea.Cmd {
		m.modal.wait = true
		return tea.ExecProcess(session, func(err error) tea.Msg {
			held.Release()
			return result{after: func() tea.Cmd { return m.finishInteractive(err) }}
		})
	})
}

func (m *Model) finishInteractive(err error) tea.Cmd {
	m.modal = nil
	m.deferred = nil
	status := runStatus(AgentRun{Status: "success"})
	var exit *exec.ExitError
	switch {
	case errors.As(err, &exit):
		status = runStatus(AgentRun{Status: "failed"}) + " · " + f(i18n.T("Exit code: %d"), exit.ExitCode())
		if exit.ExitCode() < 0 || exit.ExitCode() == 130 {
			status = runStatus(AgentRun{Status: "interrupted"})
		}
	case err != nil:
		status = runStatus(AgentRun{Status: "launch_failed"}) + " · " + err.Error()
	}
	return tea.Batch(m.notify(status), m.scan())
}
