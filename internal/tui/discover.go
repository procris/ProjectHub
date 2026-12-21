package tui

import (
	tea "charm.land/bubbletea/v2"
	"context"
	"errors"
	"github.com/procris/ProjectHub/internal/application"
	. "github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/i18n"
	"github.com/procris/ProjectHub/internal/portfolio"
	"maps"
	"slices"
	"strconv"
	"strings"
)

func (m *Model) discoveryForm() {
	roots := slices.Sorted(maps.Keys(m.C.Machine.Roots))
	if len(roots) == 0 {
		m.details(i18n.T("Discover projects"), i18n.T("S Settings → Machine roots"))
		return
	}
	m.form(i18n.T("Discover projects"), []string{i18n.T("Root IDs (comma separated)"), i18n.T("Maximum depth"), i18n.T("Exclude patterns")}, []string{roots[0], strconv.Itoa(portfolio.Defaults().Depth), ""}, func(v []string) tea.Cmd {
		depth, e := strconv.Atoi(v[1])
		if e != nil || depth < 1 || depth > portfolio.Defaults().Depth {
			return m.bad(errors.New("Invalid depth"))
		}
		app := m.app
		return m.portfolioPreview(func(ctx context.Context) (func(), error) {
			plan, e := app.Discover(ctx, patterns(v[0]), depth, patterns(v[2]))
			return func() { m.discoveryChoices(plan, m.modal, map[string]application.Registration{}, 0) }, e
		})
	})
	m.modal.multiChoices(0, roots)
	var depths []string
	for i := 1; i <= portfolio.Defaults().Depth; i++ {
		depths = append(depths, strconv.Itoa(i))
	}
	m.modal.choices(1, depths...)
}

func (m *Model) discoveryChoices(plan application.Discovery, parent *dialog, selected map[string]application.Registration, idx int) {
	var lines []string
	var changes []application.Registration
	highlights := map[int]int{}
	for _, c := range plan.Candidates {
		r, ok := selected[c.Path]
		line := "  " + c.Title + " · " + c.Path
		if ok {
			name := "✓ " + registrationTitle(r, c)
			highlights[len(lines)] = width(Safe(name))
			line = name + " · " + c.Path
			changes = append(changes, r)
		}
		if !c.Selectable {
			line = "— " + line
		}
		lines = append(lines, line)
	}
	lines = append(lines, i18n.T("Inspect scan"), i18n.T("Add projects"))
	m.menu(i18n.T("Discover projects"), lines, func(i int) tea.Cmd {
		menu := m.modal
		if i == len(plan.Candidates)+1 {
			if len(changes) == 0 {
				return m.bad(errors.New("Select a repository"))
			}
			app, ctx := m.app, m.ctx
			m.confirm(i18n.T("Add projects"), "", func() tea.Cmd {
				return m.write(func() error { return app.Register(ctx, plan, changes) })
			})
			m.modal.lines, m.modal.emphasis = registrationSummary(plan, changes)
			return nil
		}
		if i == len(plan.Candidates) || !plan.Candidates[i].Selectable {
			m.details(i18n.T("Inspect scan"))
			m.modal.lines, m.modal.emphasis = scanSummary(plan)
			m.modal.prev = menu
			return nil
		}
		c := plan.Candidates[i]
		r, exists := selected[c.Path]
		if !exists {
			key := "repo-" + Seal(c.Path)[:8]
			r = application.Registration{Path: c.Path, Project: key, Title: c.Title, Repo: key, Stage: "active"}
		}
		m.form(c.Path, []string{i18n.T("Project ID (same ID groups repos)"), i18n.T("Project title"), i18n.T("Stage"), i18n.T("Tags"), i18n.T("Repository ID")}, []string{r.Project, r.Title, r.Stage, strings.Join(r.Tags, ", "), r.Repo}, func(v []string) tea.Cmd {
			if !ID(v[0]) || !ID(v[4]) {
				return m.bad(errors.New("Invalid ID"))
			}
			r.Project, r.Title, r.Stage, r.Tags, r.Repo = v[0], v[1], v[2], patterns(v[3]), v[4]
			if p := m.C.Find(r.Project); p != nil {
				r.Title, r.Stage, r.Tags = p.Title, p.Stage, p.Tags
			} else {
				for _, other := range changes {
					if other.Project == r.Project && other.Path != r.Path {
						r.Title, r.Stage, r.Tags = other.Title, other.Stage, other.Tags
						break
					}
				}
			}
			selected[c.Path] = r
			m.discoveryChoices(plan, parent, selected, i)
			return nil
		})
		m.modal.prev = menu
		m.modal.hint = i18n.T("Ctrl+G Group or attach · Ctrl+D Exclude")
		d := m.modal
		d.actions["ctrl+d"] = func() tea.Cmd { delete(selected, c.Path); m.discoveryChoices(plan, parent, selected, i); return nil }
		d.actions["ctrl+g"] = func() tea.Cmd {
			names := map[string]string{}
			for _, p := range m.C.Projects {
				if p.Stage != "archived" {
					names[p.ID] = p.Title
				}
			}
			for _, other := range changes {
				names[other.Project] = other.Title
			}
			keys := slices.Sorted(maps.Keys(names))
			options := []string{i18n.T("Create a new project")}
			for _, id := range keys {
				options = append(options, id+" · "+names[id])
			}
			m.menu(i18n.T("Group or attach"), options, func(j int) tea.Cmd {
				m.modal = d
				if j == 0 {
					base := "repo-" + Seal(c.Path)[:8]
					key := base
					for n := 2; ; n++ {
						_, used := names[key]
						if !used && m.C.Find(key) == nil {
							break
						}
						key = f("%s-%d", base, n)
					}
					d.fields[0].input.SetValue(key)
					d.fields[1].input.SetValue(c.Title)
					d.fields[2].input.SetValue("active")
					d.fields[3].input.SetValue("")
					d.focus(1)
					return nil
				}
				d.fields[0].input.SetValue(keys[j-1])
				d.fields[1].input.SetValue(names[keys[j-1]])
				return nil
			})
			m.modal.prev = d
			return nil
		}
		return nil
	})
	m.modal.prev = parent
	m.modal.idx = idx
	m.modal.emphasis = highlights
	m.modal.hint = i18n.T("Enter Configure · End → Enter Add projects · Esc Back")
}

