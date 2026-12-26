package tui

import (
	tea "charm.land/bubbletea/v2"
	"errors"
	"github.com/procris/ProjectHub/internal/application"
	. "github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/i18n"
	"github.com/procris/ProjectHub/internal/storage/markdown"
	"slices"
	"sort"
	"strings"
	"time"
)

func csv(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' || r == '\n' })
}
func (m *Model) bad(e error) tea.Cmd { m.modal.err = Safe(i18n.T(e.Error())); return nil }
func (m *Model) stamp() time.Time {
	return time.Now().UTC()
}
func (m *Model) save(d Doc, value any) tea.Cmd {
	if err := Validate(d, value); err != nil {
		return m.bad(err)
	}
	return m.write(func() error { return m.app.Save(value) })
}
func (m *Model) editRoots() {
	machine := m.C.Machine
	var a []string
	for k, v := range machine.Roots {
		a = append(a, k+"="+v)
	}
	sort.Strings(a)
	m.form(i18n.T("Machine roots ")+machine.ID, []string{"*" + i18n.T("ID=absolute path, one per line")}, []string{strings.Join(a, "\n")}, func(s []string) tea.Cmd {
		machine.Roots = map[string]string{}
		for _, line := range strings.Split(s[0], "\n") {
			if strings.TrimSpace(line) == "" {
				continue
			}
			k, path, ok := strings.Cut(line, "=")
			if !ok || machine.Roots[k] != "" {
				return m.bad(errors.New(i18n.T("Expected a unique ID=path")))
			}
			machine.Roots[k] = path
		}
		if err := Validate(machine.Doc, &machine); err != nil {
			return m.bad(err)
		}
		m.invalidateIndex()
		m.needIndex = false
		m.indexing = false
		return m.write(func() error { return m.app.Save(&machine) })
	})
}
func (m *Model) editProject(old *Project) {
	p := Project{Stage: "active"}
	p.Doc = markdown.Fresh("project")
	p.Created = m.stamp()
	if old != nil {
		p = *old
	}
	m.form(i18n.T("Project · ")+p.ID, []string{i18n.T("Name"), i18n.T("Stage: idea research active paused maintenance archived"), i18n.T("Comma-separated tags"), i18n.T("Next step"), "*" + i18n.T("Markdown description")}, []string{p.Title, p.Stage, strings.Join(p.Tags, ", "), p.Next, p.Body}, func(s []string) tea.Cmd {
		p.Title = s[0]
		p.Stage = s[1]
		p.Tags = csv(s[2])
		p.Next = s[3]
		p.Body = s[4]
		p.Updated = m.stamp()
		return m.save(p.Doc, &p)
	})
}
func clone(p *Project) Project {
	q := *p
	q.Repos = slices.Clone(p.Repos)
	q.Resources = slices.Clone(p.Resources)
	return q
}
func (m *Model) editRepo(p *Project, old *Repo) {
	r := Repo{ID: markdown.Fresh("repo").ID, Ref: "refs/heads/main", Release: Policy{Target: "production", Criterion: "deploy"}}
	if old != nil {
		r = *old
	}
	m.repoForm(p, r, old == nil)
}

