package tui

import (
	tea "charm.land/bubbletea/v2"
	"github.com/procris/ProjectHub/internal/application"
	"github.com/procris/ProjectHub/internal/command"
	. "github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/i18n"
	"slices"
	"strings"
	"time"
)

type deliveryRow struct {
	key  string
	repo Repo
	plan CampaignView
	item Delivery
	job  Job
}

func (m *Model) deliveryRows(p *Project) []deliveryRow {
	var rows []deliveryRow
	match := func(s string) bool { return m.environment == "" || s == m.environment }
	switch m.releaseView {
	case "plans":
		for _, v := range p.Campaigns {
			if match(v.Plan.Target) {
				for _, d := range v.Items {
					rows = append(rows, deliveryRow{key: v.Plan.ID + "/" + d.ID, plan: v, item: d})
				}
			}
		}
	case "jobs":
		for _, j := range p.Jobs {
			rows = append(rows, deliveryRow{key: j.ID, job: j})
		}
	default:
		for _, r := range tracked(p) {
			if match(r.Release.Target) {
				rows = append(rows, deliveryRow{key: r.Stream(p.ID).Key() + "/" + r.Release.Target + "/" + r.Release.Criterion, repo: r})
			}
		}
	}
	return rows
}
func (m *Model) openDelivery(p *Project, id, item string) {
	m.goPage(p, "2", 0)
	m.releaseView = "plans"
	if id == "" {
		m.releaseView = "jobs"
	}
	for i, r := range m.deliveryRows(p) {
		if r.plan.Plan.ID == id && (item == "" || r.item.ID == item || r.job.ID == item) {
			m.row = i
			m.selected = r.key
			break
		}
	}
}
func (v *canvas) deliveryTabs() {
	x := 0
	for i, name := range []string{i18n.T("U Status"), i18n.T("P Plans"), i18n.T("J Jobs"), i18n.T("E Target"), i18n.T("N New plan")} {
		text := fit(name, min(15, width(name)))
		v.put(6, x, text)
		if i < 3 && v.releaseView == []string{"", "plans", "jobs"}[i] {
			v.focus(6, x, width(text))
		}
		v.click(x, 6, width(text), 1, []string{"u", "p", "j", "e", "n"}[i], 0, 0)
		x += width(text) + 1
	}
}
func (v *canvas) drawDeliveries(rows []deliveryRow) {
	v.help = i18n.T("Enter Details   A Actions   C Command   H History")
	if len(rows) == 0 {
		v.put(8, 0, i18n.T("No records"))
		return
	}
	idx := min(v.row, len(rows)-1)
	row := rows[idx]
	n := max(2, v.H-20)
	start := window(idx, len(rows), n)
	if v.releaseView == "plans" {
		v.put(7, 0, i18n.T("Plan")+" "+row.plan.Summary()+" · "+row.plan.Plan.ID)
		v.put(8, 0, i18n.T("Component             State          Next          Expected    Actual"))
	} else {
		v.put(7, 0, i18n.T("J Jobs"))
	}
	for i := start; i < min(start+n, len(rows)); i++ {
		r := rows[i]
		d := r.item
		line := fit(d.Key(), 22) + fit(i18n.T(d.State), 15) + fit(i18n.T(d.Next), 14) + fit(Short(d.SHA), 12) + Short(d.Actual)
		if v.releaseView == "jobs" {
			line = r.job.Repo + " · " + r.job.State + " · " + r.job.ID
		}
		v.table(9+i-start, line, i)
	}
	d := row.item
	lines := []string{d.Target + " · " + d.Criterion + " · " + d.Method, d.ID, d.Attempt, i18n.T("Current tip") + " " + d.Tip, f(i18n.T("Outstanding %d · Skipped %d · Superseded %d"), row.plan.Outstanding, row.plan.Skipped, row.plan.Superseded)}
	if row.plan.Cancelled {
		lines[0] = i18n.T("Cancelled")
	}
	if v.releaseView == "jobs" {
		lines = []string{row.job.Root, row.job.SHA, row.job.Head}
	}
	v.frame(0, 10+n, v.w, i18n.T("Details"), lines, border)
}
func releaseTargets(p *Project) []string {
	var targets []string
	for _, r := range tracked(p) {
		if !slices.Contains(targets, r.Release.Target) {
			targets = append(targets, r.Release.Target)
		}
	}
	return targets
}
func (m *Model) filterTargets(p *Project) {
	targets := append([]string{i18n.T("All")}, releaseTargets(p)...)
	m.menu(i18n.T("Target"), targets, func(i int) tea.Cmd {
		m.environment = ""
		if i > 0 {
			m.environment = targets[i]
		}
		m.modal = nil
		m.row = 0
		return nil
	})
}
func (m *Model) deliveryKey(p *Project, k string) (bool, tea.Cmd) {
	switch k {
	case "u", "p", "j":
		m.releaseView = map[string]string{"p": "plans", "j": "jobs"}[k]
		m.row = 0
		m.selected = ""
		return true, nil
	case "e":
		m.filterTargets(p)
		return true, nil
	case "n":
		m.newPlan(p)
		return true, nil
	case "h":
		return false, nil
	}
	if m.releaseView == "" {
		return false, nil
	}
	rows := m.deliveryRows(p)
	if m.row >= len(rows) {
		return true, nil
	}
	r := rows[m.row]
	d := r.item
	j := r.job
	if k == "r" && d.ID != "" {
		for _, repo := range tracked(p) {
			if repo.Stream(p.ID) == d.Stream {
				m.release(p, repo)
				break
			}
		}
	}
	if k == "c" && d.Run != "" {
		m.showCommand(d.Run)
	}
	if k == "c" && j.Run != "" {
		m.showCommand(j.Run)
	}
	if k == "enter" {
		if j.ID != "" {
			m.details(j.ID, j.State, j.Root, j.SHA, j.Head, j.Run, j.Agent, i18n.T("Review work before cleanup"))
			return true, nil
		}
		lines := []string{r.plan.Plan.ID, d.ID, d.Key(), d.State + " → " + d.Next, d.SHA, d.Actual, d.Tip, d.Attempt, d.Job, d.Run, d.Fact, d.Rollback}
		for _, ev := range r.plan.Events {
			if ev.Item == d.ID || ev.Action == "cancel" {
				lines = append(lines, ev.Action+" "+ev.ID+" "+ev.Result+" "+ev.Version+" "+ev.Evidence+" "+ev.Reason)
			}
		}
		m.details(r.plan.Summary(), lines...)
	}
	if k == "a" {
		if j.ID != "" {
			m.menu(j.ID, []string{i18n.T("Cancel job"), i18n.T("Clean worktree")}, func(i int) tea.Cmd {
				m.confirm(j.State, j.ID+" "+j.Root+" "+j.SHA, func() tea.Cmd {
					return m.write(func() error {
						if i == 0 {
							return m.app.Jobs.Cancel(j.ID)
						}
						return m.app.Jobs.Cleanup(m.ctx, j.ID)
					})
				})
				return nil
			})
			return true, nil
		}
		m.planActions(r)
	}
	return true, nil
}
func (m *Model) newPlan(p *Project) {
	targets := releaseTargets(p)
	if len(targets) == 0 {
		m.details(i18n.T("N New plan"), i18n.T("Enable release tracking first"))
		return
	}
	target := m.environment
	if !slices.Contains(targets, target) {
		target = "production"
		if !slices.Contains(targets, target) {
			target = targets[0]
		}
	}
	items := func(target string) string {
		var keys []string
		var candidates []string
		for _, r := range tracked(p) {
			if r.Release.Target != target {
				continue
			}
			key := r.Stream(p.ID).Key()
			candidates = append(candidates, key)
			if r.Pending() {
				keys = append(keys, key)
			}
		}
		if len(candidates) == 1 {
			return candidates[0]
		}
		return strings.Join(keys, ",")
	}
	m.form(i18n.T("N New plan"), []string{i18n.T("Target"), "repo/component, …", i18n.T("Method")}, []string{target, items(target), "manual"}, func(s []string) tea.Cmd {
		q := application.Selection{Project: p.ID, Target: s[0], Items: csv(s[1]), Method: s[2]}
		var plan Campaign
		return m.async(func() error { var e error; plan, e = m.app.Delivery.Preview(m.ctx, q); return e }, func() tea.Cmd {
			if len(plan.Blockers) > 0 {
				m.details(i18n.T("Plan"), plan.Blockers...)
				return nil
			}
			lines := []string{plan.Target, plan.Fingerprint}
			for _, it := range plan.Items {
				lines = append(lines, it.Key()+" "+it.SHA+" "+it.Method)
			}
			m.confirm(i18n.T("Save plan"), strings.Join(lines, "\n"), func() tea.Cmd {
				return m.write(func() error { _, e := m.app.Delivery.Freeze(m.ctx, q, plan.Fingerprint); return e })
			})
			return nil
		})
	})
	d := m.modal
	for _, name := range targets {
		d.fields[0].options = append(d.fields[0].options, choice{id: name, caption: name})
	}
	d.changed = func(i int) tea.Cmd {
		if i == 0 && target != d.fields[0].input.Value() {
			target = d.fields[0].input.Value()
			d.fields[1].input.SetValue(items(target))
		}
		return nil
	}
	methods := []string{"manual", "opencode"}
	if m.app.Commands != nil {
		for _, e := range m.app.Commands.List(p) {
			if e.Problem == "" && e.Def.Executor == "process" && e.Def.Cwd == "repo" {
				methods = append(methods, e.Key)
			}
		}
	}
	m.modal.choices(2, methods...)
}
func (m *Model) planActions(r deliveryRow) {
	d, id, c := r.item, r.plan.Plan.ID, m.app.Delivery
	m.menu(r.plan.Summary(), []string{i18n.T("Resume"), i18n.T("Start attempt"), i18n.T("Confirm report"), i18n.T("Rollback"), i18n.T("Cancel plan")}, func(i int) tea.Cmd {
		switch i {
		case 0:
			return m.write(func() error { return c.Reconcile(id) })
		case 1:
			m.confirm(d.Key(), d.Target+" "+d.Method+" "+d.SHA, func() tea.Cmd {
				var ev Observation
				var j Job
				return m.async(func() error {
					var e error
					ev, e = c.Start(m.ctx, id, d.ID)
					if e == nil && ev.Job != "" {
						j, _, e = m.app.Jobs.ForAttempt(m.ctx, ev)
					}
					return e
				}, func() tea.Cmd {
					if ev.Job != "" {
						return m.setupDelivery(j, "")
					} else {
						m.details(d.Key(), id, d.ID, ev.Attempt, d.SHA)
					}
					return m.scan()
				})
			})
		case 2:
			o := r.plan.Event(d.Report)
			if o == nil || d.State != "reported" {
				return m.notify(i18n.T("No records"))
			}
			date := ""
			if !o.Released.IsZero() {
				date = o.Released.Format(time.RFC3339)
			}
			m.form(i18n.T("Confirm report"), []string{i18n.T("Release time RFC3339")}, []string{date}, func(s []string) tea.Cmd {
				at, e := time.Parse(time.RFC3339, s[0])
				if e != nil {
					return m.notify(e.Error())
				}
				m.confirm(d.Key(), strings.Join([]string{d.Target, d.Criterion, d.SHA + " → " + o.SHA, o.Source, o.Version, o.Artifact, o.Evidence, s[0]}, "\n"), func() tea.Cmd { return m.write(func() error { _, e := c.ConfirmReviewed(m.ctx, *o, at); return e }) })
				return nil
			})
		case 3:
			m.form(i18n.T("Rollback"), []string{"SHA", i18n.T("Version / build"), i18n.T("Release time RFC3339"), i18n.T("Reason")}, []string{"", "", "", ""}, func(s []string) tea.Cmd {
				at, e := time.Parse(time.RFC3339, s[2])
				if e != nil {
					return m.notify(e.Error())
				}
				m.confirm(d.Key(), d.Target+" "+d.Fact+" "+strings.Join(s, " "), func() tea.Cmd {
					return m.write(func() error { _, e := m.app.Rollback(m.ctx, d.Project, d.Fact, s[0], s[1], s[3], at); return e })
				})
				return nil
			})
		case 4:
			m.form(i18n.T("Cancel plan"), []string{i18n.T("Reason")}, []string{""}, func(s []string) tea.Cmd {
				m.confirm(id, s[0], func() tea.Cmd { return m.write(func() error { return c.Decide(m.ctx, id, "", "cancel", s[0], "") }) })
				return nil
			})
		}
		return nil
	})
}
func (m *Model) setupDelivery(j Job, prompt string) tea.Cmd {
	s := m.app.Jobs
	m.details(i18n.T("Create worktree"), j.Root+" "+j.SHA)
	var ticket application.Ticket
	return m.async(func() error {
		if e := s.Setup(m.ctx, j); e != nil {
			return e
		}
		var e error
		ticket, e = s.Review(m.ctx, j.ID, prompt)
		return e
	}, func() tea.Cmd {
		run := func() tea.Cmd { return m.write(func() error { return s.Launch(m.ctx, ticket, true) }) }
		if command.Dangerous(ticket.Prompt) || ticket.Plan.Risk() != "" {
			m.confirm(i18n.T("Potentially dangerous action"), strings.Join(ticket.Lines(), "\n"), run)
			return nil
		}
		return run()
	})
}
