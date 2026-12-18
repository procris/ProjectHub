package application

import (
	"context"
	"errors"
	"fmt"
	. "github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/gitcli"
	"github.com/procris/ProjectHub/internal/i18n"
	"github.com/procris/ProjectHub/internal/platform"
	"github.com/procris/ProjectHub/internal/reuse"
	"github.com/procris/ProjectHub/internal/storage/markdown"
	"slices"
	"strings"
	"sync"
)

func (a App) observeLinks(ctx context.Context, c *Catalog, x *reuse.Index) {
	now := a.Commands.Now()
	jobs := make(chan *Relationship)
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			for r := range jobs {
				x.Evaluate(ctx, r, "reviewed", now)
			}
		})
	}
	for _, p := range c.Projects {
		for _, r := range p.Uses {
			jobs <- r
		}
	}
	close(jobs)
	wg.Wait()
	c.Comparisons = int(x.Pairs.Load())
	for _, p := range c.Projects {
		for _, r := range p.Uses {
			for _, run := range p.Commands {
				if key, ok := run.Transfers[r.ID]; ok && key == Seal([]any{r.Generation, r.Observed, r.Release}) {
					r.Run = run.ID
					break
				}
			}
			if !r.Active || r.Mode != "track" || r.Code == "" || r.State == "deferred" {
				continue
			}
			if slices.Contains([]string{"BASE_UNAVAILABLE", "MISSING_OBJECT", "SHALLOW_HISTORY", "INVALID_RELEASE_LEDGER", "INSPECTION_CANCELLED", "INSPECTION_TIMEOUT", "AMBIGUOUS_RELEASE", "INVALID_ROOT"}, r.Problem) {
				c.Diagnostics = append(c.Diagnostics, p.ID+"/"+r.ID+": "+r.Problem)
			}
			label := i18n.T("Upstream change")
			action := i18n.T("Review relationship")
			if !r.Complete {
				label = i18n.T("Upstream unavailable")
				action = i18n.T("Repair relationship")
			}
			if r.Code == "UPSTREAM_WAITING" {
				label = i18n.T("Waiting for release")
			}
			if r.Code == "UPSTREAM_REWRITTEN" {
				label = i18n.T("Upstream history changed")
			}
			if r.Code == "UPSTREAM_RELEASE_INVALIDATED" {
				label = i18n.T("Release invalidated")
			}
			title := r.Source
			if src := x.Projects[r.Source]; src != nil {
				title = Safe(src.Title)
			}
			short := label + " · " + title + " · " + r.Label(false)
			detail := short + " · " + Short(r.Reviewed) + " → " + Short(r.Observed)
			if r.Count > 0 {
				detail += " · " + Safe(r.Changes[0].Path) + " · " + i18n.Count(r.Count, "file", "files")
			}
			if r.Problem != "" {
				detail += " · " + i18n.T(r.Problem)
			}
			p.Reasons = append(p.Reasons, Reason{Code: r.Code, Project: p.ID, Short: short, Message: detail, Action: action, Severity: "warning", Facts: map[string]any{"link_id": r.ID, "generation": r.Generation, "observation_id": r.Observation, "source_project_id": r.Source, "target": r.Watch.Target, "reviewed_revision": r.Reviewed, "observed_revision": r.Observed, "matched_count": r.Count}})
		}
	}
}

var staleLink = errors.New("RELATIONSHIP_CHANGED")

func (a App) CompareLink(ctx context.Context, owner, id, basis string) (Relationship, error) {
	c := a.Load()
	p := c.Find(owner)
	if p == nil || p.Relationship(id) == nil || !slices.Contains([]string{"reviewed", "applied", "current"}, basis) {
		return Relationship{}, errors.New("INVALID_RELATIONSHIP")
	}
	r := p.Relationship(id)
	reuse.New(c).Evaluate(ctx, r, basis, a.Commands.Now())
	return *r, nil
}

