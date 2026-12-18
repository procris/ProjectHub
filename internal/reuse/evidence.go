// Package reuse evaluates one-hop relationships against one catalog snapshot.
package reuse

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	. "github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/gitcli"
	"github.com/procris/ProjectHub/internal/platform"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type Index struct {
	// Installed contains journaled operations only. Reconstruct the approved
	// preview after verifying actual bytes against the recorded after hash.
	Installed map[string]CopyFile
	Projects  map[string]*Project
	Roots     map[string]string
	cache     sync.Map
	Pairs     atomic.Int64
}

func New(c Catalog) *Index {
	x := &Index{Projects: map[string]*Project{}, Roots: c.Machine.Roots}
	for _, p := range c.Projects {
		x.Projects[p.ID] = p
	}
	return x
}
func cached[T any](x *Index, key string, fn func() (T, error)) (T, error) {
	v, _ := x.cache.LoadOrStore(key, sync.OnceValues(fn))
	return v.(func() (T, error))()
}

type Source struct {
	Dir, Revision, Release, Ref, Binding string
	Component                            Component
	Size                                 int64
	Dirty                                []FileChange
}

func (s Source) Match(l Link, path string) bool {
	return s.Component.Match(path) && (Component{Include: l.Include, Exclude: l.Exclude}).Match(path)
}
func Digest(b []byte) string { return fmt.Sprintf("sha256:%x", sha256.Sum256(b)) }

const MaxFile = 8 << 20

func ResourceBytes(path string) ([]byte, error) {
	real, e := filepath.EvalSymlinks(path)
	if e != nil || real != filepath.Clean(path) {
		return nil, errors.New("UNSAFE_RESOURCE")
	}
	st, e := os.Lstat(path)
	if e != nil || !st.Mode().IsRegular() || st.Size() > MaxFile {
		return nil, errors.New("UNSAFE_RESOURCE")
	}
	file, e := os.Open(path)
	if e != nil {
		return nil, e
	}
	defer file.Close()
	current, e := file.Stat()
	if e != nil || !os.SameFile(st, current) {
		return nil, errors.New("RESOURCE_CHANGED")
	}
	b, e := io.ReadAll(io.LimitReader(file, MaxFile+1))
	if e != nil || int64(len(b)) != st.Size() {
		return nil, errors.New("RESOURCE_CHANGED")
	}
	return b, nil
}
func (x *Index) Resolve(ctx context.Context, l Link) (Source, error) {
	var s Source
	if ctx.Err() != nil {
		return s, errors.New("INSPECTION_CANCELLED")
	}
	p := x.Projects[l.Source]
	if p == nil {
		return s, errors.New("MISSING_SOURCE")
	}
	if p.Stage == "archived" {
		return s, errors.New("ARCHIVED_SOURCE")
	}
	if l.Resource != "" {
		for _, d := range p.Docs() {
			if d.ID == l.Resource {
				if l.Mode == "reference" {
					return s, nil
				}
				if d.Type != "file" && d.Type != "obsidian" {
					return s, errors.New("UNSUPPORTED_RESOURCE")
				}
				raw := d.Path
				if rest, ok := strings.CutPrefix(raw, "root://"); ok {
					k, rel, _ := strings.Cut(rest, "/")
					raw = filepath.Join(x.Roots[k], rel)
				}
				path, e := platform.DocumentPath(d, x.Roots)
				if e != nil {
					return s, errors.New("MISSING_RESOURCE")
				}
				if d.Type == "obsidian" {
					if info, e := os.Stat(raw); e == nil && info.IsDir() {
						note := d.Note
						if !strings.HasSuffix(strings.ToLower(note), ".md") {
							note += ".md"
						}
						raw = filepath.Join(raw, note)
					}
				}
				if filepath.Clean(raw) != path {
					return s, errors.New("UNSAFE_RESOURCE")
				}
				return cached(x, "file:"+path, func() (Source, error) {
					b, e := ResourceBytes(path)
					if e != nil {
						return Source{}, errors.New("UNSAFE_RESOURCE")
					}
					return Source{Dir: path, Revision: Digest(b), Size: int64(len(b)), Binding: Seal(path)}, nil
				})
			}
		}
		return s, errors.New("MISSING_RESOURCE")
	}
	if l.Repo == "" && l.Mode == "reference" {
		return s, nil
	}
	r := p.Repo(l.Repo)
	if r == nil || r.Inactive {
		return s, errors.New("MISSING_REPOSITORY")
	}
	if l.Mode == "reference" {
		return s, nil
	}
	dir, e := platform.Resolve(r.Path, x.Roots)
	if e != nil {
		return s, errors.New("MISSING_ROOT")
	}
	key := Seal([]any{l.Source, l.Repo, l.Watch, dir})
	return cached(x, "source:"+key, func() (Source, error) {
		s.Dir = dir
		s.Binding = Seal(dir)
		if _, e := gitcli.Evidence(ctx, dir, "root"); e != nil {
			return s, errors.New("INVALID_ROOT")
		}
		if l.Watch.Kind == "release" {
			if p.Invalid {
				return s, errors.New("INVALID_RELEASE_LEDGER")
			}
			for _, stream := range r.Streams() {
				if stream.Component.ID == l.Watch.Component && stream.Release.Target == l.Watch.Target && stream.Release.Criterion == l.Watch.Criterion {
					last, conflict := p.Latest(stream)
					if conflict {
						return s, errors.New("AMBIGUOUS_RELEASE")
					}
					s.Component = stream.Component
					s.Binding = Seal([]any{dir, s.Component.Include, s.Component.Exclude})
					if last.ID == "" {
						return s, errors.New("FIRST_RELEASE")
					}
					s.Release = last.ID
					s.Revision = last.SHA
					return s, nil
				}
			}
			return s, errors.New("MISSING_STREAM")
		}
		if !Ref(l.Watch.Ref) {
			return s, errors.New("INVALID_REF")
		}
		s.Ref = l.Watch.Ref
		tip, e := gitcli.Evidence(ctx, dir, "head", s.Ref)
		if e != nil || !SHA(tip) {
			return s, errors.New("MISSING_REF")
		}
		s.Revision = tip
		if current, e := gitcli.Evidence(ctx, dir, "branch"); e == nil && current == s.Ref {
			if filters, e := gitcli.Evidence(ctx, dir, "filters"); e == nil && filters == "" {
				if raw, e := gitcli.Evidence(ctx, dir, "status"); e == nil {
					s.Dirty, _ = gitcli.WorkingPaths(raw)
				}
			}
		}
		return s, nil
	})
}

