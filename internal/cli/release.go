package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"github.com/procris/ProjectHub/internal/application"
	"github.com/procris/ProjectHub/internal/command"
	. "github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/i18n"
	"io"
	"strings"
	"time"
)

func coordinate(ctx context.Context, a application.App, op string, args []string, in io.Reader, terminal bool, out, diag io.Writer) int {
	flags := map[string]string{
		"release status": "project target", "release plan": "project target item method task artifact previous exclude fingerprint save",
		"release show": "campaign", "release resume": "campaign", "release start": "campaign item background",
		"release report": "campaign item attempt source event-id result sha version occurred-at released-at evidence artifact target component criterion repo project",
		"release verify": "campaign report verifier", "release confirm": "campaign report released-at",
		"release cancel": "campaign reason", "release decide": "campaign item action reason release",
		"release rollback": "project release sha version released-at reason",
		"job list":         "project", "job show": "job", "job cancel": "job", "job cleanup": "job"}
	spec, ok := flags[op]
	if !ok {
		fmt.Fprintln(diag, "UNKNOWN_OPERATION")
		return 2
	}
	fs := flag.NewFlagSet(op, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	v := map[string]string{}
	q := application.Selection{Exclude: map[string]string{}}
	var save, bg, machine bool
	fs.BoolVar(&machine, "json", false, "")
	bad := errors.New("INVALID_RELEASE_INPUT")
	for _, k := range strings.Fields(spec) {
		switch k {
		case "save":
			fs.BoolVar(&save, k, false, "")
		case "background":
			fs.BoolVar(&bg, k, false, "")
		default:
			fs.Func(k, "", func(s string) error {
				if s == "" || Safe(s) != s {
					return bad
				}
				if k == "item" && op == "release plan" {
					q.Items = append(q.Items, s)
					return nil
				}
				if k == "exclude" {
					key, r, ok := strings.Cut(s, "=")
					if !ok {
						return bad
					}
					q.Exclude[key] = r
					return nil
				}
				if v[k] != "" {
					return bad
				}
				v[k] = s
				return nil
			})
		}
	}
	if err := fs.Parse(args); err != nil || fs.NArg() != 0 {
		if err == flag.ErrHelp {
			fmt.Fprint(out, help())
			return 0
		}
		fmt.Fprintln(diag, bad)
		return 2
	}
	reader := bufio.NewReader(in)
	approve := func(lines ...string) bool {
		if !terminal || in == nil {
			return false
		}
		for _, line := range lines {
			fmt.Fprintln(diag, Safe(line))
		}
		fmt.Fprintln(diag, i18n.T("Type yes to approve"))
		text, err := reader.ReadString('\n')
		return err == nil && strings.TrimSpace(text) == "yes"
	}
	emit := func(x any, err error) int {
		if ctx.Err() != nil {
			return 130
		}
		if err != nil {
			msg := Safe(err.Error())
			fmt.Fprintln(diag, msg)
			if strings.HasPrefix(msg, "INVALID_") || strings.HasPrefix(msg, "UNKNOWN_") || strings.HasPrefix(msg, "AMBIGUOUS") || strings.HasPrefix(msg, "UNREADABLE_") {
				return 2
			}
			return 1
		}
		enc := json.NewEncoder(out)
		if !machine {
			enc.SetIndent("", "  ")
		}
		if enc.Encode(x) != nil {
			return 2
		}
		return 0
	}
	c := a.Delivery
	id, item, project, job := v["campaign"], v["item"], v["project"], v["job"]
	var at time.Time
	var e error
	if v["released-at"] != "" {
		at, e = time.Parse(time.RFC3339, v["released-at"])
		if e != nil {
			return emit(nil, bad)
		}
	}
	denied := errors.New("APPROVAL_REQUIRED")
	result := func(key, s string, e error) int { return emit(map[string]any{"schema": 1, key: s}, e) }
	switch op {
	case "release status":
		p, _, e := c.Snapshot(ctx, project)
		if e != nil {
			return emit(nil, e)
		}
		if len(c.Join(p)) > 0 {
			return emit(nil, bad)
		}
		var streams []any
		var plans []CampaignView
		for _, r := range p.Streams {
			if v["target"] == "" || r.Release.Target == v["target"] {
				streams = append(streams, map[string]any{"stream": r.Stream(project), "state": r.State, "tip": r.Tip, "released_sha": r.Last.SHA, "files": r.Files, "problem": r.Problem})
			}
		}
		for _, plan := range p.Campaigns {
			if v["target"] == "" || plan.Plan.Target == v["target"] {
				plans = append(plans, plan)
			}
		}
		return emit(map[string]any{"schema": 1, "streams": streams, "campaigns": plans}, nil)
	case "release plan":
		q.Project = project
		q.Target = v["target"]
		q.Task = v["task"]
		q.Artifact = v["artifact"]
		q.Method = v["method"]
		q.Previous = v["previous"]
		plan, e := c.Preview(ctx, q)
		if e != nil || !save {
			return emit(plan, e)
		}
		if plan.Fingerprint != v["fingerprint"] || len(plan.Blockers) > 0 {
			return emit(nil, errors.New("STALE_OR_BLOCKED_PLAN"))
		}
		b, _ := json.Marshal(plan)
		if !approve(string(b)) {
			return emit(nil, denied)
		}
		return emit(c.Freeze(ctx, q, plan.Fingerprint))
	case "release show", "release resume":
		if op == "release resume" {
			if e = c.Reconcile(id); e != nil {
				return emit(nil, e)
			}
		}
		view, e := c.Show(id)
		if e == nil {
			if p, _, err := c.Snapshot(ctx, view.Plan.Project); err == nil {
				for i, d := range view.Items {
					for _, r := range p.Streams {
						if r.Stream(p.ID) == d.Stream {
							view.Items[i].Tip = r.Tip
						}
					}
				}
			}
		}
		return emit(view, e)
	case "release start":
		view, e := c.Show(id)
		if e != nil {
			return emit(nil, e)
		}
		d := view.Find(item)
		if d == nil || bg && d.Method == "manual" {
			return emit(nil, bad)
		}
		if d.Method != "manual" && !approve(d.Key(), d.Target, d.SHA, d.Method) {
			return emit(nil, denied)
		}
		ev, e := c.Start(ctx, id, item)
		if e != nil || d.Method == "manual" {
			return emit(ev, e)
		}
		j, orig, e := a.Jobs.ForAttempt(ctx, ev)
		if e != nil {
			return emit(nil, e)
		}
		if !approve("git worktree add", orig, j.Root, j.SHA, j.Attempt) {
			return emit(nil, denied)
		}
		if e = a.Jobs.Setup(ctx, j); e != nil {
			return emit(nil, e)
		}
		t, e := a.Jobs.Review(ctx, j.ID, "")
		if e != nil {
			return emit(nil, e)
		}
		if !approve(t.Lines()...) {
			return emit(nil, denied)
		}
		return emit(ev, a.Jobs.Launch(ctx, t, bg))
	case "release report":
		occurred, e := time.Parse(time.RFC3339, v["occurred-at"])
		if e != nil {
			return emit(nil, bad)
		}
		view, e := c.Show(id)
		if e != nil {
			return emit(nil, e)
		}
		d := view.Find(item)
		if d == nil {
			return emit(nil, bad)
		}
		for k, want := range map[string]string{"project": d.Project, "repo": d.Repo, "component": d.Component, "target": d.Target, "criterion": d.Criterion} {
			if v[k] != "" && v[k] != want {
				return emit(nil, errors.New("STREAM_MISMATCH"))
			}
		}
		return emit(c.Report(Observation{Stream: d.Stream, Campaign: id, Item: item, Attempt: v["attempt"], Source: v["source"], External: v["event-id"], Result: v["result"], SHA: v["sha"], Version: v["version"], Artifact: v["artifact"], Occurred: occurred, Released: at, Evidence: v["evidence"]}))
	case "release confirm", "release verify":
		view, e := c.Show(id)
		if e != nil {
			return emit(nil, e)
		}
		o := view.Event(v["report"])
		if o == nil {
			return emit(nil, bad)
		}
		var fact string
		if op == "release verify" {
			name := v["verifier"]
			if name == "" {
				name = "workspace/verify"
			}
			fact, e = c.Verify(ctx, id, o.ID, name, func(_ context.Context, r command.Review) bool {
				return approve(append(r.Plan.Lines(), r.Lines()...)...)
			})
		} else {
			if at.IsZero() && o.Released.IsZero() {
				fmt.Fprintln(diag, "--released-at RFC3339")
				return 2
			}
			b, _ := json.Marshal(o)
			d := view.Find(o.Item)
			if d == nil || o.Action != "report" {
				return emit(nil, bad)
			}
			if at.IsZero() {
				at = o.Released
			}
			if !approve("Expected: "+d.SHA+" "+d.Artifact, string(b), at.String()) {
				return emit(nil, denied)
			}
			fact, e = c.ConfirmReviewed(ctx, *o, at)
		}
		return result("release_id", fact, e)
	case "release rollback":
		if at.IsZero() {
			return emit(nil, bad)
		}
		if !approve(op, project, v["release"], v["sha"], v["version"], v["released-at"], v["reason"]) {
			return emit(nil, denied)
		}
		fact, e := a.Rollback(ctx, project, v["release"], v["sha"], v["version"], v["reason"], at)
		return result("release_id", fact, e)
	case "release cancel", "release decide":
		action := v["action"]
		if op == "release cancel" {
			action = "cancel"
		}
		if !approve(action, id, item, v["reason"], v["release"]) {
			return emit(nil, denied)
		}
		return result("campaign_id", id, c.Decide(ctx, id, item, action, v["reason"], v["release"]))
	case "job list":
		return emit(map[string]any{"schema": 1, "jobs": a.Jobs.List(project)}, nil)
	default:
		j, e := a.Jobs.Get(job)
		if e != nil || op == "job show" {
			return emit(j, e)
		}
		if !approve(op, j.ID, j.State, j.Root, j.SHA) {
			return emit(nil, denied)
		}
		if op == "job cancel" {
			e = a.Jobs.Cancel(job)
		} else {
			e = a.Jobs.Cleanup(ctx, job)
		}
		return result("job_id", job, e)
	}
}
