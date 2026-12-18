package application

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	. "github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/i18n"
)

// ResumeItem exposes only identifiers and machine states. Localized labels,
// project prose and command evidence never enter the JSON contract.
type ResumeItem struct {
	Kind     string     `json:"kind"`
	ID       string     `json:"id,omitempty"`
	Item     string     `json:"item_id,omitempty"`
	Event    string     `json:"event_id,omitempty"`
	Repo     string     `json:"repo_id,omitempty"`
	State    string     `json:"state,omitempty"`
	At       *time.Time `json:"at,omitempty"`
	Text     string     `json:"-"`
	priority int
}

type ResumeSection struct {
	Key   string       `json:"key"`
	Title string       `json:"-"`
	Items []ResumeItem `json:"items"`
}

type ResumeReport struct {
	Schema      int             `json:"schema"`
	Project     string          `json:"project_id"`
	Complete    bool            `json:"complete"`
	Diagnostics []string        `json:"diagnostics"`
	Activity    *time.Time      `json:"last_activity"`
	From        time.Time       `json:"from"`
	To          time.Time       `json:"to"`
	Sections    []ResumeSection `json:"sections"`
	Lines       []string        `json:"-"`
	Snapshot    *Project        `json:"-"`
}

func (a App) Resume(ctx context.Context, id string) (ResumeReport, error) {
	if err := ctx.Err(); err != nil {
		return ResumeReport{}, err
	}
	c, err := a.ReadOnly()
	if err != nil {
		return ResumeReport{}, err
	}
	if !ID(id) || c.Find(id) == nil {
		return ResumeReport{}, errors.New(i18n.T("Project not found: ") + Safe(id))
	}
	c = a.inspect(ctx, c, id)
	if err := ctx.Err(); err != nil {
		return ResumeReport{}, err
	}
	return BuildResume(c.Find(id), a.Commands.Now(), len(c.Diagnostics) > 0), nil
}

func ResumeDays(m Machine) int {
	if m.ResumeDays == nil {
		return 14
	}
	return *m.ResumeDays
}

func SuggestResume(p *Project, m Machine, now time.Time) bool {
	days := ResumeDays(m)
	if p == nil || days <= 0 || p.Stage == "archived" {
		return false
	}
	if p.Stage == "paused" {
		return true
	}
	last := resumeEvents(p, nil)
	return !last.IsZero() && !last.After(now.UTC().AddDate(0, 0, -days))
}

func resumeDate(t time.Time) string {
	if t.IsZero() {
		return i18n.T("unknown")
	}
	return t.Local().Format("2006-01-02 15:04")
}

func resumeTime(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	u := t.UTC()
	return &u
}

// Use event timestamps only. Project.Activity also includes filesystem mtimes.
func resumeEvents(p *Project, visit func(ResumeItem)) time.Time {
	var last time.Time
	event := func(at time.Time, x ResumeItem) {
		if at.After(last) {
			last = at
		}
		if visit != nil {
			x.At = resumeTime(at)
			visit(x)
		}
	}
	for _, t := range p.Tasks {
		if t.Status != "archived" {
			event(cmp.Or(t.Updated, t.Created), ResumeItem{Kind: "task", ID: t.ID, State: t.Status, Text: t.Title})
		}
	}
	for _, c := range p.Changes {
		if t := p.Task(c.Task); t != nil && t.Status != "archived" {
			event(c.Recorded, ResumeItem{Kind: "task", ID: t.ID, Event: c.ID, State: c.To, Text: t.Title + " → " + c.To})
		}
	}
	for _, d := range p.Decisions {
		event(d.Recorded, ResumeItem{Kind: "decision", ID: d.ID, Text: d.Title})
	}
	for _, r := range p.Commands {
		event(r.At, ResumeItem{Kind: "command", ID: r.ID, State: r.State, Text: r.Title + " · " + r.State})
	}
	for _, r := range p.Runs {
		event(cmp.Or(r.End, r.Start), ResumeItem{Kind: "run", ID: r.ID, State: r.Status, Text: r.Tool + " · " + r.Status})
	}
	var commits []Commit
	for _, r := range p.Active() {
		commits = append(commits, r.Log...)
		commits = append(commits, Commit{SHA: r.Last.SHA, Abbrev: r.BaseAbbrev})
	}
	for _, e := range p.Events {
		commits = append(commits, Commit{SHA: e.SHA})
	}
	prefixes := GitPrefixes(commits)
	for _, e := range p.Events {
		if r := p.Repo(e.Repo); r != nil && r.Inactive {
			continue
		}
		event(cmp.Or(e.Recorded, e.Released), ResumeItem{Kind: "release", ID: e.ID, Repo: e.Repo, State: e.Kind, Text: e.Repo + " · " + e.Version + " · " + prefixes[e.SHA]})
	}
	for _, v := range p.Campaigns {
		x := ResumeItem{Kind: "campaign", ID: v.Plan.ID, Text: v.Summary()}
		event(v.Plan.Created, x)
		for _, e := range v.Events {
			x.Item = e.Item
			x.Event = e.ID
			x.State = e.Action
			event(cmp.Or(e.Received, e.Occurred), x)
		}
	}
	for _, r := range p.Uses {
		if !r.Active {
			continue
		}
		for _, e := range r.Facts {
			event(e.At, ResumeItem{Kind: "relationship", ID: r.ID, Event: e.ID, State: e.Action, Text: r.Source + " · " + e.Action})
		}
	}
	for _, r := range p.Repos {
		if r.Inactive {
			continue
		}
		for _, c := range r.Log {
			event(c.At, ResumeItem{Kind: "commit", ID: c.SHA, Repo: r.ID, Text: prefixes[c.SHA] + " " + c.Title + " · " + r.Title})
		}
	}
	return last
}

