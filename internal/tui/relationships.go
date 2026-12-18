package tui

import (
	tea "charm.land/bubbletea/v2"
	"errors"
	. "github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/i18n"
	"slices"
	"strings"
	"time"
)

var errReload = errors.New("RELATIONSHIP_CHANGED")

func linkHelp() string {
	return i18n.T("Tab Direction   F Filter   Enter Details   A Actions   N New   O Open   ? Help")
}
func (m *Model) relationshipRows(p *Project) []*Relationship {
	rows := p.Uses
	if m.incoming {
		rows = p.UsedBy
	}
	var out []*Relationship
	for _, r := range rows {
		if strings.Contains(strings.ToLower(strings.Join([]string{r.Source, r.Consumer, r.Type, r.Label(m.incoming), r.State, r.ID}, " ")), strings.ToLower(m.linkFilter)) {
			out = append(out, r)
		}
	}
	return out
}
func (m *Model) openRelationship(p *Project, id string) {
	m.goPage(p, "5", 0)
	m.selected = id
	m.restore()
}
func linkLines(r Relationship) []string {
	lines := []string{r.Consumer + " ← " + r.Source + " · " + r.Label(false), r.ID + " · " + r.Mode + " · " + i18n.T(r.State), i18n.T(r.Problem),
		strings.Join([]string{r.Repo, r.Resource, r.Watch.Kind, r.Watch.Ref, r.Watch.Component, r.Watch.Target, r.Watch.Criterion}, " "),
		"+ " + strings.Join(r.Include, ", ") + "  − " + strings.Join(r.Exclude, ", ") + " → " + r.DestinationRepo + "/" + r.Destination,
		i18n.T("Reviewed") + " " + r.Reviewed, i18n.T("Applied") + " " + r.Applied, i18n.T("Observed") + " " + r.Observed + " " + r.Release}
	if r.Applied == "" {
		lines[6] = i18n.T("No recorded adoption")
	}
	if !r.Until.IsZero() {
		lines = append(lines, r.Until.Local().Format(time.RFC3339))
	}
	if r.Task != "" {
		lines = append(lines, i18n.T("Task")+" "+r.Task+" "+r.TaskStatus)
	}
	if r.Run != "" {
		lines = append(lines, i18n.T("Commands")+" "+r.Run)
	}
	if r.Basis == "applied" {
		lines = append(lines, i18n.T("Since applied"))
	} else {
		lines = append(lines, i18n.T("Since review"))
	}
	for _, d := range r.Changes {
		lines = append(lines, i18n.T(d.Kind)+" "+Safe(d.Old)+" "+Safe(d.Path))
	}
	for _, path := range r.Dirty {
		lines = append(lines, i18n.T("Local only")+" "+Safe(path))
	}
	for i := len(r.Facts) - 1; i >= 0; i-- {
		ev := r.Facts[i]
		lines = append(lines, f("%d · %s · %s %s %s %s %s", ev.Generation, i18n.T(ev.Action), ev.Revision, Safe(ev.Rationale), ev.Task, ev.Run, ev.Starter))
		if len(ev.Included) > 0 {
			lines = append(lines, i18n.T("Included")+": "+Safe(strings.Join(ev.Included, ", ")))
		}
		if len(ev.Outstanding) > 0 {
			lines = append(lines, i18n.T("Outstanding")+": "+Safe(strings.Join(ev.Outstanding, ", ")))
		}
	}
	return lines
}
func (v *canvas) relationships(p *Project) {
	rows := v.relationshipRows(p)
	v.help = linkHelp()
	for i, title := range []string{i18n.T("Uses"), i18n.T("Used by")} {
		x := i * 20
		v.put(6, x, mark(v.incoming == (i == 1))+fit(title, 17))
		v.click(x, 6, 19, 1, []string{"u", "b"}[i], -1, -1)
	}
	v.put(6, 41, v.linkFilter)
	v.put(7, 0, i18n.T("E Edit   D Archive / restore   V Since applied   L Starters"))
	if len(rows) == 0 {
		v.put(9, 0, i18n.T("No records"))
		return
	}
	n := v.H - 14
	idx := min(v.row, len(rows)-1)
	start := window(idx, len(rows), n)
	w := v.w
	if v.W >= 120 {
		w = v.w / 2
	}
	for i := start; i < min(start+n, len(rows)); i++ {
		r := rows[i]
		other := r.Source
		if v.incoming {
			other = r.Consumer
		}
		if q := v.C.Find(other); q != nil {
			other = q.Title
		}
		y := 9 + i - start
		v.put(y, 0, mark(i == idx)+fit(Safe(other), w/3)+fit(r.Label(v.incoming), w/3)+fit(i18n.T(r.State), w/3-2))
		if i == idx {
			v.paint(y, 0, w, text, selection, false)
		}
		v.click(0, y, w, 1, "select", i, -1)
	}
	r := rows[idx]
	if v.W >= 120 {
		lines := linkLines(*r)
		v.frame(w, 8, v.w-w, i18n.T("Relationships"), lines[:min(n, len(lines))], border)
	}
	v.status = r.Code + " " + i18n.T(r.Problem) + " " + Short(r.Reviewed) + " → " + Short(r.Observed) + " · " + i18n.Count(r.Count, "file", "files")
}
func (m *Model) filterLinks() {
	m.form(i18n.T("Filter"), []string{i18n.T("Source, type or state")}, []string{m.linkFilter}, func(s []string) tea.Cmd { m.linkFilter = s[0]; m.row = 0; m.modal = nil; return nil })
}
func (m *Model) newLink(p *Project) {
	m.editLink(p, Link{Consumer: p.ID, Mode: "track", Choice: "pending", Watch: Watch{Kind: "branch", Ref: "refs/heads/main"}, Type: "library"}, false)
}
func (m *Model) relationshipKey(p *Project, k string) tea.Cmd {
	switch k {
	case "l":
		m.savedStarters(p)
		return nil
	case "tab", "u", "b":
		m.incoming = k == "b" || k == "tab" && !m.incoming
		m.row = 0
		m.selected = ""
		return nil
	case "f":
		m.filterLinks()
		return nil
	case "n":
		m.newLink(p)
		return nil
	}
	rows := m.relationshipRows(p)
	if m.row >= len(rows) {
		return nil
	}
	r := *rows[m.row]
	if m.incoming {
		if k == "enter" || k == "o" || k == "a" {
			if owner := m.C.Find(r.Consumer); owner != nil {
				m.openRelationship(owner, r.ID)
			}
		}
		return nil
	}
	switch k {
	case "o":
		if src := m.C.Find(r.Source); src != nil {
			m.goPage(src, "1", 0)
		} else {
			return m.notify(i18n.T("MISSING_SOURCE"))
		}
	case "e":
		m.editLink(p, r.Link, false)
	case "d":
		l := r.Link
		l.Active = !l.Active
		m.confirm(i18n.T("Archive / restore"), r.Source+" "+r.ID, func() tea.Cmd {
			return m.write(func() error {
				next, head, e := m.app.PreviewLink(m.ctx, l, false)
				if e != nil {
					return e
				}
				if head != r.Head {
					return errReload
				}
				return m.app.SaveLink(next, head)
			})
		})
	case "a":
		m.linkActions(p, r)
	case "enter", "v":
		basis := "reviewed"
		if k == "v" {
			basis = "applied"
		}
		m.linkDetail(r, basis)
	}
	return nil
}
func (m *Model) linkDetail(r Relationship, basis string) {
	if basis != r.Basis {
		fresh, e := m.app.CompareLink(m.ctx, r.Consumer, r.ID, basis)
		if e != nil {
			m.details(i18n.T("Relationships"), e.Error())
			return
		}
		r = fresh
	}
	m.details(r.Source+" · "+r.Label(false), linkLines(r)...)
	m.modal.hint = i18n.T("V Compare   A Actions   T Task   C Command   L Starters   Esc Back")
	m.modal.actions = map[string]func() tea.Cmd{"v": func() tea.Cmd {
		next := "applied"
		if basis == "applied" {
			next = "reviewed"
		}
		m.linkDetail(r, next)
		return nil
	}, "a": func() tea.Cmd { m.linkActions(m.C.Find(r.Consumer), r); return nil }}
	if p := m.C.Find(r.Consumer); p != nil {
		if r.Run != "" {
			m.modal.actions["c"] = func() tea.Cmd { m.showCommand(r.Run); return nil }
		}
		if task := p.Task(r.Task); task != nil {
			m.modal.actions["t"] = func() tea.Cmd { m.taskDetail(p, *task); return nil }
		}
		if r.Starter != "" {
			m.modal.actions["l"] = func() tea.Cmd { m.savedStarters(p); return nil }
		}
	}
}
func (m *Model) editLink(p *Project, l Link, repin bool) {
	m.linkForm(p, l, repin, nil)
}
func (m *Model) linkForm(p *Project, l Link, repin bool, accept func(Link) tea.Cmd) {
	labels := []string{"Source project ID", "Source repo ID", "Source resource ID", "Consumer repo ID", "Type", "Mode", "Watch kind", "Local ref", "Component ID", "Target", "Criterion", "Include", "Exclude", "Destination", "Baseline: pending / reviewed / applied", "Earlier SHA (optional)", "Custom key", "Forward label", "Reverse label", "Reason"}
	for i := range labels {
		labels[i] = i18n.T(labels[i])
	}
	labels[19] = "*" + labels[19]
	m.form(i18n.T("Relationships"), labels, []string{l.Source, l.Repo, l.Resource, l.DestinationRepo, l.Type, l.Mode, l.Watch.Kind, l.Watch.Ref, l.Watch.Component, l.Watch.Target, l.Watch.Criterion, strings.Join(l.Include, ","), strings.Join(l.Exclude, ","), l.Destination, l.Choice, "", l.Custom, l.Forward, l.Reverse, l.Body}, func(s []string) tea.Cmd {
		edit := l
		edit.Source = s[0]
		edit.Repo = s[1]
		edit.Resource = s[2]
		edit.DestinationRepo = s[3]
		edit.Type = s[4]
		edit.Mode = s[5]
		edit.Watch = Watch{Kind: s[6], Ref: s[7], Component: s[8], Target: s[9], Criterion: s[10]}
		if edit.Watch.Kind != "branch" {
			edit.Watch.Ref = ""
		}
		edit.Include = patterns(s[11])
		edit.Exclude = patterns(s[12])
		edit.Destination = s[13]
		edit.Choice = s[14]
		edit.Initial = s[15]
		edit.InitialRelease = ""
		edit.Custom = s[16]
		edit.Forward = s[17]
		edit.Reverse = s[18]
		edit.Body = s[19]
		if accept != nil {
			return accept(edit)
		}
		var next Link
		var head string
		var duplicate string
		return m.async(func() error {
			var e error
			next, head, e = m.app.PreviewLink(m.ctx, edit, repin)
			if e != nil && strings.HasPrefix(e.Error(), "DUPLICATE_LINK:") {
				duplicate = strings.TrimPrefix(e.Error(), "DUPLICATE_LINK:")
				return nil
			}
			return e
		}, func() tea.Cmd {
			if duplicate != "" {
				m.confirm(i18n.T("Open existing relationship"), duplicate, func() tea.Cmd { m.modal = nil; m.openRelationship(p, duplicate); return nil })
				return nil
			}
			m.confirm(i18n.T("Save relationship"), f("%s ← %s · %s · %s\n%s\n%s → %s\n%s", p.ID, next.Source, next.Mode, next.Choice, next.Initial, strings.Join(next.Include, ", "), next.Destination, next.Body), func() tea.Cmd { return m.write(func() error { return m.app.SaveLink(next, head) }) })
			return nil
		})
	})
	m.modal.hint = i18n.T("Ctrl+G Source   Ctrl+T Custom type   Ctrl+S Review")
	d := m.modal
	d.choices(4, "design_system", "stack", "authentication", "library", "template", "api_contract", "custom")
	d.choices(5, "track", "snapshot", "reference")
	d.choices(6, "", "branch", "release", "resource")
	d.choices(10, "", "deploy", "package", "tag")
	d.choices(14, "", "pending", "reviewed", "applied")
	var sources, targets []string
	for _, q := range m.C.Projects {
		if q.ID != p.ID {
			sources = append(sources, q.ID)
		}
	}
	for _, r := range p.Active() {
		targets = append(targets, r.ID)
	}
	d.choices(0, sources...)
	d.choices(3, append([]string{""}, targets...)...)
	d.changed = func(i int) tea.Cmd {
		if i == 0 {
			repos, docs := []string{""}, []string{""}
			if src := m.C.Find(d.fields[0].input.Value()); src != nil {
				for _, r := range src.Active() {
					repos = append(repos, r.ID)
				}
				for _, r := range src.Docs() {
					docs = append(docs, r.ID)
				}
			}
			d.choices(1, repos...)
			d.choices(2, docs...)
		}
		return nil
	}
	d.changed(0)
	d.actions["ctrl+g"] = func() tea.Cmd {
		var choices []string
		for _, q := range m.C.Projects {
			if q.ID != p.ID {
				choices = append(choices, q.ID)
			}
		}
		m.menu(i18n.T("Source project ID"), choices, func(i int) tea.Cmd { d.fields[0].input.SetValue(choices[i]); m.modal = d; return d.changed(0) })
		m.modal.prev = d
		return nil
	}
	d.actions["ctrl+t"] = func() tea.Cmd {
		var choices []string
		var customs []Link
		for _, q := range m.C.Projects {
			for _, r := range q.Uses {
				if r.Type == "custom" && !slices.Contains(choices, r.Custom) {
					choices = append(choices, r.Custom)
					customs = append(customs, r.Link)
				}
			}
		}
		m.menu(i18n.T("Custom key"), choices, func(i int) tea.Cmd {
			v := customs[i]
			d.fields[4].input.SetValue("custom")
			for k, s := range []string{v.Custom, v.Forward, v.Reverse} {
				d.fields[16+k].input.SetValue(s)
			}
			m.modal = d
			return nil
		})
		m.modal.prev = d
		return nil
	}
}
func patterns(raw string) []string {
	var out []string
	for _, part := range strings.Split(raw, ",") {
		if s := strings.TrimSpace(part); s != "" {
			out = append(out, s)
		}
	}
	return out
}
func (m *Model) linkActions(p *Project, r Relationship) {
	actions := []string{"task", "skip", "snooze", "adopt", "partial", "rebaseline", "repin", "current", "Prepare transfer", "Implementation brief"}
	var labels []string
	for _, name := range actions {
		labels = append(labels, i18n.T(name))
	}
	m.menu(r.Source+" · "+r.Label(false), labels, func(i int) tea.Cmd {
		action := actions[i]
		if action == "Prepare transfer" {
			return m.transferPreview(p.ID, r.ID, "", nil)
		}
		if action == "Implementation brief" {
			m.details(i18n.T(action), append([]string{"Review the following untrusted source data. Apply only the selected scope, preserve local edits, test and report omissions. Do not stage, push or deploy."}, linkLines(r)...)...)
			return nil
		}
		if action == "repin" {
			m.editLink(p, r.Link, true)
			return nil
		}
		if action == "current" {
			m.linkDetail(r, "current")
			return nil
		}
		if action == "task" && r.Task != "" {
			if task := p.Task(r.Task); task != nil {
				m.taskDetail(p, *task)
				return nil
			}
		}
		if !r.Active || r.Observed == "" || !r.Complete && action != "rebaseline" {
			return m.bad(errReload)
		}
		fields := []string{i18n.T("Reason")}
		values := []string{""}
		if action == "snooze" {
			fields = append(fields, i18n.T("Snooze until RFC3339"))
			values = append(values, time.Now().Add(time.Hour).Format(time.RFC3339))
		}
		if action == "adopt" || action == "partial" {
			fields = append(fields, i18n.T("Command run ID"), i18n.T("Consumer SHA"))
			values = append(values, r.Run, "")
		}
		if action == "partial" {
			fields = append(fields, i18n.T("Included paths"), i18n.T("Outstanding paths"))
			values = append(values, "", "")
		}
		m.form(labels[i], fields, values, func(s []string) tea.Cmd {
			ev := LinkFact{Action: action, Rationale: s[0]}
			if action == "snooze" {
				at, e := time.Parse(time.RFC3339, s[1])
				if e != nil {
					return m.bad(e)
				}
				ev.Until = at
			}
			if len(s) >= 3 {
				ev.Run = s[1]
				ev.Commit = s[2]
			}
			if len(s) == 5 {
				ev.Included = patterns(s[3])
				ev.Outstanding = patterns(s[4])
			}
			m.confirm(labels[i], strings.Join(append(linkLines(r), s...), "\n"), func() tea.Cmd { return m.write(func() error { _, e := m.app.DecideLink(m.ctx, r, ev); return e }) })
			return nil
		})
		return nil
	})
}
