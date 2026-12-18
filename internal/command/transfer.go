package command

import (
	"context"
	"fmt"
	"github.com/google/uuid"
	. "github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/platform"
	"github.com/procris/ProjectHub/internal/reuse"
	"os"
	"path"
	"slices"
)

// Transfer selects catalog objects. Never accept caller-supplied blobs or roots.
type Transfer struct {
	Starter, Link string
	Choices       map[string]Choice
}

func (s *Service) transferPlan(ctx context.Context, q Request, installed map[string]CopyFile) (Plan, error) {
	p := Plan{Schema: 1, Command: "transfer", Request: q, Project: q.Project, Title: "Transfer", Steps: []string{"transfer"}}
	t := q.Transfer
	if s.busy() || q.Name != "transfer" || q.Release != nil || q.Task != nil || t == nil || (t.Link == "") == (t.Starter == "") {
		return p, drift
	}
	c := s.Store.Load()
	owner := c.Find(q.Project)
	if owner == nil || owner.Stage == "archived" || len(owner.LinkProblems) > 0 {
		return p, drift
	}
	x := reuse.New(c)
	x.Installed = installed
	var plan Starter
	var selection []Delta
	var evidence []string
	if t.Link != "" {
		r := owner.Relationship(t.Link)
		if r == nil || !r.Active || r.Mode == "reference" {
			return p, drift
		}
		x.Evaluate(ctx, r, "applied", s.Now())
		if !r.Complete || r.Observed == "" || r.State == "invalidated" {
			return p, drift
		}
		evidence = append(evidence, r.Token)
		l := r.Link
		l.Initial = r.Observed
		l.InitialRelease = r.Release
		l.Body = ""
		selection = r.Changes
		plan = Starter{Project: owner.ID, Repo: l.DestinationRepo, Inputs: []Input{{ID: l.ID, Link: l}}, Choices: t.Choices}
	} else {
		saved := owner.Starter(t.Starter)
		if saved == nil || saved.State != "ready" || len(t.Choices) > 0 {
			return p, drift
		}
		plan = *saved
	}
	for _, row := range plan.Inputs {
		if row.Link.Mode == "reference" {
			continue
		}
		r := owner.Relationship(row.ID)
		if r == nil || !r.Active || r.Generation != row.Link.Generation || r.Scope() != row.Link.Scope() || r.Destination == "" || r.DestinationRepo != plan.Repo {
			return p, drift
		}
		src, e := x.Resolve(ctx, r.Link)
		if e != nil || r.Mode == "track" && (src.Revision != row.Link.Initial || src.Release != row.Link.InitialRelease) {
			return p, drift
		}
		evidence = append(evidence, r.Hash, r.Head, x.Projects[r.Source].Hash)
	}
	for _, d := range selection {
		if d.Old != "" && d.Old != d.Path {
			selection = append(selection, Delta{Path: d.Old, Kind: "deleted"})
		}
	}
	repo := owner.Repo(plan.Repo)
	if repo == nil || repo.Inactive {
		return p, drift
	}
	dir, e := platform.Resolve(repo.Path, c.Machine.Roots)
	if e != nil || reuse.Overlap(dir, s.Store.Home) {
		return p, drift
	}
	g, e := snapshot(ctx, dir)
	if e != nil {
		return p, e
	}
	built, e := x.Build(ctx, plan, dir, selection)
	if e != nil {
		return p, e
	}
	if t.Starter != "" && built.Fingerprint != plan.Fingerprint {
		return p, drift
	}
	p.Copy = &built
	p.Blockers = append(p.Blockers, built.Conflicts...)
	for _, change := range g.Files {
		for _, f := range built.Files {
			if f.Kind != "replace" && f.Kind != "add" {
				continue
			}
			if change.Path == f.Destination || change.Old == f.Destination {
				if _, ok := installed[f.Destination]; ok {
					continue
				}
				p.Blockers = append(p.Blockers, "LOCAL_EDIT:"+f.Destination)
			}
		}
	}
	p.Participants = []Participant{{ID: repo.ID, Title: repo.Title, Root: dir}}
	p.Source = fingerprint([]any{s.Store.Machine, owner.Hash, evidence, g.Config, g.Common, g.Branch, g.Head, g.Index})
	p.Fingerprint = p.seal()
	return p, nil
}
func stepName(i int) string { return fmt.Sprintf("transfer/%04d", i+1) }
func (x *execution) trustedTransfer() bool {
	x.mu.Lock()
	defer x.mu.Unlock()
	return x.trusted[x.r.Plan.Fingerprint] && x.ctx.Err() == nil
}
func (x *execution) verifyTransfer() error {
	p := x.r.Plan
	if !x.trustedTransfer() || p.seal() != p.Fingerprint {
		return drift
	}
	installed := map[string]CopyFile{}
	root, e := os.OpenRoot(p.Participants[0].Root)
	if e != nil {
		return drift
	}
	defer root.Close()
	for i, f := range p.Copy.Files {
		if !slices.Contains([]string{"add", "replace"}, f.Kind) {
			continue
		}
		last := x.last(p.Copy.Repo, stepName(i))
		if last.State == "" {
			continue
		}
		if last.Tree != f.After || last.State != "intent" && last.State != "succeeded" {
			return drift
		}
		got, err := reuse.Before(root, f.Destination)
		if err != nil {
			return drift
		}
		if got == f.After {
			installed[f.Destination] = f
			continue
		}
		if last.State != "intent" || last.Parent != f.Before || got != f.Before {
			return drift
		}
	}
	fresh, e := x.transferPlan(x.ctx, p.Request, installed)
	if e != nil || fresh.Fingerprint != p.Fingerprint {
		return drift
	}
	return nil
}
func (x *execution) transfer() error {
	p := x.r.Plan
	t := p.Participants[0]
	root, e := os.OpenRoot(t.Root)
	if e != nil {
		return drift
	}
	defer root.Close()
	idx := reuse.New(x.Store.Load())
	inputs := map[string]Link{}
	for _, row := range p.Copy.Inputs {
		inputs[row.ID] = row.Link
	}
	for i, f := range p.Copy.Files {
		if f.Kind != "add" && f.Kind != "replace" {
			continue
		}
		name := stepName(i)
		last := x.last(t.ID, name)
		current, e := reuse.Before(root, f.Destination)
		if e != nil {
			return drift
		}
		if current == f.After && last.State == "succeeded" {
			continue
		}
		if current != f.Before && (current != f.After || last.State != "intent") {
			return drift
		}
		if current == f.Before {
			l := inputs[f.Input]
			src, e := idx.Resolve(x.ctx, l)
			if e != nil {
				return drift
			}
			b, e := reuse.Read(x.ctx, src, l, f)
			if e != nil || reuse.Digest(b) != f.After {
				return drift
			}
			if e = x.log(EventRecord{Repo: t.ID, Step: name, State: "intent", Parent: f.Before, Tree: f.After}); e != nil {
				return e
			}
			if !x.trustedTransfer() || p.seal() != p.Fingerprint {
				return drift
			}
			if e = installCopy(root, f, b); e != nil {
				return drift
			}
		}
		if got, e := reuse.Before(root, f.Destination); e != nil || got != f.After {
			return drift
		}
		if e = x.log(EventRecord{Repo: t.ID, Step: name, State: "succeeded", Tree: f.After}); e != nil {
			return e
		}
	}
	return x.verifyTransfer()
}
func installCopy(root *os.Root, f CopyFile, b []byte) error {
	dir := path.Dir(f.Destination)
	if got, e := reuse.Before(root, f.Destination); e != nil || got != f.Before {
		return drift
	}
	if e := root.MkdirAll(dir, 0755); e != nil {
		return e
	}
	tmp := path.Join(dir, ".phub-"+uuid.NewString())
	file, e := root.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return e
	}
	defer root.Remove(tmp)
	_, e = file.Write(b)
	if e == nil {
		e = file.Sync()
	}
	closeErr := file.Close()
	if e != nil || closeErr != nil {
		return drift
	}
	if got, e := reuse.Before(root, f.Destination); e != nil || got != f.Before {
		return drift
	}
	if f.Kind == "add" {
		return root.Link(tmp, f.Destination)
	}
	return root.Rename(tmp, f.Destination)
}
