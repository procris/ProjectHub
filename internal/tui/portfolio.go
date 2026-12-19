package tui

import (
	tea "charm.land/bubbletea/v2"
	"context"
	. "github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/i18n"
	"github.com/procris/ProjectHub/internal/portfolio"
	"maps"
	"slices"
	"strconv"
	"strings"
)

type portfolioUI struct {
	index                 portfolio.Index
	epoch                 int
	cancelIndex           context.CancelFunc
	indexing, needIndex   bool
	queryError, lastQuery string
	pendingSelection      string
}
type indexReady struct {
	epoch int
	index portfolio.Index
}

func (m *Model) invalidateIndex() {
	if m.page == "" && m.selected != "" {
		m.pendingSelection = m.selected
	}
	if m.cancelIndex != nil {
		m.cancelIndex()
	}
	m.epoch++
	m.needIndex = true
	m.index = portfolio.Index{Cache: m.index.Cache}
}
func (m *Model) refreshIndex(full bool) tea.Cmd {
	if full {
		m.invalidateIndex()
		m.index = portfolio.Index{}
	}
	m.needIndex = false
	m.indexing = true
	ctx, cancel := context.WithCancel(m.ctx)
	m.cancelIndex = cancel
	epoch, old := m.epoch, m.index
	c := Catalog{Machine: m.C.Machine}
	c.Machine.Roots = maps.Clone(c.Machine.Roots)
	c.Machine.DocumentGrants = maps.Clone(c.Machine.DocumentGrants)
	for _, p := range m.C.Projects {
		copy := *p
		copy.Repos = slices.Clone(p.Repos)
		copy.Resources = slices.Clone(p.Resources)
		c.Projects = append(c.Projects, &copy)
	}
	return func() tea.Msg {
		defer cancel()
		lim := portfolio.Defaults()
		x := portfolio.Refresh(ctx, c, old, lim)
		if ctx.Err() == nil {
			x.ReadDocuments(ctx, c, lim)
		}
		return indexReady{epoch, x}
	}
}
func (m *Model) acceptIndex(msg indexReady) {
	if msg.epoch != m.epoch {
		return
	}
	m.remember()
	if m.page == "" && m.selected == "" {
		m.selected = m.pendingSelection
	}
	m.pendingSelection = ""
	m.index = msg.index
	m.indexing = false
	m.restore()
}
func validateStage(raw, filter string) error { _, e := portfolio.Parse(raw, filter); return e }
func (m *Model) validateQuery() {
	if e := validateStage(m.query, m.filter); e != nil {
		m.queryError = e.Error()
		return
	}
	m.lastQuery = m.query
	m.queryError = ""
}
func (m *Model) report() portfolio.Report {
	raw := m.query
	if m.queryError != "" {
		raw = m.lastQuery
	}
	q, e := portfolio.Parse(raw, m.filter)
	if e != nil {
		return portfolio.Report{}
	}
	return q.Search(m.C, m.index, m.filter, "")
}
func (m *Model) matches() []*Project {
	r := m.report()
	out := make([]*Project, 0, r.Count)
	i := 0
	for _, p := range m.C.Projects {
		if i < len(r.Results) && r.Results[i].ID == p.ID {
			out = append(out, p)
			i++
		}
	}
	return out
}
func matchLine(r portfolio.Report, i int) string {
	if i < len(r.Results) && len(r.Results[i].Matches) > 0 {
		return portfolio.Describe(r.Results[i].Matches[0])
	}
	return ""
}
func (m *Model) guided() {
	q, _ := portfolio.Parse(m.query, "")
	keys := []string{"lang", "framework", "dep", "version", "repo", "stage", "tag", "text", ""}
	labels := append([]string(nil), keys...)
	labels[8] = i18n.T("Metadata phrase")
	m.form(i18n.T("Stack and text filters"), labels, []string{q.Language, q.Framework, q.Dependency, q.Version, q.Repo, q.Stage, strings.Join(q.Tags, ","), q.Text, q.Phrase}, func(v []string) tea.Cmd {
		var parts []string
		for i, val := range v {
			val = strings.TrimSpace(val)
			if val == "" {
				continue
			}
			if i == 8 {
				parts = append(parts, strconv.Quote(val))
				continue
			}
			if keys[i] == "tag" {
				for _, tag := range patterns(val) {
					parts = append(parts, "tag:"+strconv.Quote(tag))
				}
				continue
			}
			parts = append(parts, keys[i]+":"+strconv.Quote(val))
		}
		raw := strings.Join(parts, " ")
		if e := validateStage(raw, m.filter); e != nil {
			return m.bad(e)
		}
		m.remember()
		m.query = raw
		m.validateQuery()
		m.modal = nil
		m.restore()
		return nil
	})
	d := m.modal
	d.hint = i18n.T("Ctrl+V Versions · Ctrl+S Apply")
	d.actions["ctrl+v"] = func() tea.Cmd {
		choices := []string{"3.x", "3.2.x", "3.2.5", "unknown", ""}
		m.menu(i18n.T("Version"), choices, func(i int) tea.Cmd { d.fields[3].input.SetValue(choices[i]); m.modal = d; return nil })
		m.modal.prev = d
		return nil
	}
}
func (m *Model) why() {
	report := m.report()
	var lines []string
	var hits []portfolio.Evidence
	add := func(line string, e portfolio.Evidence) { lines = append(lines, line); hits = append(hits, e) }
	if m.row < len(report.Results) {
		r := report.Results[m.row]
		for _, e := range r.Matches {
			add(portfolio.Describe(e), e)
		}
		for _, hint := range r.Hints {
			add(i18n.T("Starter hint")+": "+hint, portfolio.Evidence{})
		}
	}
	for _, u := range report.Unresolved {
		for _, e := range u.Matches {
			add("? "+u.ID+" "+portfolio.Describe(e), e)
		}
	}
	for _, problem := range report.Coverage.Unavailable {
		add(problem, portfolio.Evidence{})
	}
	m.menu(i18n.T("Why matched?"), lines, func(i int) tea.Cmd {
		e := hits[i]
		parent := m.modal
		m.details(i18n.T("Why matched?"), lines[i], e.Project, e.Excerpt, e.Declared, e.Confidence, e.Freshness, strings.Join(e.Supporting, ", "), e.Hash)
		m.modal.prev = parent
		if e.Resource != "" {
			m.modal.hint = i18n.T("O Open")
			m.modal.actions = map[string]func() tea.Cmd{"o": func() tea.Cmd {
				c, err := m.app.ReadOnly()
				if err != nil {
					return m.bad(err)
				}
				p := c.Find(e.Project)
				if p == nil {
					return m.bad(errReload)
				}
				file, err := portfolio.DocumentHit(p, c.Machine, e)
				if err != nil {
					return m.bad(err)
				}
				return m.open(file)
			}}
		}
		return nil
	})
}
func (m *Model) actions() {
	m.menu(i18n.T("Catalog actions"), []string{i18n.T("Stack and text filters"), i18n.T("Why matched?"), i18n.T("Document permissions"), i18n.T("Rebuild index"), i18n.T("Discover projects"), i18n.T("Resume project"), i18n.T("Import tasks from Backlog.md…"), i18n.T("Resume threshold"), i18n.T("Workspace tasks"), i18n.T("Select projects"), i18n.T("Batches")}, func(i int) tea.Cmd {
		parent := m.modal
		switch i {
		case 0:
			m.guided()
		case 1:
			m.why()
		case 2:
			m.permissions()
		case 3:
			m.modal = nil
			return m.refreshIndex(true)
		case 4:
			m.discoveryForm()
		case 5:
			return m.resume()
		case 6:
			m.importIntro()
		case 7:
			m.resumeSettings()
		case 8:
			m.workspaceTasks("")
		case 9:
			m.modal = nil
			m.selectProjects()
			return nil
		case 10:
			m.batches("")
		}
		if m.modal != nil && m.modal != parent {
			m.modal.prev = parent
		}
		return nil
	})
}
func (m *Model) permissions() {
	type item struct{ key, path, hash string }
	var choices []item
	var lines []string
	grants := maps.Clone(m.C.Machine.DocumentGrants)
	if grants == nil {
		grants = map[string]string{}
	}
	for _, p := range m.C.Projects {
		for _, d := range p.Docs() {
			if d.Type == "url" {
				continue
			}
			key := portfolio.GrantKey(p.ID, d.ID)
			path, hash, e := portfolio.Scope(d, m.C.Machine.Roots)
			if e != nil && grants[key] == "" {
				continue
			}
			choices = append(choices, item{key, path, hash})
			lines = append(lines, mark(grants[key] != "")+p.Title+" · "+d.Title+" · "+key)
		}
	}
	m.menu(i18n.T("Document permissions"), lines, func(i int) tea.Cmd {
		choice := choices[i]
		machine := m.C.Machine
		if grants[choice.key] != "" {
			delete(grants, choice.key)
		} else {
			grants[choice.key] = choice.hash
		}
		machine.DocumentGrants = grants
		m.invalidateIndex()
		m.needIndex = false
		m.indexing = false
		return m.write(func() error { return m.app.Save(&machine) })
	})
	if len(choices) > 0 {
		m.modal.describe = func(i int) string {
			choice := choices[i]
			action := "Allow document search"
			if grants[choice.key] != "" {
				action = "Revoke document search"
			}
			lim := portfolio.Defaults()
			return i18n.T(action) + " · " + choice.path + "\n" + f(i18n.T("Local text only · %d bytes/file · %d pages · hidden files and links excluded"), lim.Document, lim.Pages)
		}
	}
}
