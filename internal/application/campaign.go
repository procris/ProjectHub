package application

import (
	"context"
	"errors"
	"fmt"
	"github.com/procris/ProjectHub/internal/command"
	. "github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/gitcli"
	"github.com/procris/ProjectHub/internal/i18n"
	"github.com/procris/ProjectHub/internal/platform"
	"github.com/procris/ProjectHub/internal/storage/markdown"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

type Coordinator struct {
	markdown.Store
	Commands  *command.Service
	Now       func() time.Time
	afterFact func() error
}

var invalid = errors.New("INVALID_RELEASE_INPUT")
var blocked = errors.New("RECONCILE_FIRST")

type Selection struct {
	Project, Target, Method, Task, Previous, Artifact string
	Items                                             []string
	Exclude                                           map[string]string
}

func (c *Coordinator) Snapshot(ctx context.Context, id string) (*Project, Catalog, error) {
	for _, name := range []string{".phub-pending", ".phub-lock"} {
		if _, e := os.Lstat(filepath.Join(c.Home, name)); !os.IsNotExist(e) {
			return nil, Catalog{}, errors.New("WORKSPACE_BUSY")
		}
	}
	cat := c.Load()
	p := cat.Find(id)
	if p == nil || p.Invalid {
		return nil, cat, invalid
	}
	seen := map[string]bool{}
	for _, r := range p.Active() {
		if !r.Release.Enabled {
			continue
		}
		dir, e := platform.Resolve(r.Path, cat.Machine.Roots)
		if e != nil || seen[dir] {
			return nil, cat, errors.New("INVALID_ROOT")
		}
		seen[dir] = true
		if platform.PlainSourceDir(dir) {
			continue
		}
		r.Dir = dir
		p.Streams = append(p.Streams, inspectStreams(ctx, p, r)...)
	}
	return p, cat, nil
}
func (c *Coordinator) binding(cat Catalog, p *Project, it ReleaseItem, task string) (string, error) {
	r := p.Repo(it.Repo)
	if r == nil || r.Inactive || !slices.ContainsFunc(r.Streams(), func(v Repo) bool { return v.Stream(p.ID) == it.Stream }) {
		return "", invalid
	}
	dir, e := platform.Resolve(r.Path, cat.Machine.Roots)
	if e != nil {
		return "", e
	}
	var th, dh string
	if task != "" {
		t := p.Task(task)
		if t == nil {
			return "", invalid
		}
		th = t.Hash
	}
	if it.Method != "manual" && it.Method != "opencode" {
		for _, d := range c.Commands.List(p) {
			if d.Key == it.Method && d.Problem == "" && d.Def.Executor == "process" && d.Def.Cwd == "repo" && (d.Repo == "" || d.Repo == r.ID) {
				dh = d.Hash
			}
		}
		if dh == "" {
			return "", errors.New("INVALID_RELEASE_COMMAND")
		}
	}
	return Seal([]string{p.Hash, cat.Workspace.Hash, cat.Machine.Hash, c.Machine, dir, th, dh, it.Method, it.SHA, it.Artifact}), nil
}
func (c *Coordinator) Preview(ctx context.Context, q Selection) (Campaign, error) {
	result := Campaign{Doc: Doc{Schema: 1, Kind: "release_plan"}, Project: q.Project, Target: q.Target, Task: q.Task, Previous: q.Previous, Excluded: map[string]string{}}
	if q.Target == "" || len(q.Items) == 0 || !cleanValue(q.Artifact) {
		return result, invalid
	}
	for _, reason := range q.Exclude {
		if !cleanValue(reason) {
			return result, invalid
		}
	}
	if q.Method == "" {
		q.Method = "manual"
	}
	p, cat, e := c.Snapshot(ctx, q.Project)
	if e != nil {
		return result, e
	}
	ledger := c.Ledger(p)
	if len(ledger.Problems) > 0 {
		return result, errors.New("INVALID_COORDINATION_RECORD")
	}
	if q.Previous != "" && ledger.Find(q.Previous) == nil {
		return result, invalid
	}
	selected := map[string]bool{}
	for _, key := range q.Items {
		if selected[key] {
			return result, invalid
		}
		selected[key] = true
		var matches []Repo
		for _, v := range p.Streams {
			if v.Release.Target == q.Target && v.Stream(p.ID).Key() == key {
				matches = append(matches, v)
			}
		}
		if len(matches) != 1 {
			return result, errors.New("AMBIGUOUS_OR_UNKNOWN_STREAM")
		}
		r := matches[0]
		_, conflict := p.Latest(r)
		if conflict || !SHA(r.Tip) || r.Problem != "" || r.State == "unknown" && r.Last.SHA != "" || r.State == "ref_behind" || r.State == "diverged" {
			result.Blockers = append(result.Blockers, key+":UNRESOLVED_REVISION")
		}
		it := ReleaseItem{Stream: r.Stream(p.ID), Base: r.Last.SHA, SHA: r.Tip, Paths: r.Paths, Method: q.Method, Artifact: q.Artifact}
		if it.Binding, e = c.binding(cat, p, it, q.Task); e != nil {
			return result, e
		}
		result.Items = append(result.Items, it)
	}
	for _, r := range p.Streams {
		key := r.Stream(p.ID).Key()
		if r.Release.Target == q.Target && r.Pending() && !selected[key] {
			reason := strings.TrimSpace(q.Exclude[key])
			if reason == "" {
				result.Blockers = append(result.Blockers, key+":EXCLUSION_REASON_REQUIRED")
			}
			result.Excluded[key] = reason
		}
	}
	result.Fingerprint = result.Seal()
	return result, nil
}
func (c *Coordinator) Freeze(ctx context.Context, q Selection, expected string) (Campaign, error) {
	plan, e := c.Preview(ctx, q)
	if e != nil {
		return plan, e
	}
	if plan.Fingerprint != expected || len(plan.Blockers) > 0 {
		return plan, errors.New("STALE_OR_BLOCKED_PLAN")
	}
	plan.Doc = markdown.Fresh("release_plan")
	plan.Created = c.Now()
	plan.Creator = c.Machine
	for i := range plan.Items {
		plan.Items[i].ID = markdown.Fresh("item").ID
	}
	e = c.Coordinate(plan.Project, func(l *markdown.Ledger) error {
		if plan.Previous != "" && l.Find(plan.Previous) == nil {
			return invalid
		}
		for _, v := range l.Plans {
			if v.Plan.Fingerprint == expected {
				plan = v.Plan
				return nil
			}
		}
		cat := c.Load()
		for _, it := range plan.Items {
			repo := l.Project.Repo(it.Repo)
			if repo == nil {
				return blocked
			}
			current := *repo
			current.Component.ID = it.Component
			current.Release.Target = it.Target
			current.Release.Criterion = it.Criterion
			if last, conflict := l.Project.Latest(current); conflict || last.SHA != it.Base {
				return blocked
			}
			h, e := c.binding(cat, l.Project, it, plan.Task)
			if e != nil || h != it.Binding {
				return blocked
			}
		}
		return l.Freeze(plan)
	})
	return plan, e
}
func projectView(p *Project, v CampaignView) CampaignView {
	v.Schema = 1
	v.Total = len(v.Plan.Items)
	for _, it := range v.Plan.Items {
		d := Delivery{ReleaseItem: it, State: "pending", Next: "start"}
		for _, r := range p.Streams {
			if it.Stream == r.Stream(p.ID) {
				d.Tip = r.Tip
			}
		}
		var observed time.Time
		for _, ev := range v.Events {
			if ev.Action == "cancel" {
				v.Cancelled = true
			}
			if ev.Item != it.ID {
				continue
			}
			switch ev.Action {
			case "start":
				d.Attempt = ev.Attempt
				d.Job = ev.Job
				d.Run = ""
				d.Report = ""
				d.Actual = ""
				d.State = "uncertain"
				d.Next = "reconcile"
				observed = time.Time{}
			case "launch", "process":
				if ev.Attempt == d.Attempt {
					d.Run = ev.Command
				}
			case "report":
				if ev.Attempt != d.Attempt || ev.Occurred.Before(observed) || d.State == "skipped" || d.State == "superseded" {
					continue
				}
				if ev.Occurred.Equal(observed) {
					d.State = "review"
					d.Next = "inspect"
					continue
				}
				observed = ev.Occurred
				d.Report = ev.ID
				d.Actual = ev.SHA
				d.State = "review"
				d.Next = "inspect"
				if ev.Result == "success" && ev.SHA == it.SHA && (it.Artifact == "" || ev.Artifact == it.Artifact) {
					d.State = "reported"
					d.Next = "confirm"
				}
				if ev.Result == "failed" || ev.Result == "cancelled" {
					d.State = "failed"
					d.Next = "reconcile"
				}
			case "reconciled":
				d.State = "retryable"
				d.Next = "retry"
			case "skip":
				d.State = "skipped"
				d.Next = "inspect"
			case "supersede":
				for _, f := range p.Events {
					if f.ID == ev.Fact && it.Stream.Matches(f) && !p.Voided(ev.Fact) {
						d.State = "superseded"
						d.Fact = ev.Fact
						d.Next = "inspect"
					}
				}
			case "confirm":
				d.State = "review"
				d.Next = "reconcile"
			}
		}
		for _, f := range p.Events {
			if f.Kind != "release" || !it.Stream.Matches(f) || it.SHA != f.SHA || it.Artifact != "" && it.Artifact != f.Artifact {
				continue
			}
			linked := false
			for _, ev := range v.Events {
				if ev.Item != it.ID || ev.Fact != f.ID {
					continue
				}
				if ev.Action == "linked" && ev.Reason != "" {
					linked = true
				}
				if ev.Action == "confirm" && f.Campaign == v.Plan.ID && f.Item == it.ID && ev.Attempt == f.Attempt && ev.Report == f.Report && ev.Source == f.Source && ev.Released.Equal(f.Released) {
					o := v.Event(f.Report)
					linked = o != nil && o.Action == "report" && o.Result == "success" && o.Stream == it.Stream && o.Item == it.ID && o.Attempt == f.Attempt && o.SHA == f.SHA && o.Version == f.Version && o.Artifact == f.Artifact && o.Evidence == f.Evidence
				}
			}
			if !linked {
				continue
			}
			if p.Voided(f.ID) {
				if d.State != "confirmed" {
					d.State = "review"
					d.Next = "reconcile"
				}
				continue
			}
			d.State = "confirmed"
			d.Next = "inspect"
			d.Actual = f.SHA
			d.Fact = f.ID
			for _, rollback := range p.Events {
				if rollback.Rollback != "" && it.Stream.Matches(rollback) && rollback.Released.After(f.Released) && !p.Voided(rollback.ID) {
					d.Rollback = rollback.ID
				}
			}
		}
		switch d.State {
		case "confirmed":
			v.Confirmed++
		case "skipped":
			v.Skipped++
		case "superseded":
			v.Superseded++
		default:
			v.Outstanding++
		}
		v.Items = append(v.Items, d)
	}
	if v.Cancelled {
		for i := range v.Items {
			v.Items[i].Next = "inspect"
		}
	}
	return v
}
func (c *Coordinator) Join(p *Project) []string {
	l := c.Ledger(p)
	p.Jobs = l.Jobs
	supervisor := Supervisor{Coordinator: c}
	for i, j := range p.Jobs {
		p.Jobs[i] = supervisor.live(j)
	}
	for _, raw := range l.Plans {
		v := projectView(p, raw)
		for i, d := range v.Items {
			if d.Attempt != "" && d.Run == "" {
				v.Items[i].Run = c.Commands.Correlated(p.ID, d.Attempt)
				d = v.Items[i]
			}
			if v.Cancelled || d.Next == "inspect" && d.State != "review" {
				continue
			}
			p.Reasons = slices.DeleteFunc(p.Reasons, func(r Reason) bool {
				return (r.Code == "RELEASE_PENDING" || r.Code == "FIRST_RELEASE_PENDING" || r.Code == "PARTIAL_RELEASE") && r.Repo == d.Repo && r.Facts["component_id"] == d.Component && r.Facts["target"] == d.Target && r.Facts["criterion"] == d.Criterion && r.Facts["tip"] == d.SHA
			})
			summary := i18n.T("Plan") + " " + v.Summary() + " · " + d.Key()
			p.Reasons = append(p.Reasons, Reason{Code: "CAMPAIGN_OUTSTANDING", Project: p.ID, Repo: d.Repo, Severity: "warning", Short: summary, Message: summary + " · " + d.State + " · " + d.SHA, Action: d.Next, Facts: map[string]any{"campaign_id": v.Plan.ID, "item_id": d.ID, "component_id": d.Component, "target": d.Target, "criterion": d.Criterion, "tip": d.SHA, "state": d.State, "command_run_id": d.Run}})
		}
		if v.Plan.Created.After(p.Activity) {
			p.Activity = v.Plan.Created
		}
		for _, ev := range v.Events {
			if ev.Received.After(p.Activity) {
				p.Activity = ev.Received
			}
		}
		p.Campaigns = append(p.Campaigns, v)
	}
	for _, j := range p.Jobs {
		if j.State == "failed" || j.State == "unknown" {
			p.Reasons = append(p.Reasons, Reason{Revision: j.State, Project: p.ID, Repo: j.Repo, Code: "JOB_ATTENTION", Severity: "warning", Short: j.State + " " + Short(j.ID), Message: j.ID + " · " + j.State, Action: i18n.T("Inspect job"), Facts: map[string]any{"job_id": j.ID, "tip": j.SHA}})
		}
	}
	return l.Problems
}
func (c *Coordinator) Show(id string) (CampaignView, error) {
	var found CampaignView
	if !ID(id) {
		return found, invalid
	}
	for _, p := range c.Load().Projects {
		l := c.Ledger(p)
		v := l.Find(id)
		if v == nil {
			continue
		}
		if found.Plan.ID != "" || len(l.Problems) > 0 {
			return CampaignView{}, invalid
		}
		found = projectView(p, *v)
		for i, d := range found.Items {
			if d.Attempt != "" && d.Run == "" {
				found.Items[i].Run = c.Commands.Correlated(p.ID, d.Attempt)
			}
		}
	}
	if found.Plan.ID == "" {
		return found, fmt.Errorf("UNKNOWN_CAMPAIGN: %s", id)
	}
	return found, nil
}
func (c *Coordinator) observation(d Delivery, campaign, action string) Observation {
	return Observation{Doc: markdown.Fresh("release_observation"), Stream: d.Stream, Campaign: campaign, Item: d.ID, Attempt: d.Attempt, Received: c.Now(), Action: action}
}
func (c *Coordinator) Start(ctx context.Context, id, item string) (Observation, error) {
	v, e := c.Show(id)
	if e != nil {
		return Observation{}, e
	}
	d := v.Find(item)
	if d == nil {
		return Observation{}, invalid
	}
	cat := c.Load()
	p := cat.Find(v.Plan.Project)
	if p == nil {
		return Observation{}, invalid
	}
	h, e := c.binding(cat, p, d.ReleaseItem, v.Plan.Task)
	if e != nil || h != d.Binding {
		return Observation{}, errors.New("BINDING_CHANGED")
	}
	dir, e := platform.Resolve(p.Repo(d.Repo).Path, cat.Machine.Roots)
	if e != nil {
		return Observation{}, e
	}
	if _, e = gitcli.Resolve(ctx, dir, d.SHA); e != nil {
		return Observation{}, e
	}
	ev := c.observation(*d, id, "start")
	ev.Attempt = markdown.Fresh("attempt").ID
	if d.Method != "manual" {
		ev.Job = markdown.Fresh("job").ID
	}
	e = c.Coordinate(d.Project, func(l *markdown.Ledger) error {
		raw := l.Find(id)
		if raw == nil || raw.Plan.Fingerprint != v.Plan.Fingerprint {
			return blocked
		}
		cat := c.Load()
		bound, err := c.binding(cat, l.Project, d.ReleaseItem, v.Plan.Task)
		if err != nil || bound != d.Binding {
			return blocked
		}
		for _, j := range l.Jobs {
			if j.Repo == d.Repo && (j.State == "running" || j.State == "starting" || j.State == "unknown" || j.State == "cancelling" || j.State == "queued") {
				return blocked
			}
		}
		for _, raw := range l.Plans {
			other := projectView(l.Project, raw)
			for _, current := range other.Items {
				if current.Stream != d.Stream {
					continue
				}
				if current.ID == d.ID && other.Plan.ID == id && (other.Cancelled || other.Plan.Fingerprint != v.Plan.Fingerprint || current.Next != "start" && current.Next != "retry") {
					return blocked
				}
				if current.Attempt != "" && (current.State == "uncertain" || current.State == "review" || current.State == "reported" || current.State == "failed") {
					return blocked
				}
			}
		}
		return l.Observe(ev)
	})
	return ev, e
}
