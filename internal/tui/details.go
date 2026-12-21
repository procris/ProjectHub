package tui

import (
	tea "charm.land/bubbletea/v2"
	. "github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/gitcli"
	"github.com/procris/ProjectHub/internal/i18n"
	"github.com/procris/ProjectHub/internal/platform"
	"github.com/procris/ProjectHub/internal/storage/markdown"
	"slices"
	"strings"
	"time"
)

func (m *Model) object(p *Project, block int, id string, edit bool) {
	if block == 1 {
		if r := p.Repo(id); r != nil {
			if edit {
				m.editRepo(p, r)
			} else {
				m.repoDetail(p, *r)
			}
		}
		return
	}
	for _, d := range p.Docs() {
		if d.ID == id {
			if edit {
				m.editDoc(p, &d)
				return
			}
			m.details(d.Title, d.Type, d.Address, d.Path, d.Problem, "ID "+d.ID)
			m.modal.actions = map[string]func() tea.Cmd{"o": func() tea.Cmd { return m.open(d.Address) }, "e": func() tea.Cmd { m.editDoc(p, &d); return nil }, "d": func() tea.Cmd { m.unlink(p, 2, id); return nil }}
			m.modal.hint = i18n.T("O Open · E Edit · D Unlink")
			if d.Type == "directory" && !slices.ContainsFunc(p.Active(), func(r Repo) bool { return r.Path == d.Path }) {
				m.modal.hint += " · " + i18n.T("R Link as repository")
				m.modal.actions["r"] = func() tea.Cmd {
					parent := m.modal
					r := Repo{ID: markdown.Fresh("repo").ID, Title: d.Title, Path: d.Path, Unversioned: true}
					if dir, err := platform.Resolve(d.Path, m.C.Machine.Roots); err == nil {
						if _, err := gitcli.Evidence(m.ctx, dir, "root"); err == nil {
							if ref, err := gitcli.Evidence(m.ctx, dir, "branch"); err == nil && Ref(ref) {
								r.Ref, r.Unversioned = ref, false
							}
						}
					}
					m.repoForm(p, r, true)
					m.modal.prev = parent
					return nil
				}
			}
			return
		}
	}
}
func (m *Model) open(addr string) tea.Cmd {
	return m.async(func() error { return platform.Open(m.ctx, addr, nil) }, func() tea.Cmd { m.modal = nil; return m.scan() })
}
func (m *Model) repoDetail(p *Project, r Repo) {
	if r.Unversioned {
		lines := []string{i18n.T("No Git"), r.Path, r.Dir}
		if r.Problem != "" {
			lines = append(lines, r.Problem)
		}
		m.details(r.Title, lines...)
		m.modal.hint = i18n.T("O Open · E Edit · D Unlink")
		m.modal.actions = map[string]func() tea.Cmd{
			"o": func() tea.Cmd { return m.open(r.Dir) },
			"e": func() tea.Cmd { m.editRepo(p, p.Repo(r.ID)); return nil },
			"d": func() tea.Cmd { m.unlink(p, 1, r.ID); return nil },
		}
		return
	}
	lines := []string{gitStatus(r), worktreeStatus(r), releaseStatus(r)}
	lines = append(lines, unstagedLines(r)...)
	if r.Problem != "" {
		if r.Release.Enabled {
			lines = append(lines, state(r))
		}
		lines = append(lines, r.Problem)
	}
	tip := r.Prefix(r.Tip)
	if tip == "" {
		tip = i18n.T("Unavailable")
	}
	meta := map[int]int{}
	firstMeta := len(lines)
	lines = append(lines, "HEAD "+r.Branch+" "+r.Prefix(r.Head), i18n.T("Release ref")+" "+r.Ref+" "+tip,
		r.ID+" · "+r.Dir, r.Path, i18n.T("Checked ")+m.C.Checked.Local().Format(time.RFC3339))
	for i := firstMeta; i < len(lines); i++ {
		meta[i] = width(Safe(lines[i]))
	}
	if r.Release.Enabled {
		lines = append(lines, r.Release.Target+" · "+r.Release.Criterion)
		if r.Problem == "" && SHA(r.Last.SHA) && SHA(r.Tip) {
			meta[len(lines)] = width(r.Prefix(r.Last.SHA) + " → " + tip)
			lines = append(lines, r.Prefix(r.Last.SHA)+" → "+tip, Commits(r.Count)+" · "+i18n.Count(r.Files, "file", "files"))
		}
	}
	if r.Head != r.Tip && SHA(r.Head) && SHA(r.Tip) {
		lines = append(lines, i18n.T("Current HEAD differs from local ")+r.Local()+i18n.T(". Only the tracked branch is compared for releases."))
	}
	if !r.Last.Released.IsZero() {
		lines = append(lines, releaseFact(r), r.Last.SHA)
	}
	if len(r.Components) > 0 {
		lines = append(lines, r.Component.ID+" + "+strings.Join(r.Component.Include, ", ")+" − "+strings.Join(r.Component.Exclude, ", "))
		for _, change := range r.Paths {
			lines = append(lines, change.Kind+" "+change.Old+" → "+change.Path)
		}
	}
	rev, branch := r.Tip, r.Local()
	if !SHA(rev) {
		rev, branch = r.Head, r.Branch
	}
	if len(r.Log) > 0 {
		lines = append(lines, i18n.T("History ")+branch)
	}
	for _, c := range r.Log {
		meta[len(lines)] = width(r.Prefix(c.SHA))
		lines = append(lines, r.Prefix(c.SHA)+" "+c.Title)
	}
	m.details(r.Title, lines...)
	m.modal.meta = meta
	m.modal.hint = i18n.T("Ctrl+D Diagnose · O Folder · E Edit · D Unlink · L All commits")
	m.modal.actions = map[string]func() tea.Cmd{"o": func() tea.Cmd { return m.open(r.Dir) }, "e": func() tea.Cmd { m.editRepo(p, p.Repo(r.ID)); return nil }, "d": func() tea.Cmd { m.unlink(p, 1, r.ID); return nil }, "ctrl+d": func() tea.Cmd { m.diagnoseRepo(p, r); return nil }, "l": func() tea.Cmd {
		var log []Commit
		return m.async(func() error {
			var e error
			log, e = gitcli.History(m.ctx, r.Dir, rev)
			return e
		}, func() tea.Cmd {
			m.gitHistory(i18n.T("History ")+branch, log)
			return nil
		})
	}}
	if r.Release.Enabled {
		m.modal.hint += i18n.T(" · 2 Releases")
		m.modal.actions["2"] = func() tea.Cmd {
			m.modal = nil
			m.goPage(p, "2", slices.IndexFunc(tracked(p), func(q Repo) bool { return q.ID == r.ID }))
			return nil
		}
	}
}
func (m *Model) taskDetail(p *Project, t Task) {
	m.details(t.Title, t.ID+" · "+label(t.Status)+" · "+label(t.Priority), i18n.T("Repositories: ")+strings.Join(t.Repositories, ", "), i18n.T("Resources: ")+strings.Join(slicesNames(p, t.Resources), ", "), t.Body)
	d := m.modal
	d.lines = slices.Insert(d.lines, 1, t.Schedule(m.now))
	d.hint = i18n.T("R Reminder") + " · " + i18n.T("D Decisions")
	d.hint += " · " + i18n.T("H Runs")
	d.actions = map[string]func() tea.Cmd{"r": func() tea.Cmd { m.reminderMenu(p, t); return nil }}
	d.actions["h"] = func() tea.Cmd {
		var lines []string
		var runs []AgentRun
		for _, r := range p.Runs {
			if r.Task == t.ID {
				runs = append(runs, r)
				lines = append(lines, r.Start.Local().Format(time.RFC3339)+" · "+runStatus(r))
			}
		}
		m.menu(i18n.T("Agent runs"), lines, func(i int) tea.Cmd { m.showRun(p, runs[i], false); return nil })
		m.modal.prev = d
		return nil
	}
	d.actions["d"] = func() tea.Cmd {
		lines := []string{i18n.T("N New decision")}
		var ids []string
		for _, dec := range p.Decisions {
			if dec.Task == t.ID {
				lines = append(lines, dec.Title)
				ids = append(ids, dec.ID)
			}
		}
		m.menu(i18n.T("Decisions"), lines, func(i int) tea.Cmd {
			if i == 0 {
				m.newDecision(p, t.ID, "")
			} else {
				m.showDecision(p, ids[i-1])
			}
			return nil
		})
		m.modal.prev = d
		m.modal.actions["n"] = func() tea.Cmd { m.newDecision(p, t.ID, ""); return nil }
		return nil
	}
}
func (m *Model) helpDialog() {
	lines := []string{"ProjectHub 0.8.0 · " + m.app.Home + i18n.T(" · machine ") + m.app.Machine, i18n.T("! Attention · T Theme · Esc Back · Ctrl+R Refresh"), i18n.T("↑↓ Select · Home/End · PgUp/PgDn · Enter Open"), i18n.T("Ctrl+P / : Commands"), i18n.T("Ctrl+Y Copy · Ctrl+N Native selection"), i18n.T("Ctrl+E Catalog actions · ? All commands · Tab Complete"), i18n.T("6 → K Set shortcut · Ctrl+P → F1 Shortcut help")}
	if m.project == "" {
		lines = append(lines, i18n.T("Shift+W Workspace tasks · V Select projects · X Batches"), i18n.T("X Actions · w Why matched? · U Resume project"), i18n.T("F Stack and text filters · J New from projects"))
	}
	if m.project == "" {
		lines = append(lines, i18n.T("X → Discover projects · Document permissions · Import Backlog.md"))
	}
	if m.page == "" || m.page == "1" {
		lines = append(lines, i18n.T("Overview: g then 1–5 · Tab / Shift+Tab"))
		lines = append(lines, i18n.T("[I] Inbox"))
	}
	if m.project == "" {
		lines = append(lines, i18n.T("N Create · Q Quit"), i18n.T("F Filter · / Search · R Refresh · S Settings"))
		if len(m.visible()) > 0 {
			lines = append(lines, i18n.T("E Edit / archive"))
		}
	} else {
		lines = append(lines, i18n.T("Project ID: ")+m.project)
		p := m.C.Find(m.project)
		actions := map[string]string{"1": i18n.T("Tab / Shift+Tab Block"), "2": i18n.T("H Release history"), "3": i18n.T("F Filter · N Create"), "7": i18n.T("← → Source")}[m.page]
		switch m.page {
		case "7":
			if m.source == historyDecisions {
				actions += " · " + i18n.T("N New decision")
			}
		case "5":
			actions = linkHelp()
		case "1":
			if m.block >= 1 && m.block <= 3 {
				actions += i18n.T(" · N Add")
				if ids := m.ids(); m.row < len(ids) && ids[m.row] != "more" {
					actions += i18n.T(" · E Edit")
				}
			}
		case "2":
			lines = append(lines, strings.Join([]string{i18n.T("U Status"), i18n.T("P Plans"), i18n.T("J Jobs"), i18n.T("E Target"), i18n.T("N New plan")}, " · "), i18n.T("Enter Details   A Actions   C Command   H History"))
			if len(tracked(p)) > 0 {
				actions += i18n.T(" · R Record release")
			}
			if len(p.Events) > 0 {
				actions += i18n.T(" · V Void in history")
			}
		case "3":
			actions += " · " + i18n.T("K List / board · Shift+←→ Move") + " · " + i18n.T("A Agent")
			if len(m.taskRows(p)) > 0 {
				actions += i18n.T(" · M Status · E Edit")
			}
		}
		if m.page == "4" {
			actions = agentHelp()
		}
		if m.page == "6" {
			actions = m.commandHelp()
		}
		lines = append(lines, strings.Join(pages(), " · "), i18n.T("0 Projects"), actions, i18n.T("S Settings"))
	}
	m.details(i18n.T("Help"), lines...)
}