func compareResume(x, y ResumeItem) int {
	if x.priority != y.priority {
		return cmp.Compare(x.priority, y.priority)
	}
	var a, b time.Time
	if x.At != nil {
		a = *x.At
	}
	if y.At != nil {
		b = *y.At
	}
	return cmp.Or(b.Compare(a), cmp.Compare(x.Kind, y.Kind), cmp.Compare(x.ID, y.ID), cmp.Compare(x.Item, y.Item), cmp.Compare(x.Repo, y.Repo), cmp.Compare(x.State, y.State), cmp.Compare(x.Event, y.Event))
}

func BuildResume(p *Project, now time.Time, partial bool) ResumeReport {
	now = now.UTC()
	r := ResumeReport{Schema: 1, Project: p.ID, Snapshot: p, Complete: !partial && !p.Invalid, Diagnostics: []string{}, From: now.AddDate(0, 0, -14), To: now}
	if !r.Complete {
		r.Diagnostics = append(r.Diagnostics, "INCOMPLETE_COVERAGE")
	}
	next := ResumeSection{"next", i18n.T("Next step"), []ResumeItem{}}
	work := ResumeSection{"interrupted", i18n.T("Interrupted work"), []ResumeItem{}}
	tasks := ResumeSection{"tasks", i18n.T("Tasks"), []ResumeItem{}}
	context := ResumeSection{"context", i18n.T("Context"), []ResumeItem{}}
	recent := ResumeSection{"recent", i18n.T("Recent") + " " + resumeDate(r.From) + " – " + resumeDate(now), []ResumeItem{}}
	last := resumeEvents(p, func(x ResumeItem) {
		if x.At != nil && !x.At.Before(r.From) && !x.At.After(now) {
			recent.Items = append(recent.Items, x)
		}
		// Put open upstream reviews before historical context.
		x.priority = 6
		switch x.Kind {
		case "decision", "commit":
			context.Items = append(context.Items, x)
		case "release":
			if x.State == "release" && !p.Voided(x.ID) {
				context.Items = append(context.Items, x)
			}
		}
	})
	r.Activity = resumeTime(last)
	var best ResumeItem
	action := func(s *ResumeSection, x ResumeItem) {
		if p.Stage == "archived" {
			return
		}
		if best.Kind == "" || compareResume(x, best) < 0 {
			best = x
		}
		s.Items = append(s.Items, x)
	}
	for _, b := range p.Batches {
		for _, it := range b.Items {
			if it.Project == p.ID {
				action(&work, ResumeItem{Kind: "batch", ID: b.ID, State: it.State, At: resumeTime(b.Created), Text: i18n.T("Batches") + " · " + b.Action + " · " + it.State})
			}
		}
	}
	for _, c := range p.Commands {
		if c.State == "succeeded" || c.State == "finished_local" || c.State == "skipped" {
			continue
		}
		priority := 0
		if c.State == "failed" && c.Code != "" && c.Code != "COMMAND_UNCERTAIN" {
			priority = 5
		}
		action(&work, ResumeItem{Kind: "command", ID: c.ID, State: c.State, priority: priority, At: resumeTime(c.At), Text: i18n.T("Inspect command history before resuming") + " · " + c.Title + " · " + c.State})
	}
	for _, v := range p.Campaigns {
		if v.Cancelled {
			continue
		}
		for _, d := range v.Items {
			if d.State == "confirmed" || d.State == "skipped" || d.State == "superseded" || d.Next == "inspect" && d.State != "review" {
				continue
			}
			priority := 1
			if d.State == "uncertain" {
				priority = 0
			}
			action(&work, ResumeItem{Kind: "campaign", ID: v.Plan.ID, Item: d.ID, State: d.State, priority: priority, At: resumeTime(v.Plan.Created), Text: i18n.T("Plan") + " " + v.Summary() + " · " + d.Key() + " · " + i18n.T(d.State)})
		}
	}
	for _, t := range p.Tasks {
		if t.Status == "done" || t.Status == "archived" {
			continue
		}
		due, rem := t.NextDeadline(), t.NextReminder()
		if !t.Due.IsZero() && t.Due.Equal(t.Remind) {
			due = rem
		}
		x := ResumeItem{Kind: "task", ID: t.ID, State: t.Status, priority: 5, Text: i18n.T(t.Status) + " · " + t.Title}
		switch {
		case !due.IsZero() && due.Before(now):
			x.priority = 2
			x.Text = i18n.T("Overdue") + " · " + x.Text
			x.At = resumeTime(due)
		case t.Status == "doing":
			x.priority = 3
		case t.Status != "review" && t.Status != "todo" && rem.IsZero() && due.IsZero():
			continue
		}
		if !rem.IsZero() {
			x.Text += " · " + i18n.T("Reminder") + " " + resumeDate(rem)
		}
		if !due.IsZero() && x.At == nil {
			x.Text += " · " + i18n.T("Due") + " " + resumeDate(due)
		}
		if (t.DueSnooze.After(now) || t.Snooze.After(now)) && x.priority != 2 {
			if p.Stage != "archived" {
				tasks.Items = append(tasks.Items, x)
			}
		} else {
			action(&tasks, x)
		}
	}
	for _, l := range p.Uses {
		if !l.Active || l.Until.After(now) || l.State == "deferred" {
			continue
		}
		x := ResumeItem{Kind: "relationship", ID: l.ID, State: l.State, priority: 4, Text: i18n.T("Review relationship") + " · " + l.Source + " · " + i18n.T(l.State)}
		if l.Stale {
			x.Text += " · " + i18n.T("stale")
		}
		if l.Run != "" && (l.Applied != l.Observed || l.AppliedRelease != l.Release) {
			action(&work, ResumeItem{Kind: "transfer", ID: l.Run, Item: l.ID, priority: 5, Text: i18n.T("A Compare and confirm adoption") + " · " + l.Source})
		}
		if l.Mode == "track" && l.Code != "" {
			action(&context, x)
		} else if l.Stale || !l.Complete {
			context.Items = append(context.Items, x)
		}
	}
	for _, repo := range p.Repos {
		if !repo.Inactive && (repo.Problem != "" || repo.State == "unknown") {
			r.Complete = false
			r.Diagnostics = append(r.Diagnostics, repo.ID+":REPOSITORY_UNAVAILABLE")
			x := ResumeItem{Kind: "repository", ID: repo.ID, State: "unknown", priority: 5, Text: repo.Title + " · " + i18n.T("unknown")}
			if strings.Contains(repo.Problem, i18n.T(" · stale: ")) {
				x.State = "stale"
				x.Text += " · " + i18n.T("stale")
			}
			context.Items = append(context.Items, x)
		}
	}
	switch {
	case strings.TrimSpace(p.Next) != "":
		next.Items = []ResumeItem{{Kind: "manual", Text: p.Next}}
	case best.Kind != "":
		best.Text = i18n.T("Suggested") + ": " + best.Text
		next.Items = []ResumeItem{best}
	default:
		next.Items = []ResumeItem{{Kind: "empty", Text: i18n.T("No records")}}
	}
	r.Sections = []ResumeSection{next, work, tasks, context, recent}
	r.Lines = []string{i18n.T("Resume project") + " · " + p.ID + " · " + i18n.T("Last activity") + ": " + resumeDate(last)}
	if !r.Complete {
		r.Lines = append(r.Lines, i18n.T("Incomplete coverage"))
	}
	for _, s := range r.Sections {
		slices.SortFunc(s.Items, compareResume)
		r.Lines = append(r.Lines, s.Title)
		if len(s.Items) == 0 {
			r.Lines = append(r.Lines, "  "+i18n.T("No records"))
		}
		for _, x := range s.Items {
			r.Lines = append(r.Lines, "  "+x.Label())
		}
	}
	return r
}

func (x ResumeItem) Label() string {
	if x.Kind == "manual" || x.Kind == "empty" {
		return Safe(x.Text)
	}
	label := i18n.T(x.Kind) + " · " + Safe(x.Text)
	if x.Kind != "commit" {
		label += " · " + x.ID
	}
	if x.Item != "" {
		label += "/" + x.Item
	}
	if x.At != nil {
		label += " · " + resumeDate(*x.At)
	} else if x.Kind == "decision" || x.Kind == "commit" || x.Kind == "release" || x.Kind == "command" {
		label += " · " + resumeDate(time.Time{})
	}
	return Safe(label)
}