// PreviewLink resolves the exact initial pin before the operator approves it.
func (a App) PreviewLink(ctx context.Context, l Link, repin bool) (Link, string, error) {
	c := a.Load()
	p := c.Find(l.Consumer)
	if p == nil {
		return l, "", invalid
	}
	old := p.Relationship(l.ID)
	head := ""
	now := a.Commands.Now()
	if old == nil {
		if l.ID == "" {
			body := l.Body
			l.Doc = markdown.Fresh("relationship")
			l.Body = body
		}
		l.Created = now
		l.Active = true
		l.Generation = 1
	} else {
		head = old.Head
		if old.Hash != l.Hash {
			return l, "", staleLink
		}
		l.Generation = old.Generation
		if repin || l.Scope() != old.Scope() {
			l.Generation++
		} else {
			l.Initial = old.Initial
			l.InitialRelease = old.InitialRelease
			l.Choice = old.Choice
		}
	}
	l.Updated = now
	if l.Mode == "reference" {
		l.Watch = Watch{}
		l.Initial = ""
		l.InitialRelease = ""
		l.Choice = ""
	}
	if l.Active {
		for _, other := range p.Uses {
			if other.ID != l.ID && other.Active && other.Scope() == l.Scope() {
				return l, "", fmt.Errorf("DUPLICATE_LINK:%s", other.ID)
			}
		}
		s, e := reuse.New(c).Resolve(ctx, l)
		if e != nil && !(e.Error() == "FIRST_RELEASE" && l.Mode == "track" && l.Choice == "pending") {
			return l, "", e
		}
		if l.Mode != "reference" && (old == nil || l.Generation != old.Generation) {
			if l.Initial == "" {
				l.Initial = s.Revision
				l.InitialRelease = s.Release
			}
			if l.InitialRelease != s.Release {
				return l, "", staleLink
			}
			if l.Initial != s.Revision {
				if l.Watch.Kind != "branch" {
					return l, "", staleLink
				}
				if direction, e := gitcli.Direction(ctx, s.Dir, l.Initial, s.Revision); e != nil || direction != "forward" {
					return l, "", staleLink
				}
			}
			if l.Initial != "" && l.Resource == "" {
				if _, e := gitcli.Resolve(ctx, s.Dir, l.Initial); e != nil {
					return l, "", e
				}
			}
		}
	}
	if !l.Valid() {
		return l, "", errors.New("INVALID_RELATIONSHIP")
	}
	return l, head, nil
}
func (a App) DecideLink(ctx context.Context, r Relationship, f LinkFact) (LinkFact, error) {
	if f.ID == "" {
		f.Doc = markdown.Fresh("link_event")
	}
	if !ID(f.ID) || !slices.Contains([]string{"task", "snooze", "skip", "adopt", "partial", "rebaseline", "transfer"}, f.Action) || r.Token != reuse.Token(r) {
		return f, staleLink
	}
	f.Payload = Seal([]any{r.Token, f.Action, f.Rationale, f.Until, f.Commit, f.Run, f.Included, f.Outstanding})
	c := a.Load()
	p := c.Find(r.Consumer)
	if p == nil {
		return f, staleLink
	}
	v := p.Relationship(r.ID)
	if v == nil {
		return f, staleLink
	}
	for _, prev := range v.Facts {
		if prev.ID == f.ID {
			if prev.Payload != f.Payload {
				return f, staleLink
			}
			return prev, nil
		}
		if f.Action == "task" && prev.Action == "task" && prev.Observation == r.Observation && prev.Generation == r.Generation {
			return prev, nil
		}
	}
	if v.Head != r.Head || v.Hash != r.Hash || !v.Active || r.Observed == "" || !r.Complete && f.Action != "rebaseline" {
		return f, staleLink
	}
	if v.Mode == "snapshot" && r.Observed != v.Initial {
		return f, staleLink
	}
	f.At = a.Commands.Now().UTC()
	f.Until = f.Until.UTC()
	if f.Action == "snooze" && !f.Until.After(f.At) || f.Action == "partial" && (len(f.Outstanding) == 0 || len(f.Included) == 0) || f.Action == "adopt" && len(f.Outstanding) > 0 {
		return f, staleLink
	}
	if f.Action == "partial" {
		paths := map[string]bool{}
		for _, d := range r.Changes {
			paths[d.Path] = true
		}
		for _, path := range slices.Concat(f.Included, f.Outstanding) {
			if !paths[path] {
				return f, staleLink
			}
			delete(paths, path)
		}
		if len(paths) > 0 {
			return f, staleLink
		}
	}
	if f.Action == "adopt" || f.Action == "skip" || f.Action == "rebaseline" || f.Action == "partial" {
		if strings.TrimSpace(f.Rationale) == "" {
			return f, errors.New("RATIONALE_REQUIRED")
		}
	}
	s, e := reuse.New(c).Resolve(ctx, v.Link)
	if e != nil || s.Binding != r.Binding {
		return f, staleLink
	}
	if r.Resource != "" {
		if s.Revision != r.Observed {
			return f, staleLink
		}
	} else {
		if _, e = gitcli.Resolve(ctx, s.Dir, r.Observed); e != nil {
			return f, staleLink
		}
		if r.Watch.Kind == "release" && s.Release != r.Release {
			return f, staleLink
		}
		if s.Revision != r.Observed && r.Mode != "snapshot" {
			if direction, e := gitcli.Direction(ctx, s.Dir, r.Observed, s.Revision); e != nil || direction != "forward" {
				return f, staleLink
			}
		}
	}
	if f.Commit != "" {
		dest := p.Repo(r.DestinationRepo)
		if dest == nil || !SHA(f.Commit) {
			return f, staleLink
		}
		dir, e := platform.Resolve(dest.Path, c.Machine.Roots)
		if e != nil {
			return f, e
		}
		if _, e = gitcli.Resolve(ctx, dir, f.Commit); e != nil {
			return f, e
		}
	}
	if f.Run != "" {
		run, e := a.Commands.Show(f.Run)
		if e != nil || run.Project != p.ID {
			return f, staleLink
		}
		if plan := run.Plan.Copy; plan != nil {
			matched := false
			for _, in := range plan.Inputs {
				if in.ID == r.ID && in.Link.Generation == r.Generation && in.Link.Initial == r.Observed && in.Link.InitialRelease == r.Release && in.Link.Scope() == r.Scope() {
					matched = true
				}
			}
			if !matched || f.Action == "adopt" && (!plan.Full(r.ID) || run.State != "succeeded") {
				return f, staleLink
			}
		} else if f.Action == "adopt" {
			return f, staleLink
		}
	}
	f.Summary = fmt.Sprintf("%s: %d paths since %s", r.Code, r.Count, r.Basis)
	return a.AppendLink(r, f)
}