func registrationTitle(r application.Registration, c application.Candidate) string {
	if r.Title != "" {
		return r.Title
	}
	return c.Title
}

func candidateLines(c application.Candidate) []string {
	kind := i18n.T("Repository")
	if c.Kind == "unversioned" {
		kind += " · " + i18n.T("No Git")
	}
	lines := []string{kind + ": " + c.Path}
	if len(c.Languages) > 0 {
		lines = append(lines, i18n.T("Stack")+": "+strings.Join(c.Languages, ", "))
	}
	return lines
}

// Use the same registrations as Register. A project may own several paths.
func registrationSummary(plan application.Discovery, changes []application.Registration) ([]string, map[int]int) {
	candidates := map[string]application.Candidate{}
	for _, c := range plan.Candidates {
		candidates[c.Path] = c
	}
	groups := map[string][]application.Registration{}
	var ids, lines []string
	for _, r := range changes {
		if len(groups[r.Project]) == 0 {
			ids = append(ids, r.Project)
		}
		groups[r.Project] = append(groups[r.Project], r)
	}
	highlights := map[int]int{}
	for _, id := range ids {
		if len(lines) > 0 {
			lines = append(lines, "")
		}
		r := groups[id][0]
		name := registrationTitle(r, candidates[r.Path])
		highlights[len(lines)] = width(Safe(name))
		status := i18n.T("New project")
		if plan.Hashes[id] != "" {
			status = i18n.T("Existing project") + " · " + id
		}
		lines = append(lines, name+" · "+status)
		if r.Stage != "" && r.Stage != "active" {
			lines = append(lines, i18n.T("Stage")+": "+label(r.Stage))
		}
		if len(r.Tags) > 0 {
			lines = append(lines, i18n.T("Tags")+": "+strings.Join(r.Tags, ", "))
		}
		for _, entry := range groups[id] {
			lines = append(lines, candidateLines(candidates[entry.Path])...)
		}
	}
	return lines, highlights
}

func scanSummary(plan application.Discovery) ([]string, map[int]int) {
	var lines []string
	highlights := map[int]int{}
	for _, c := range plan.Candidates {
		if len(lines) > 0 {
			lines = append(lines, "")
		}
		highlights[len(lines)] = width(Safe(c.Title))
		lines = append(lines, c.Title)
		lines = append(lines, candidateLines(c)...)
		if c.Owner != "" {
			lines = append(lines, i18n.T("Project")+": "+c.Owner)
		}
		if c.Ref != "" {
			lines = append(lines, i18n.T("Branch")+": "+c.Ref)
		}
		if c.Reason != "" && c.Reason != "MANIFEST" && c.Reason != "GIT_ROOT" {
			lines = append(lines, c.Reason)
		}
		if len(c.Evidence) > 0 {
			lines = append(lines, i18n.T("Files")+": "+strings.Join(c.Evidence, ", "))
		}
	}
	if len(plan.Diagnostics) > 0 {
		lines = append(lines, i18n.T("Diagnostics")+":")
		lines = append(lines, plan.Diagnostics...)
	}
	if len(lines) == 0 {
		lines = []string{i18n.T("No records")}
	}
	return lines, highlights
}
