package backlog

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/procris/ProjectHub/internal/portfolio"
)

// The journal contains hashes only. Recovery derives every path and byte
// again from the reviewed inputs, never executing a journal as a write list.
type operation struct {
	ID, Source, Options string
	At                  time.Time
	Before, After       map[string]string
}

func prepare(ctx context.Context, r roots, options map[string]string, now time.Time, locked bool) (Plan, error) {
	p := Plan{Schema: 1, Complete: true, roots: r, options: options, files: map[string][]byte{}, Records: []Record{}, Diagnostics: []string{},
		Counts: map[string]int{"new": 0, "unchanged": 0, "source_changed": 0, "local_edits": 0, "conflicts": 0, "missing": 0, "invalid": 0, "unsupported": 0, "excluded": 0, "field_warnings": 0}}
	src, e := scan(ctx, r.source, true, false)
	if e != nil {
		return Plan{}, e
	}
	dst, e := scan(ctx, r.dest, false, locked)
	if e != nil {
		return Plan{}, e
	}
	p.op = operation{Source: seal(src.hash), Options: seal(options), At: now, Before: dst.hash, After: map[string]string{}}
	var pending operation
	journal, recovering := dst.data[journalFile]
	if recovering {
		if json.Unmarshal(journal, &pending) != nil || pending.Source != p.op.Source || pending.Options != p.op.Options || pending.At.IsZero() || pending.Before == nil || pending.After[manifestFile] == "" {
			return Plan{}, drift
		}
		delete(dst.hash, journalFile)
		allowed := maps.Clone(pending.Before)
		for file, h := range pending.After {
			if dst.hash[file] == h {
				allowed[file] = h
			}
			for dir := path.Dir(file); dir != "." && dir != path.Dir(dir); dir = path.Dir(dir) {
				if dst.hash[dir] == "dir" {
					allowed[dir] = "dir"
				}
			}
		}
		if !maps.Equal(allowed, dst.hash) {
			return Plan{}, drift
		}
		if dst.hash[manifestFile] == pending.After[manifestFile] {
			for file, h := range pending.After {
				if dst.hash[file] != h {
					return Plan{}, drift
				}
			}
			if _, e := load(seal(r.source), dst); e != nil {
				return Plan{}, e
			}
			p.op = pending
			p.Project = identity(seal(r.source), "project", "")
			p.Lines = []string{"RECOVERY_COMPLETE"}
			p.approved = true
			return p, nil
		}
		dst.hash = pending.Before
		p.op.Before = dst.hash
		p.op.At = pending.At
	}
	if e := p.build(src, dst); e != nil {
		return Plan{}, e
	}
	total := 0
	for file, b := range p.files {
		total += len(b)
		if len(b) > 16<<20 || total > 48<<20 {
			return Plan{}, limit
		}
		p.op.After[file] = digest(b)
	}
	p.op.ID = seal(p.op)
	if recovering {
		if seal(p.op) != seal(pending) {
			return Plan{}, drift
		}
		p.Lines = append(p.Lines, "RECOVERY_PENDING")
		p.Diagnostics = append(p.Diagnostics, "RECOVERY_PENDING")
	}
	p.approved = p.Complete
	return p, ctx.Err()
}

func current(ctx context.Context, root *os.Root, file string) (string, error) {
	if _, e := root.Lstat(file); errors.Is(e, fs.ErrNotExist) {
		return "", nil
	}
	b, e := portfolio.Read(ctx, root, file, 16<<20)
	if e != nil {
		return "", drift
	}
	return digest(b), nil
}

func put(ctx context.Context, root *os.Root, file, before string, b []byte) error {
	dir := path.Dir(file)
	if e := root.MkdirAll(dir, 0700); e != nil {
		return e
	}
	tmp := path.Join(dir, uuid.NewString()+".tmp")
	f, e := root.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return e
	}
	defer root.Remove(tmp)
	_, e = f.Write(b)
	if e == nil {
		e = f.Sync()
	}
	closeErr := f.Close()
	if e != nil {
		return e
	}
	if closeErr != nil {
		return closeErr
	}
	if h, e := current(ctx, root, file); e != nil || h != before {
		return drift
	}
	return root.Rename(tmp, file)
}

func publish(ctx context.Context, root *os.Root, p Plan, after func(string) error) error {
	if len(p.op.After) == 0 {
		return nil
	}
	data, e := json.Marshal(p.op)
	if e != nil {
		return e
	}
	h, e := current(ctx, root, journalFile)
	if e != nil {
		return e
	}
	if h == "" {
		if e = put(ctx, root, journalFile, "", data); e != nil {
			return e
		}
	} else if h != digest(data) {
		return drift
	}
	order := slices.Sorted(maps.Keys(p.files))
	order = slices.DeleteFunc(order, func(s string) bool { return s == "workspace.md" || s == manifestFile })
	if p.files["workspace.md"] != nil {
		order = append(order, "workspace.md")
	}
	if p.files[manifestFile] != nil {
		order = append(order, manifestFile)
	}
	for _, file := range order {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		h, e := current(ctx, root, file)
		if e != nil {
			return e
		}
		if h == p.op.After[file] {
			continue
		}
		if h != p.op.Before[file] {
			return drift
		}
		if e = put(ctx, root, file, h, p.files[file]); e != nil {
			return e
		}
		if after != nil {
			if e = after(file); e != nil {
				return e
			}
		}
	}
	return root.Remove(journalFile)
}

// Apply is the confirmation boundary. Only an in-memory, complete preview
// can authorize publication. Rebuild under the native workspace lock.
func Apply(ctx context.Context, plan Plan) error {
	return apply(ctx, plan, nil)
}

const lockFile = ".phub-lock"
const lockMarker = "ProjectHub Backlog.md import v1\n"

func importLock(ctx context.Context, root *os.Root) bool {
	data, e := portfolio.Read(ctx, root, lockFile, len(lockMarker))
	return e == nil && string(data) == lockMarker
}

func apply(ctx context.Context, p Plan, after func(string) error) error {
	if !p.Complete || !p.approved {
		return errors.New("BACKLOG_UNRESOLVED")
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	r, e := resolve(p.roots.active, p.roots.source, p.roots.dest)
	if e != nil || r != p.roots {
		return unsafeRoot
	}
	if len(p.op.After) == 0 {
		fresh, e := prepare(ctx, r, p.options, p.op.At, false)
		if e != nil {
			return e
		}
		if !fresh.approved || seal(fresh.op) != seal(p.op) {
			return drift
		}
		return nil
	}
	if e = os.MkdirAll(r.dest, 0700); e != nil {
		return e
	}
	root, e := os.OpenRoot(r.dest)
	if e != nil {
		return e
	}
	defer root.Close()
	release, canRecover, e := ownership(root)
	if e != nil {
		return e
	}
	defer release()
	f, e := root.OpenFile(lockFile, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e == nil {
		defer root.Remove(lockFile)
		_, e = f.WriteString(lockMarker)
		closeErr := f.Close()
		if e != nil {
			return e
		}
		if closeErr != nil {
			return closeErr
		}
	} else if canRecover && errors.Is(e, fs.ErrExist) && importLock(ctx, root) {
		defer root.Remove(lockFile)
	} else {
		return e
	}
	fresh, e := prepare(ctx, r, p.options, p.op.At, true)
	if e != nil {
		return e
	}
	if !fresh.approved || seal(fresh.op) != seal(p.op) {
		return drift
	}
	return publish(ctx, root, fresh, after)
}
