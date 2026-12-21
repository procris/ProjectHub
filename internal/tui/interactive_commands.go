package tui

import (
	tea "charm.land/bubbletea/v2"
	"errors"
	"github.com/procris/ProjectHub/internal/actions"
	"github.com/procris/ProjectHub/internal/command"
	"github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/i18n"
	"github.com/procris/ProjectHub/internal/terminal"
	"slices"
)

type promptDone struct {
	preview *dialog
	err     error
}

// Interactive actions own the screen or a separate terminal. Keep each
// project's preview and risk checks, and advance only after completion.
func (m *Model) interactiveTargets(e command.Entry, targets []domain.BatchTarget, palette *dialog) {
	var labels []string
	for _, t := range targets {
		labels = append(labels, t.Project+" · "+e.Title)
	}
	m.menu(e.Key, labels, func(i int) tea.Cmd {
		t := targets[i]
		p := m.app.Load().Find(t.Project)
		if p == nil || p.Invalid || p.Stage == "archived" || p.Hash != t.ProjectHash {
			return m.bad(errors.New("BATCH_DRIFT"))
		}
		for _, current := range m.app.Commands.List(p) {
			if current.Key == e.Key && current.Hash == e.Hash && current.Problem == "" {
				m.interactivePreview(command.Request{Project: t.Project, Name: e.Key}, current, m.modal, "interactive")
				return nil
			}
		}
		return m.bad(errors.New("COMMAND_DRIFT"))
	})
	m.modal.prev = palette
	m.modal.nextTarget = true
}

func (m *Model) nextInteractiveTarget(parent *dialog) {
	if parent == nil || !parent.nextTarget {
		return
	}
	parent.idx++
	if parent.idx < len(parent.lines) {
		m.modal = parent
		parent.choose(parent.idx)
	}
}

func (m *Model) interactivePreview(q command.Request, e command.Entry, parent *dialog, mode string) {
	p := m.C.Find(q.Project)
	x, err := m.app.Commands.InteractivePlan(q, mode, "")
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
		profile, profileErr := terminal.ResolveProfile(x.Profile)
		if profileErr != nil {
			err = profileErr
			profile = profileErr.Error()
		} else if x.Profile == "" {
			x.Profile = profile
			profile = i18n.T("Automatic") + " → " + profile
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
				m.interactivePreview(q, e, parent, mode)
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
				m.interactivePreview(q, e, parent, []string{"interactive", "run"}[i])
				return nil
			})
			m.modal.prev = d
			return nil
		}
		d.actions["t"] = func() tea.Cmd {
			profiles, labels := terminalChoices()
			m.menu(i18n.T("Terminal profile"), labels, func(i int) tea.Cmd {
				if _, err := terminal.ResolveProfile(profiles[i]); err != nil {
					return m.bad(err)
				}
				if err := m.app.Commands.SetProfile(profiles[i]); err != nil {
					return m.bad(err)
				}
				m.interactivePreview(q, e, parent, mode)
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
	}
	if err != nil {
		return
	}
	d.hint = i18n.T("L Run") + " · " + d.hint
	run := func() tea.Cmd {
		service, ctx := m.app.Commands, m.ctx
		if x.Action == "" {
			m.modal = nil
			m.prompts++
			return func() tea.Msg {
				prepared, err := service.InteractivePlan(q, mode, x.Pin)
				if err == nil && (prepared.Dir != x.Dir || prepared.Prompt != x.Prompt || prepared.Executable != x.Executable || x.Profile != "" && prepared.Profile != x.Profile) {
					err = errors.New("COMMAND_DRIFT")
				}
				if err == nil {
					_, err = service.ConfirmInteractive(ctx, prepared)
				}
				return promptDone{d, err}
			}
		}
		return m.async(func() error { _, err := service.ConfirmInteractive(ctx, x); return err }, func() tea.Cmd {
			m.modal = nil
			m.deferred = nil
			if x.Action == "create task" || x.Action == "create workspace-task" {
				m.nextInteractiveTarget(parent)
				return tea.Batch(m.notify(i18n.T("Saved")+" · "+x.ID), m.scan())
			}
			a, _ := actions.Lookup(x.Action)
			return m.dispatchAction(a, x.Args, q.Project)
		})
	}
	d.actions["l"] = func() tea.Cmd {
		if x.Action == "" && command.Dangerous(x.Prompt) {
			m.confirm(i18n.T("Potentially dangerous action"), x.Dir+"\n"+x.Prompt, run)
			return nil
		}
		return run()
	}
}

func terminalChoices() ([]string, []string) {
	profiles := []string{""}
	auto := i18n.T("Unavailable")
	if name, err := terminal.ResolveProfile(""); err == nil {
		auto = name
	}
	labels := []string{i18n.T("Automatic") + " → " + auto}
	var missing []string
	for _, name := range terminal.Profiles() {
		if _, err := terminal.ResolveProfile(name); err != nil {
			missing = append(missing, name)
			continue
		}
		profiles = append(profiles, name)
		labels = append(labels, name+" · "+i18n.T("Available"))
	}
	for _, name := range missing {
		profiles = append(profiles, name)
		labels = append(labels, name+" · "+i18n.T("Unavailable"))
	}
	return profiles, labels
}
