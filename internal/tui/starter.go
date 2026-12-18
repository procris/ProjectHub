package tui

import (
	tea "charm.land/bubbletea/v2"
	"github.com/procris/ProjectHub/internal/command"
	. "github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/i18n"
	"github.com/procris/ProjectHub/internal/storage/markdown"
	"maps"
	"slices"
	"strings"
)

func (m *Model) newStarter() {
	m.form(i18n.T("New from projects"), []string{i18n.T("Title"), i18n.T("Existing repository (optional)"), i18n.T("Next step"), "*" + i18n.T("Description")}, []string{"", "", "", ""}, func(v []string) tea.Cmd {
		now := m.stamp()
		p := Project{Meta: Meta{Doc: markdown.Fresh("project"), Title: v[0], Created: now, Updated: now}, Next: v[2], Stage: "active"}
		p.Body = v[3]
		s := Starter{}
		if v[1] != "" {
			s.Repo = "main"
			p.Repos = []Repo{{ID: s.Repo, Title: p.Title, Path: v[1], Ref: "refs/heads/main"}}
		}
		if e := Validate(p.Doc, &p); e != nil {
			return m.bad(e)
		}
		m.compose(p, s)
		return nil
	})
}
func (m *Model) compose(p Project, s Starter) {
	var lines []string
	for _, row := range s.Inputs {
		lines = append(lines, row.Link.Source+" · "+row.Link.Label(false)+" → "+row.Link.Destination)
	}
	lines = append(lines, i18n.T("Add source"), i18n.T("Preview"))
	m.menu(p.Title, lines, func(i int) tea.Cmd {
		if i > len(s.Inputs) {
			return m.previewStarter(p, s)
		}
		input := Input{Link: Link{Consumer: p.ID, Mode: "track", Choice: "pending", Watch: Watch{Kind: "branch", Ref: "refs/heads/main"}, Destination: "src", Type: "library"}}
		if i < len(s.Inputs) {
			input = s.Inputs[i]
		}
		parent := m.modal
		m.linkForm(&p, input.Link, false, func(l Link) tea.Cmd {
			input.Link = l
			m.form(i18n.T("Source hints"), []string{i18n.T("Purpose"), i18n.T("Technology"), i18n.T("Version"), i18n.T("Module")}, []string{l.Body, input.Technology, input.Version, input.Module}, func(v []string) tea.Cmd {
				input.Purpose = v[0]
				input.Technology = v[1]
				input.Version = v[2]
				input.Module = v[3]
				if i == len(s.Inputs) {
					s.Inputs = append(s.Inputs, input)
				} else {
					s.Inputs[i] = input
				}
				m.compose(p, s)
				return nil
			})
			m.modal.prev = parent
			return nil
		})
		m.modal.prev = parent
		return nil
	})
	d := m.modal
	d.hint = i18n.T("Enter Edit   U Up   D Down   X Remove   P Preview")
	d.actions["p"] = func() tea.Cmd { return m.previewStarter(p, s) }
	for _, k := range []string{"u", "d", "x"} {
		d.actions[k] = func() tea.Cmd {
			i := d.idx
			if i >= len(s.Inputs) {
				return nil
			}
			if k == "x" {
				s.Inputs = slices.Delete(s.Inputs, i, i+1)
			} else {
				j := i - 1
				if k == "d" {
					j = i + 1
				}
				if j >= 0 && j < len(s.Inputs) {
					s.Inputs[i], s.Inputs[j] = s.Inputs[j], s.Inputs[i]
					i = j
				}
			}
			m.compose(p, s)
			m.modal.idx = i
			return nil
		}
	}
}
func (m *Model) previewStarter(p Project, s Starter) tea.Cmd {
	parent := m.modal
	var next Starter
	return m.async(func() error { var e error; next, e = m.app.PreviewStarter(m.ctx, p, s); return e }, func() tea.Cmd {
		m.details(i18n.T("Preview")+" · "+i18n.T(next.State), strings.Split(next.Brief, "\n")...)
		d := m.modal
		d.prev = parent
		d.hint = i18n.T("F File decisions   S Save   Esc Back")
		d.actions = map[string]func() tea.Cmd{
			"f": func() tea.Cmd {
				return m.fileChoices(next, func(choices map[string]Choice) tea.Cmd {
					next.Choices = choices
					m.modal = parent
					return m.previewStarter(p, next)
				})
			},
			"s": func() tea.Cmd {
				m.confirm(i18n.T("Save starter"), next.Brief, func() tea.Cmd { return m.write(func() error { return m.app.SaveStarter(m.ctx, p, next) }) })
				return nil
			}}
		return nil
	})
}
func (m *Model) fileChoices(s Starter, apply func(map[string]Choice) tea.Cmd) tea.Cmd {
	parent := m.modal
	var keys, labels []string
	for _, q := range s.Conflicts {
		if strings.HasPrefix(q, "version:") {
			keys = append(keys, q)
			labels = append(labels, q)
		}
	}
	for _, file := range s.Files {
		keys = append(keys, file.Key())
		labels = append(labels, i18n.T(file.Kind)+" · "+Safe(file.Key())+" → "+Safe(file.Destination))
	}
	m.menu(i18n.T("File decisions"), labels, func(i int) tea.Cmd {
		key := keys[i]
		old := s.Choices[key]
		m.form(labels[i], []string{i18n.T("replace / remap / omit / manual / keep"), i18n.T("Destination"), i18n.T("Reason")}, []string{old.Action, old.Path, old.Reason}, func(v []string) tea.Cmd {
			choices := maps.Clone(s.Choices)
			if choices == nil {
				choices = map[string]Choice{}
			}
			if v[0] == "" {
				delete(choices, key)
			} else {
				choices[key] = Choice{Action: v[0], Path: v[1], Reason: v[2]}
			}
			m.modal = parent
			return apply(choices)
		})
		m.modal.prev = parent
		return nil
	})
	m.modal.prev = parent
	return nil
}
func (m *Model) savedStarters(p *Project) {
	var labels []string
	for _, s := range p.Starters {
		labels = append(labels, i18n.T(s.State)+" · "+s.ID)
	}
	m.menu(i18n.T("Starters"), labels, func(i int) tea.Cmd {
		s := p.Starters[i]
		m.details(s.ID, strings.Split(s.Brief, "\n")...)
		d := m.modal
		d.hint = i18n.T("T Create task   P Preview in OpenCode   F Prepare transfer")
		d.actions = map[string]func() tea.Cmd{
			"t": func() tea.Cmd {
				m.confirm(i18n.T("Create task"), s.Title, func() tea.Cmd { return m.write(func() error { _, e := m.app.StarterTask(p.ID, s.ID); return e }) })
				return nil
			},
			"p": func() tea.Cmd {
				if p.Task(s.ID) == nil || s.Repo == "" {
					m.details("OpenCode · "+i18n.T("Preview"), strings.Split(s.Brief, "\n")...)
					m.modal.prev = d
					return nil
				}
				draft, e := m.app.StarterDraft(m.ctx, p, s.ID)
				if e != nil {
					return m.bad(e)
				}
				m.modal = nil
				m.goPage(p, "4", 0)
				m.draft = draft
				m.agentRow = 0
				return nil
			},
			"f": func() tea.Cmd { return m.transferPreview(p.ID, "", s.ID, nil) }}
		return nil
	})
}
func (m *Model) transferPreview(project, link, starter string, choices map[string]Choice) tea.Cmd {
	q := command.Request{Project: project, Name: "transfer", Transfer: &command.Transfer{Link: link, Starter: starter, Choices: choices}}
	parent := m.modal
	var plan command.Plan
	return m.async(func() error { var e error; plan, e = m.app.Commands.Plan(m.ctx, q); return e }, func() tea.Cmd {
		m.details(i18n.T("Prepare transfer"), plan.Lines()...)
		d := m.modal
		d.prev = parent
		d.actions = map[string]func() tea.Cmd{}
		if link != "" {
			d.hint = i18n.T("F File decisions")
			d.actions["f"] = func() tea.Cmd {
				return m.fileChoices(*plan.Copy, func(c map[string]Choice) tea.Cmd { m.modal = parent; return m.transferPreview(project, link, "", c) })
			}
		}
		if len(plan.Blockers) == 0 {
			d.hint += " · " + i18n.T("L Run")
			d.actions["l"] = func() tea.Cmd { return m.startCommand(plan, "", "") }
		}
		return nil
	})
}