func (m *Model) repoForm(p *Project, r Repo, create bool) {
	enabled, initial := "off", "unknown"
	if r.Release.Enabled {
		enabled = "on"
	}
	if r.Release.Initial == "never" {
		initial = "never"
	}
	target, criterion := r.Release.Target, r.Release.Criterion
	if target == "" {
		target = "production"
	}
	if criterion == "" {
		criterion = "deploy"
	}
	m.form(i18n.T("Repository · ")+r.ID, []string{i18n.T("Name"), i18n.T("Path: root:// or absolute"), i18n.T("Local branch refs/heads/..."), i18n.T("Release tracking"), i18n.T("Target"), i18n.T("Criterion"), i18n.T("Initial baseline")}, []string{r.Title, r.Path, r.Ref, enabled, target, criterion, initial}, func(s []string) tea.Cmd {
		if s[3] != "on" && s[3] != "off" {
			return m.bad(errors.New(i18n.T("Choose on or off")))
		}
		q := clone(p)
		r := gitTracking(r, s[3] == "on", s[4], s[5], s[6])
		r.Title = s[0]
		r.Path = s[1]
		r.Ref = s[2]
		r.Unversioned = r.Ref == "" && (create || r.WithoutGit())
		for _, item := range q.Active() {
			if item.ID != r.ID && item.Path == r.Path {
				return m.bad(errors.New(i18n.T("Path already linked")))
			}
		}
		if create {
			q.Repos = append(q.Repos, r)
		} else {
			*q.Repo(r.ID) = r
		}
		q.Updated = m.stamp()
		return m.save(q.Doc, &q)
	})
	d := m.modal
	d.choices(3, "off", "on")
	d.choices(5, "deploy", "package", "tag")
	d.choices(6, "unknown", "never")
	d.hidden = func(i int) bool {
		return i >= 4 && (d.fields[3].input.Value() != "on" || i < 6 && len(r.Components) > 0)
	}
	d.hint = i18n.T("On compares releases · Off keeps history · Unknown: record a baseline with 2 → R")
	if create || r.WithoutGit() {
		d.hint = i18n.T("Leave the branch blank for a folder without Git")
	}
}
func (m *Model) editDoc(p *Project, old *Resource) {
	r := Resource{ID: markdown.Fresh("resource").ID, Type: "file"}
	if old != nil {
		r = *old
	}
	m.form(i18n.T("Resource · ")+r.ID, []string{i18n.T("Name"), i18n.T("Type: file directory obsidian url"), i18n.T("Path"), "URL", i18n.T("Vault"), i18n.T("Note")}, []string{r.Title, r.Type, r.Path, r.URL, r.Vault, r.Note}, func(s []string) tea.Cmd {
		q := clone(p)
		r.Title = s[0]
		r.Type = s[1]
		r.Path = s[2]
		r.URL = s[3]
		r.Vault = s[4]
		r.Note = s[5]
		if old == nil {
			q.Resources = append(q.Resources, r)
		} else {
			for i, d := range q.Resources {
				if d.ID == r.ID {
					q.Resources[i] = r
				}
			}
		}
		q.Updated = m.stamp()
		return m.save(q.Doc, &q)
	})
}
func (m *Model) unlink(p *Project, b int, id string) {
	m.confirm(i18n.T("Unlink ")+id+"?", i18n.T("The original and its history will be preserved."), func() tea.Cmd {
		q := clone(p)
		if b == 1 {
			q.Repo(id).Inactive = true
		} else {
			for i, d := range q.Resources {
				if d.ID == id {
					q.Resources[i].Inactive = true
				}
			}
		}
		q.Updated = m.stamp()
		return m.save(q.Doc, &q)
	})
}
func (m *Model) editTask(p *Project, old *Task) {
	t := Task{Status: "todo", Priority: "normal", Project: p.ID}
	t.Doc = markdown.Fresh("task")
	t.Created = m.stamp()
	if m.page == "3" && m.board {
		t.Status = Columns[m.column]
	}
	if old != nil {
		t = *old
	}
	date := func(at time.Time) string {
		if at.IsZero() {
			return ""
		}
		return at.Local().Format(time.RFC3339Nano)
	}
	zone := " · " + time.Local.String() + " " + time.Now().Format("MST -07:00")
	m.form(i18n.T("Task · ")+t.ID, []string{i18n.T("Title"), i18n.T("Status: idea todo doing review done archived"), i18n.T("Priority: low normal high"), i18n.T("Comma-separated repository IDs"), i18n.T("Comma-separated resource IDs"), "*" + i18n.T("Markdown description and criteria · - [ ] or - [x]"), i18n.T("Due YYYY-MM-DD HH:MM") + zone, i18n.T("Reminder YYYY-MM-DD HH:MM") + zone}, []string{t.Title, t.Status, t.Priority, strings.Join(t.Repositories, ", "), strings.Join(t.Resources, ", "), t.Body, date(t.Due), date(t.Remind)}, func(s []string) tea.Cmd {
		due, err := ParseLocal(s[6], time.Local)
		if err != nil {
			return m.bad(err)
		}
		rem, err := ParseLocal(s[7], time.Local)
		if err != nil {
			return m.bad(err)
		}
		if !rem.Equal(t.Remind) {
			t.Snooze = time.Time{}
			t.Dismissed = time.Time{}
		}
		if !due.Equal(t.Due) {
			t.DueDismissed = time.Time{}
			t.DueSnooze = time.Time{}
		}
		t.Due = due
		t.Remind = rem
		t.Title = s[0]
		t.Status = s[1]
		t.Priority = s[2]
		t.Repositories = csv(s[3])
		t.Resources = csv(s[4])
		t.Body = s[5]
		t.Updated = m.stamp()
		return m.writeTask(t, 0)
	})
	d := m.modal
	d.hint = i18n.T("Ctrl+G Select repository · Ctrl+D Select resource")
	var repos, resources []string
	for _, r := range p.Active() {
		repos = append(repos, r.ID)
	}
	for _, r := range p.Docs() {
		resources = append(resources, r.ID)
	}
	d.multiChoices(3, repos)
	d.multiChoices(4, resources)
	for key, index := range map[string]int{"ctrl+g": 3, "ctrl+d": 4} {
		d.actions[key] = func() tea.Cmd {
			var names, ids []string
			if index == 3 {
				for _, r := range p.Active() {
					names = append(names, r.Title+" "+r.ID)
					ids = append(ids, r.ID)
				}
			} else {
				for _, r := range p.Docs() {
					names = append(names, r.Title+" "+r.ID)
					ids = append(ids, r.ID)
				}
			}
			m.menu(i18n.T("Link / unlink"), names, func(i int) tea.Cmd {
				a := csv(d.fields[index].input.Value())
				if j := slices.Index(a, ids[i]); j < 0 {
					a = append(a, ids[i])
				} else {
					a = slices.Delete(a, j, j+1)
				}
				d.fields[index].input.SetValue(strings.Join(a, ", "))
				m.modal = d
				d.focus(index)
				return nil
			})
			m.modal.prev = d
			return nil
		}
	}
}
func (m *Model) statusDialog(p *Project, t Task) {
	keys := strings.Fields("idea todo doing review done archived")
	var lines []string
	for _, k := range keys {
		lines = append(lines, label(k))
	}
	lines = append(lines, i18n.T("Move up"), i18n.T("Move down"))
	m.menu(i18n.T("Status · ")+t.Title, lines, func(i int) tea.Cmd {
		if i >= len(keys) {
			return m.writeTask(t, 2*(i-len(keys))-1)
		}
		t.Status = keys[i]
		t.Updated = m.stamp()
		return m.writeTask(t, 0)
	})
	m.modal.idx = max(0, slices.Index(keys, t.Status))
}
func (m *Model) release(p *Project, r Repo) {
	session := &releaseSession{Model: m, project: p, repo: r}
	doc := markdown.Fresh("release")
	m.form(i18n.T("Release · ")+r.Title+" · "+r.Release.Criterion, []string{i18n.T("Target"), i18n.T("Version / build"), i18n.T("Released SHA · Ctrl+G for branch tip"), i18n.T("Release time RFC3339"), i18n.T("HTTP(S) link (optional)"), "*" + i18n.T("Comment")}, []string{releaseTarget(r), releaseVersion(r), "", m.stamp().Format(time.RFC3339), "", ""}, func(s []string) tea.Cmd {
		at, e := time.Parse(time.RFC3339, s[3])
		if e != nil {
			return m.bad(e)
		}
		r := session.repo
		evidence := strings.TrimSpace(s[4])
		if evidence != "" && CleanEvidence(evidence) == "" {
			m.modal.focus(4)
			return m.bad(errors.New(i18n.T("Enter an HTTP(S) link or leave it blank")))
		}
		ev := Event{Doc: doc, Repo: r.ID, Project: p.ID, Target: r.Release.Target, Version: s[1], SHA: s[2], Released: at.UTC(), Recorded: m.stamp(), Criterion: r.Release.Criterion, Source: "manual", Evidence: evidence}
		ev.Component = r.Component.ID
		ev.Body = s[5]
		var cm Commit
		return session.refresh(func(p *Project, roots map[string]string) error {
			var err error
			ev, cm, err = application.Prepare(m.ctx, p, roots, ev)
			if err != nil && err.Error() == "AMBIGUOUS_OR_UNKNOWN_STREAM" {
				return errors.New(i18n.T("Release stream changed · Ctrl+R to reselect"))
			}
			return err
		}, func() tea.Cmd {
			r := session.repo
			p, roots := session.project, m.C.Machine.Roots
			m.confirm(i18n.T("Confirm release"), f(i18n.T("%s · %s · %s · %s\n%s\n%s · %s · %s\nLocal changes outside this commit: %d\nReleased: %s\nI confirm this exact commit was released to %s\nRecording this release does not deploy anything"), r.Title, ev.Target, ev.Criterion, ev.Version, ev.SHA, cm.Title, cm.At.In(m.now.Location()).Format(time.RFC3339), r.Local(), r.Dirty, ev.Released.Format(time.RFC3339), ev.Target)+"\n"+r.ID+" · "+ev.Component+" · "+r.Ref+"\n"+f("%q → %q", r.Path, r.Dir), func() tea.Cmd { return m.record(p, ev, roots) })
			return nil
		})
	})
	d := m.modal
	d.review = true
	session.draft = d
	session.describeDraft()
	if len(d.fields[0].options) == 1 {
		d.focus(1)
	}
	d.actions["ctrl+g"] = func() tea.Cmd {
		if !SHA(session.repo.Tip) {
			return m.bad(errors.New(i18n.T("Branch tip unavailable · Ctrl+D Diagnose")))
		}
		d.fields[2].input.SetValue(session.repo.Tip)
		d.focus(2)
		return nil
	}
	d.actions["ctrl+d"] = func() tea.Cmd { session.diagnose(); return nil }
	d.actions["ctrl+r"] = func() tea.Cmd { return session.refresh(nil, session.selectStream) }
}
func (m *Model) record(p *Project, ev Event, roots map[string]string) tea.Cmd {
	return m.write(func() error { _, e := m.app.Record(m.ctx, p, roots, ev); return e })
}
func (m *Model) releaseHistory(p *Project) {
	events := application.History(p, "")
	var lines []string
	for _, e := range events {
		s := e.Repo + " · " + e.Version + " · " + Short(e.SHA) + " · " + e.Released.Format(time.RFC3339)
		if e.Component != "" {
			s = e.Component + " · " + e.Target + " · " + s
		}
		if e.Kind == "release_void" {
			s = i18n.T("Void ") + e.ReleaseID
		} else if p.Voided(e.ID) {
			s = "× " + s
		}
		lines = append(lines, s)
	}
	m.menu(i18n.T("Release history"), lines, func(i int) tea.Cmd {
		old := m.modal
		m.details(i18n.T("Release"), application.Describe(events[i]))
		m.modal.prev = old
		return nil
	})
	if len(events) == 0 {
		return
	}
	d := m.modal
	d.hint = i18n.T("V Void incorrect record")
	d.actions["v"] = func() tea.Cmd {
		ev := events[d.idx]
		if ev.Kind != "release" || p.Voided(ev.ID) {
			return m.bad(errors.New(i18n.T("Select a valid release")))
		}
		m.form(i18n.T("Void incorrect record"), []string{"*" + i18n.T("Reason")}, []string{""}, func(s []string) tea.Cmd {
			v := Event{Doc: markdown.Fresh("release_void"), Project: p.ID, Recorded: m.stamp(), ReleaseID: ev.ID, Reason: s[0]}
			if e := Validate(v.Doc, &v); e != nil {
				return m.bad(e)
			}
			m.confirm(i18n.T("Void record?"), application.Describe(ev)+"\n"+s[0]+i18n.T("\nPress R to record the correct release."), func() tea.Cmd { return m.record(p, v, m.C.Machine.Roots) })
			return nil
		})
		m.modal.prev = d
		return nil
	}
}
