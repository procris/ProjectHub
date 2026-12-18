package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/portfolio"
)

type Registration struct {
	Path, Project, Title, Stage, Repo string
	Tags                              []string
}

type RegistrationError struct {
	Operation          string
	Completed, Pending []string
	Err                error
}

func (e *RegistrationError) Error() string {
	return fmt.Sprintf("%s: %v; completed=%v pending=%v", e.Operation, e.Err, e.Completed, e.Pending)
}
func (e *RegistrationError) Unwrap() error { return e.Err }

func (a App) Register(ctx context.Context, plan Discovery, choices []Registration) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if len(choices) == 0 {
		return nil
	}
	before := plan.catalog
	if plan.inputs == nil || len(before.Diagnostics) > 0 {
		return errors.New("INVALID_DISCOVERY")
	}
	choices = slices.Clone(choices)
	slices.SortFunc(choices, func(x, y Registration) int { return strings.Compare(x.Path, y.Path) })
	groups := map[string][]Registration{}
	var ids []string
	for i, r := range choices {
		v, ok := plan.inputs[r.Path]
		if !ok || !v.Selectable || !domain.ID(r.Project) || i > 0 && choices[i-1].Path == r.Path {
			return errors.New("INVALID_SELECTION")
		}
		if r.Repo == "" {
			r.Repo = "repo-" + v.ID
		}
		if !domain.ID(r.Repo) {
			return errors.New("INVALID_REPO_ID")
		}
		if groups[r.Project] == nil {
			ids = append(ids, r.Project)
		}
		groups[r.Project] = append(groups[r.Project], r)
	}
	slices.Sort(ids)
	hashes := map[string]string{}
	for _, p := range before.Projects {
		hashes[p.ID] = p.Hash
	}
	key, err := json.Marshal([]any{before.Hash, before.Machine.Hash, hashes, groups})
	if err != nil {
		return err
	}
	op := discoveryID(string(key))
	done, err := a.PublishRegistration(ctx, op, ids, func(c domain.Catalog, at time.Time, done []string) ([]domain.Project, error) {
		if before.Hash != c.Hash || before.Machine.Hash != c.Machine.Hash {
			return nil, errors.New("CATALOG_CHANGED")
		}
		for _, p := range c.Projects {
			if !slices.Contains(done, p.ID) && hashes[p.ID] != p.Hash {
				return nil, errors.New("CATALOG_CHANGED")
			}
		}
		for id := range hashes {
			if c.Find(id) == nil {
				return nil, errors.New("CATALOG_CHANGED")
			}
		}
		var projects []domain.Project
		for _, id := range ids {
			if slices.Contains(done, id) {
				continue
			}
			var p domain.Project
			existing := c.Find(id)
			if existing != nil {
				p = *existing
				p.Repos = slices.Clone(p.Repos)
				p.Resources = slices.Clone(p.Resources)
			} else {
				p.Doc = domain.Doc{Schema: 1, Kind: "project", ID: id}
				p.Created = at
			}
			p.Updated = at
			for _, r := range groups[id] {
				if err := ctx.Err(); err != nil {
					return nil, err
				}
				v := plan.inputs[r.Path]
				if err := v.revalidate(ctx, c); err != nil {
					return nil, err
				}
				if existing == nil {
					if r.Title != "" && p.Title != "" && p.Title != r.Title || r.Stage != "" && p.Stage != "" && p.Stage != r.Stage || len(r.Tags) > 0 && len(p.Tags) > 0 && !slices.Equal(p.Tags, r.Tags) {
						return nil, errors.New("GROUP_CONFLICT")
					}
					if r.Title != "" {
						p.Title = r.Title
					}
					if r.Stage != "" {
						p.Stage = r.Stage
					}
					if len(r.Tags) > 0 {
						p.Tags = r.Tags
					}
				}
				if v.Kind == "unversioned" {
					p.Resources = append(p.Resources, domain.Resource{ID: r.Repo, Title: v.Title, Type: "directory", Path: r.Path})
				} else {
					p.Repos = append(p.Repos, domain.Repo{ID: r.Repo, Title: v.Title, Path: r.Path, Ref: v.Ref})
				}
			}
			if p.Title == "" {
				p.Title = plan.inputs[groups[id][0].Path].Title
			}
			if p.Stage == "" {
				p.Stage = "active"
			}
			projects = append(projects, p)
		}
		return projects, nil
	})
	if err == nil {
		return nil
	}
	failure := &RegistrationError{Operation: op, Completed: done, Err: err}
	for _, id := range ids {
		if !slices.Contains(done, id) {
			failure.Pending = append(failure.Pending, id)
		}
	}
	return failure
}

func (v discoveryInput) revalidate(ctx context.Context, c domain.Catalog) error {
	now := v
	if err := now.inspect(ctx, c.Machine.Roots, v.marker != nil); err != nil {
		return err
	}
	if !now.Selectable || !os.SameFile(now.info, v.info) || v.marker != nil && !os.SameFile(now.marker, v.marker) || now.admin != v.admin || now.common != v.common || now.Ref != v.Ref {
		return errors.New("INPUT_CHANGED")
	}
	owned := func(raw string) bool {
		dir, err := portfolio.Resolve(raw, c.Machine.Roots)
		if err != nil {
			return false
		}
		if strings.EqualFold(dir, v.dir) {
			return true
		}
		fi, err := os.Stat(dir)
		return err == nil && os.SameFile(fi, v.info)
	}
	for _, p := range c.Projects {
		for _, r := range p.Repos {
			if owned(r.Path) {
				return errors.New("ALREADY_REGISTERED")
			}
		}
		for _, r := range p.Resources {
			if r.Type == "directory" && owned(r.Path) {
				return errors.New("ALREADY_REGISTERED")
			}
		}
	}
	return nil
}
