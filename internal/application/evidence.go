package application

import (
	"context"
	"errors"
	"github.com/procris/ProjectHub/internal/command"
	. "github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/gitcli"
	"github.com/procris/ProjectHub/internal/platform"
	"github.com/procris/ProjectHub/internal/storage/markdown"
	"slices"
	"strings"
	"time"
)

func (c *Coordinator) Verify(ctx context.Context, id, report, name string, ask command.Approve) (string, error) {
	v, e := c.Show(id)
	if e != nil {
		return "", e
	}
	o := v.Event(report)
	if o == nil || o.Action != "report" || o.Result != "success" || name == "" {
		return "", invalid
	}
	d := v.Find(o.Item)
	if d == nil || d.Report != report || d.State != "reported" || d.Method == name {
		return "", blocked
	}
	plan, e := c.Commands.Plan(ctx, command.Request{Project: d.Project, Name: name, Repos: []string{d.Repo}})
	if e != nil {
		return "", e
	}
	proof, e := c.Commands.Verify(ctx, plan, command.VerifyRequest{Stream: o.Stream, Source: o.Source, External: o.External}, ask)
	if e != nil || proof.SHA != o.SHA || proof.Version != o.Version || proof.Artifact != o.Artifact || CleanEvidence(proof.Evidence) != o.Evidence {
		return "", blocked
	}
	return c.confirm(ctx, id, report, proof.Released, "verified", plan.Fingerprint, o.Hash)
}
func cleanValue(s string) bool { return len(s) <= 512 && s == Safe(s) && !strings.Contains(s, "://") }
func (c *Coordinator) Report(in Observation) (Observation, error) {
	v, e := c.Show(in.Campaign)
	if e != nil {
		return Observation{}, e
	}
	d := v.Find(in.Item)
	if d == nil || !ID(in.Attempt) || !ID(in.Source) || !ID(in.External) || in.Occurred.IsZero() || in.Occurred.After(c.Now()) || in.Released.After(c.Now()) || !slices.Contains([]string{"started", "failed", "success", "cancelled"}, in.Result) || !cleanValue(in.Version) || !cleanValue(in.Artifact) {
		return Observation{}, invalid
	}
	if in.Stream != (Stream{}) && in.Stream != d.Stream {
		return Observation{}, errors.New("STREAM_MISMATCH")
	}
	ev := c.observation(*d, in.Campaign, "report")
	ev.Attempt = in.Attempt
	ev.Source = in.Source
	ev.External = in.External
	ev.Result = in.Result
	ev.Occurred = in.Occurred.UTC()
	ev.SHA = in.SHA
	ev.Artifact = in.Artifact
	ev.Version = in.Version
	ev.Released = in.Released.UTC()
	ev.Evidence = CleanEvidence(in.Evidence)
	if ev.SHA != "" && !SHA(ev.SHA) || in.Evidence != "" && ev.Evidence == "" || ev.Result == "success" && (!SHA(ev.SHA) || strings.TrimSpace(ev.Version) == "" || ev.Evidence == "") {
		return Observation{}, invalid
	}
	normalize := func(o Observation) string { o.Doc = Doc{}; o.Sequence = 0; o.Received = time.Time{}; return Seal(o) }
	e = c.Coordinate(d.Project, func(l *markdown.Ledger) error {
		valid := false
		for _, plan := range l.Plans {
			for _, prev := range plan.Events {
				if prev.Action == "start" && prev.Campaign == ev.Campaign && prev.Item == ev.Item && prev.Attempt == ev.Attempt {
					valid = true
				}
				if prev.Action == "report" && prev.Source == ev.Source && prev.External == ev.External {
					if normalize(prev) != normalize(ev) {
						return errors.New("EVENT_CONFLICT")
					}
					ev = prev
					return nil
				}
			}
		}
		if !valid {
			return invalid
		}
		return l.Observe(ev)
	})
	return ev, e
}
func (c *Coordinator) Confirm(ctx context.Context, id, report string, at time.Time) (string, error) {
	return c.confirm(ctx, id, report, at, "manual", "", "")
}
func (c *Coordinator) ConfirmReviewed(ctx context.Context, o Observation, at time.Time) (string, error) {
	if o.Hash == "" {
		return "", invalid
	}
	return c.confirm(ctx, o.Campaign, o.ID, at, "manual", "", o.Hash)
}
func (c *Coordinator) confirm(ctx context.Context, id, report string, at time.Time, source, verifier, expected string) (string, error) {
	v, e := c.Show(id)
	if e != nil {
		return "", e
	}
	o := v.Event(report)
	if o == nil || o.Action != "report" || o.Result != "success" || expected != "" && o.Hash != expected {
		return "", invalid
	}
	d := v.Find(o.Item)
	if d == nil || d.SHA != o.SHA || o.Stream != d.Stream || d.Artifact != "" && o.Artifact != d.Artifact || d.Attempt != o.Attempt || !HTTP(o.Evidence) || o.Version == "" {
		return "", blocked
	}
	if at.IsZero() {
		at = o.Released
	}
	if at.IsZero() || at.After(c.Now()) || !o.Released.IsZero() && !at.Equal(o.Released) {
		return "", errors.New("ACTUAL_TIME_REQUIRED")
	}
	cat := c.Load()
	p := cat.Find(d.Project)
	if p == nil || p.Repo(d.Repo) == nil {
		return "", invalid
	}
	dir, e := platform.Resolve(p.Repo(d.Repo).Path, cat.Machine.Roots)
	if e != nil {
		return "", e
	}
	if _, e = gitcli.Resolve(ctx, dir, d.SHA); e != nil {
		return "", e
	}
	op := c.observation(*d, id, "confirm")
	op.SHA = d.SHA
	op.Report = report
	op.Fact = markdown.Fresh("release").ID
	op.Source = source
	op.Verifier = verifier
	op.Released = at.UTC()
	e = c.Coordinate(d.Project, func(l *markdown.Ledger) error {
		raw := l.Find(id)
		if raw == nil || raw.Plan.Fingerprint != v.Plan.Fingerprint {
			return blocked
		}
		current := projectView(l.Project, *raw)
		it := current.Find(d.ID)
		if it == nil || it.Attempt != d.Attempt || it.State == "skipped" || it.State == "superseded" || raw.Event(report) == nil || raw.Event(report).Hash != o.Hash {
			return blocked
		}
		for _, prev := range raw.Events {
			if prev.Action == "confirm" && prev.Item == d.ID && !l.Project.Voided(prev.Fact) {
				if prev.Report != report || !prev.Released.Equal(at) || prev.Source != source || prev.Verifier != verifier {
					return blocked
				}
				op = prev
				return nil
			}
		}
		if it.Report != report || it.State != "reported" {
			return blocked
		}
		for _, fact := range l.Project.Events {
			if d.Stream.Matches(fact) && fact.Released.Equal(at) && !l.Project.Voided(fact.ID) {
				return errors.New("REVIEW_EXISTING_FACT")
			}
		}
		return l.Observe(op)
	})
	if e != nil {
		return "", e
	}
	ev := Event{Doc: Doc{ID: op.Fact, Kind: "release", Schema: 1}, Project: d.Project, Repo: d.Repo, Component: d.Component, Target: d.Target, Criterion: d.Criterion, Campaign: id, Item: d.ID, Attempt: d.Attempt, Report: report, Source: source, SHA: d.SHA, Artifact: o.Artifact, Version: o.Version, Released: op.Released, Recorded: c.Now(), Evidence: CleanEvidence(o.Evidence)}
	e = c.Coordinate(d.Project, func(l *markdown.Ledger) error {
		raw := l.Find(id)
		if raw == nil || raw.Event(report) == nil || raw.Event(report).Hash != o.Hash || raw.Plan.Fingerprint != v.Plan.Fingerprint {
			return blocked
		}
		for _, f := range l.Project.Events {
			if f.ID == ev.ID {
				if l.Project.Voided(f.ID) || f.Report != ev.Report || !d.Stream.Matches(f) || ev.SHA != f.SHA || f.Artifact != ev.Artifact || f.Version != ev.Version {
					return blocked
				}
				return nil
			}
			if d.Stream.Matches(f) && f.Released.Equal(at) && !l.Project.Voided(f.ID) {
				return blocked
			}
		}
		return l.Confirm(ev)
	})
	if e != nil {
		return "", e
	}
	if c.afterFact != nil {
		if err := c.afterFact(); err != nil {
			return "", err
		}
	}
	return ev.ID, c.Reconcile(id)
}
func (c *Coordinator) Reconcile(id string) error {
	v, e := c.Show(id)
	if e != nil {
		return e
	}
	for _, d := range v.Items {
		if d.State != "confirmed" {
			continue
		}
		e = c.Coordinate(d.Project, func(l *markdown.Ledger) error {
			raw := l.Find(id)
			if raw == nil || l.Project.Voided(d.Fact) {
				return blocked
			}
			for _, o := range raw.Events {
				if o.Action == "linked" && o.Fact == d.Fact {
					return nil
				}
			}
			ev := c.observation(d, id, "linked")
			ev.Fact = d.Fact
			return l.Observe(ev)
		})
		if e != nil {
			return e
		}
	}
	return nil
}
func (c *Coordinator) Decide(ctx context.Context, id, item, action, reason, fact string) error {
	v, e := c.Show(id)
	if e != nil {
		return e
	}
	if strings.TrimSpace(reason) == "" || !cleanValue(reason) {
		return invalid
	}
	d := v.Find(item)
	if action == "cancel" {
		d = &Delivery{ReleaseItem: ReleaseItem{Stream: Stream{Project: v.Plan.Project}}}
	} else if d == nil || v.Cancelled || d.State == "confirmed" {
		return blocked
	}
	ev := c.observation(*d, id, action)
	ev.Reason = reason
	ev.Fact = fact
	switch action {
	case "skip":
		if d.Next != "start" && d.Next != "retry" {
			return blocked
		}
	case "reconciled":
		if d.State != "failed" {
			return blocked
		}
	case "cancel":
	case "supersede", "linked":
		cat := c.Load()
		p := cat.Find(d.Project)
		if p == nil || p.Voided(fact) || p.Repo(d.Repo) == nil {
			return invalid
		}
		ok := false
		for _, f := range p.Events {
			if f.ID == fact && d.Stream.Matches(f) && f.Kind == "release" {
				if action == "linked" {
					ok = f.SHA == d.SHA && (d.Artifact == "" || d.Artifact == f.Artifact)
					if ev.Attempt == "" {
						ev.Attempt = "manual"
					}
				} else {
					dir, e := platform.Resolve(p.Repo(d.Repo).Path, cat.Machine.Roots)
					if e != nil {
						return e
					}
					_, e = gitcli.Evidence(ctx, dir, "ancestor", d.SHA, f.SHA)
					ok = e == nil && f.SHA != d.SHA
				}
			}
		}
		if !ok {
			return blocked
		}
	default:
		return invalid
	}
	e = c.Coordinate(v.Plan.Project, func(l *markdown.Ledger) error {
		raw := l.Find(id)
		if raw == nil || len(raw.Events) != len(v.Events) || l.Project.Voided(fact) && fact != "" {
			return blocked
		}
		return l.Observe(ev)
	})
	if e == nil && action == "cancel" {
		s := Supervisor{Coordinator: c}
		for _, j := range s.List(v.Plan.Project) {
			if j.Campaign == id && j.State == "running" {
				if err := s.Cancel(j.ID); err != nil {
					return err
				}
			}
		}
	}
	return e
}
func (a App) Rollback(ctx context.Context, project, id, sha, version, reason string, at time.Time) (string, error) {
	cat := a.Load()
	p := cat.Find(project)
	if p == nil || p.Voided(id) || !SHA(sha) || !cleanValue(reason) || strings.TrimSpace(reason) == "" {
		return "", invalid
	}
	for _, old := range p.Events {
		if old.ID == id && old.Kind == "release" && at.After(old.Released) {
			r := p.Repo(old.Repo)
			if r == nil {
				return "", invalid
			}
			dir, e := platform.Resolve(r.Path, cat.Machine.Roots)
			if e != nil {
				return "", e
			}
			if _, e = gitcli.Evidence(ctx, dir, "ancestor", sha, old.SHA); e != nil || sha == old.SHA {
				return "", invalid
			}
			v := *r
			v.Component.ID = old.Component
			v.Release.Target = old.Target
			v.Release.Criterion = old.Criterion
			if last, conflict := p.Latest(v); conflict || last.ID != id {
				return "", blocked
			}
			return a.Record(ctx, p, cat.Machine.Roots, Event{Doc: markdown.Fresh("release"), Repo: r.ID, Component: DefaultComponent(old.Component), Criterion: old.Criterion, Target: old.Target, SHA: sha, Version: version, Released: at, Rollback: id, Reason: reason})
		}
	}
	return "", invalid
}
