package tui

import (
	tea "charm.land/bubbletea/v2"
	"github.com/procris/ProjectHub/internal/actions"
	"github.com/procris/ProjectHub/internal/command"
	"github.com/procris/ProjectHub/internal/i18n"
	"github.com/procris/ProjectHub/internal/terminal"
	"slices"
	"strings"
)

type promptDone struct {
	preview *dialog
	err     error
}

func (m *Model) interactivePreview(q command.Request, e command.Entry, parent *dialog, mode, pin string) {
	p := m.C.Find(q.Project)
	x, err := m.app.Commands.InteractivePlan(q, mode, pin)
	lines := []string{p.Title + " · " + p.ID + " · " + e.Key}
	if e.Repo != "" {
		lines = append(lines, e.Repo)
	} else {
		lines = append(lines, q.Repos...)
	}
	if x.Dir != "" {
		lines = append(lines, x.Dir)
	}
	if err != nil {
		msg := err.Error()
		switch msg {
		case "PROGRAM_UNAVAILABLE":
			msg = i18n.T("OpenCode unavailable. Check PATH and executable permissions")
		case "SELECT_REPOSITORY":
			msg = i18n.T("Choose a repository with R")
		case "INVALID_CWD":
			msg = i18n.T("Check the working directory and machine roots")
		default:
			msg = i18n.T(msg)
		}
		lines = append(lines, msg)
	} else if x.Action != "" {
		lines = append(lines, x.Action)
		var keys []string
		for k := range x.Args {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		for _, k := range keys {
			lines = append(lines, k+": "+x.Args[k])
		}
	} else {
		profile := x.Profile
		if profile == "" {
			profile = i18n.T("Automatic")
		}
		lines = append(lines, "OpenCode · "+mode+" · "+profile, x.Executable, x.Pin, i18n.T("Local processes may see arguments. OpenCode may send prompts to its provider. Never include secrets."), x.Prompt)
	}
	m.details(i18n.T("Preview")+" · "+e.Title, lines...)
	d := m.modal
	d.prev = parent
	d.hint = i18n.T("R Repository · E Edit")
	d.actions = map[string]func() tea.Cmd{
		"e": func() tea.Cmd { m.editCommand(p, e); m.modal.prev = d; return nil },
		"r": func() tea.Cmd {
			repos := p.Active()
			var names []string
			for _, r := range repos {
				names = append(names, r.Title+" · "+r.ID)
			}
			m.menu(i18n.T("Choose repository"), names, func(i int) tea.Cmd {
				q.Repos = []string{repos[i].ID}
				m.interactivePreview(q, e, parent, mode, "")
				return nil
			})
			m.modal.prev = d
			return nil
		},
	}
	if e.Def.Executor == "prompt" {
		d.hint = i18n.T("R Repo · E Edit · M Mode · T Terminal")
		d.actions["m"] = func() tea.Cmd {
			m.menu("OpenCode", []string{i18n.T("Interactive session"), i18n.T("Run · noninteractive · Enter to close")}, func(i int) tea.Cmd {
				m.interactivePreview(q, e, parent, []string{"interactive", "run"}[i], "")
				return nil
			})
			m.modal.prev = d
			return nil
		}
		d.actions["t"] = func() tea.Cmd {
			profiles := append([]string{""}, terminal.Profiles()...)
			labels := slices.Clone(profiles)
			labels[0] = i18n.T("Automatic")
			m.menu(i18n.T("Terminal profile"), labels, func(i int) tea.Cmd {
				if err := m.app.Commands.SetProfile(profiles[i]); err != nil {
					return m.bad(err)
				}
				m.interactivePreview(q, e, parent, mode, "")
				return nil
			})
			screen := m.modal
			screen.prev = d
			screen.hint = i18n.T("T Test profile")
			screen.actions["t"] = func() tea.Cmd {
				name := profiles[screen.idx]
				return m.async(func() error { return terminal.Test(m.ctx, name) }, func() tea.Cmd { return m.notify(i18n.T("Terminal test completed")) })
			}
			return nil
		}
		if err == nil && pin == "" {
			d.hint = "L " + i18n.T("Check support") + " · " + d.hint
			d.actions["l"] = func() tea.Cmd {
				m.confirm(i18n.T("Trust this executable for a help check?"), x.Executable+"\n"+x.Pin+"\n"+mode, func() tea.Cmd {
					m.interactivePreview(q, e, parent, mode, x.Pin)
					return nil
				})
				return nil
			}
			return
		}
	}
	if err != nil {
		return
	}
	d.hint = i18n.T("L Run") + " · " + d.hint
	d.actions["l"] = func() tea.Cmd {
		m.confirm(i18n.T("Confirm command"), strings.Join(lines, "\n"), func() tea.Cmd {
			service, ctx := m.app.Commands, m.ctx
			if x.Action == "" {
				m.modal = nil
				m.notice = i18n.T("Launching separate terminal") + " · " + x.ID
				return func() tea.Msg { _, err := service.ConfirmInteractive(ctx, x); return promptDone{d, err} }
			}
			return m.async(func() error { _, err := service.ConfirmInteractive(ctx, x); return err }, func() tea.Cmd {
				m.modal = nil
				m.deferred = nil
				if x.Action == "create task" || x.Action == "create workspace-task" {
					return tea.Batch(m.notify(i18n.T("Saved")+" · "+x.ID), m.scan())
				}
				a, _ := actions.Lookup(x.Action)
				return m.dispatchAction(a, x.Args, q.Project)
			})
		})
		return nil
	}
}