type tree struct {
	files  []Delta
	byPath map[string]Delta
}

func (x *Index) inventory(ctx context.Context, dir, sha string) (tree, error) {
	return cached(x, "tree:"+dir+"\x00"+sha, func() (tree, error) {
		files, e := gitcli.Inventory(ctx, dir, sha)
		t := tree{files: files, byPath: map[string]Delta{}}
		for _, f := range files {
			t.byPath[f.Path] = f
		}
		return t, e
	})
}

type comparison struct {
	direction string
	changes   []FileChange
}

func (x *Index) pair(ctx context.Context, dir, base, tip string) (comparison, error) {
	return cached(x, "pair:"+dir+"\x00"+base+":"+tip, func() (comparison, error) {
		x.Pairs.Add(1)
		direction, e := gitcli.Direction(ctx, dir, base, tip)
		if e != nil {
			return comparison{}, e
		}
		delta, e := gitcli.Compare(ctx, dir, base, tip)
		return comparison{direction, delta}, e
	})
}
func Token(r Relationship) string {
	return Seal([]any{r.ID, r.Hash, r.Scope(), r.Generation, r.Head, r.Basis, r.Observation, r.Observed, r.Release, r.Binding, r.Changes, r.Code, r.Reviewed, r.Applied, r.Complete, r.Problem})
}
func (x *Index) Evaluate(ctx context.Context, r *Relationship, basis string, now time.Time) {
	l := r.Link
	r.Basis = basis
	r.Changes = []Delta{}
	r.Complete = true
	r.State = "current"
	base, release := r.Reviewed, r.ReviewedRelease
	if basis == "applied" {
		base, release = r.Applied, r.AppliedRelease
	}
	defer func() {
		if ctx.Err() != nil {
			r.Problem = "INSPECTION_CANCELLED"
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				r.Problem = "INSPECTION_TIMEOUT"
			}
			r.Code = "UPSTREAM_UNAVAILABLE"
			r.Complete = false
			r.State = "unavailable"
		}
		r.Stale = !r.Complete && base != ""
		r.Count = len(r.Changes)
		provenance := ""
		if r.Code == "UPSTREAM_RELEASE_INVALIDATED" || r.Code == "UPSTREAM_REWRITTEN" {
			provenance = r.Release + ":" + r.State
		}
		r.Observation = Seal([]any{l.ID, l.Generation, l.Scope(), base, r.Code, r.Problem, provenance, r.Changes})
		r.Token = Token(*r)
		for _, f := range r.Facts {
			if f.Generation == l.Generation && f.Revision == r.Observed && f.Release == r.Release && f.Run != "" {
				r.Run = f.Run
			}
			if f.Generation == l.Generation && f.Observation == r.Observation {
				if f.Action == "snooze" {
					r.Until = f.Until
					if f.Until.After(now) {
						r.State = "deferred"
					}
				}
				if f.Task != "" {
					r.Task = f.Task
					if t := x.Projects[l.Consumer].Task(f.Task); t != nil {
						r.TaskStatus = t.Status
					}
				}
			}
		}
	}()
	if !l.Active {
		r.State = "archived"
		return
	}
	fail := func(msg string) {
		r.State = "unavailable"
		r.Code = "UPSTREAM_UNAVAILABLE"
		r.Problem = msg
		r.Complete = false
	}
	s, e := x.Resolve(ctx, l)
	r.Binding = s.Binding
	invalidated := release != "" && x.Projects[l.Source] != nil && x.Projects[l.Source].Voided(release)
	if e != nil {
		fail(e.Error())
		if e.Error() == "FIRST_RELEASE" {
			r.State = "waiting"
			r.Code = "UPSTREAM_WAITING"
			if invalidated {
				r.Code = "UPSTREAM_RELEASE_INVALIDATED"
			}
		}
		return
	}
	if l.Mode == "reference" {
		r.State = "reference"
		return
	}
	if basis == "pinned" || l.Mode == "snapshot" && basis != "current" {
		s.Revision = l.Initial
		s.Release = l.InitialRelease
		r.State = "pinned"
	}
	r.Observed = s.Revision
	r.Release = s.Release
	r.Size = s.Size
	if l.Resource != "" {
		if s.Revision != DigestOfCurrent(x, ctx, l) {
			fail("PIN_UNAVAILABLE")
			return
		}
		if base != s.Revision {
			r.Changes = append(r.Changes, Delta{Kind: "digest", Path: l.Resource, Blob: s.Revision, Size: s.Size})
		}
	} else {
		t, e := x.inventory(ctx, s.Dir, s.Revision)
		if e != nil {
			fail("MISSING_OBJECT")
			return
		}
		for _, d := range s.Dirty {
			if s.Match(l, d.Path) || s.Match(l, d.Old) {
				r.Dirty = append(r.Dirty, d.Path)
			}
		}
		if base == "" {
			for _, d := range t.files {
				if s.Match(l, d.Path) {
					r.Changes = append(r.Changes, d)
				}
			}
		} else if base != s.Revision {
			pair, e := x.pair(ctx, s.Dir, base, s.Revision)
			if e != nil {
				if e.Error() == "SHALLOW_HISTORY" {
					fail("SHALLOW_HISTORY")
				} else {
					fail("BASE_UNAVAILABLE")
				}
				return
			}
			for _, change := range pair.changes {
				old := change.Old
				if old == "" && change.Kind != "A" {
					old = change.Path
				}
				before := s.Match(l, old)
				after := change.Kind != "D" && s.Match(l, change.Path)
				if !before && !after {
					continue
				}
				d := t.byPath[change.Path]
				switch {
				case !after:
					d = Delta{Kind: "deleted", Path: old}
				case !before:
					d.Kind = "added"
				case old != change.Path:
					d.Kind = "renamed"
					d.Old = old
				default:
					d.Kind = "modified"
				}
				r.Changes = append(r.Changes, d)
			}
			if pair.direction != "forward" && len(r.Changes) > 0 {
				r.Code = "UPSTREAM_REWRITTEN"
				r.State = pair.direction
			}
		}
	}
	if invalidated {
		r.State = "invalidated"
		r.Code = "UPSTREAM_RELEASE_INVALIDATED"
	} else if r.Code == "" && (len(r.Changes) > 0 || base == "") {
		r.State = "changed"
		r.Code = "UPSTREAM_CHANGED"
	}
}
func DigestOfCurrent(x *Index, ctx context.Context, l Link) string {
	s, _ := x.Resolve(ctx, l)
	return s.Revision
}
