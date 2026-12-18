package backlog

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/portfolio"
)

var (
	unsafeRoot = errors.New("BACKLOG_UNSAFE_ROOT")
	drift      = errors.New("BACKLOG_STALE_PLAN")
	foreign    = errors.New("BACKLOG_UNVERIFIED_DESTINATION")
	limit      = errors.New("BACKLOG_LIMIT")
)

func digest(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }
func seal(v any) string      { b, _ := json.Marshal(v); return digest(b) }

type roots struct{ active, source, dest string }

// Reject aliases even in the existing prefix of a not-yet-created home.
func resolve(active, source, dest string) (roots, error) {
	var r roots
	out := []*string{&r.active, &r.source, &r.dest}
	for i, raw := range []string{active, source, dest} {
		if strings.TrimSpace(raw) == "" || domain.Safe(raw) != raw || strings.HasPrefix(raw, "//") || strings.HasPrefix(raw, `\\`) ||
			slices.Contains(strings.Split(filepath.ToSlash(raw), "/"), "..") {
			return r, unsafeRoot
		}
		p, e := filepath.Abs(raw)
		if e != nil || !portfolio.Local(p) || filepath.Dir(p) == p {
			return r, unsafeRoot
		}
		base := p
		for {
			info, e := os.Lstat(base)
			if e == nil {
				if !info.IsDir() {
					return r, unsafeRoot
				}
				break
			}
			if i == 1 || !errors.Is(e, fs.ErrNotExist) || base == filepath.Dir(base) {
				return r, unsafeRoot
			}
			base = filepath.Dir(base)
		}
		canonical, e := filepath.EvalSymlinks(base)
		if e != nil || canonical != base {
			return r, unsafeRoot
		}
		for _, other := range []string{r.active, r.source} {
			if other == "" {
				continue
			}
			a, b := strings.ToLower(p)+string(filepath.Separator), strings.ToLower(other)+string(filepath.Separator)
			if strings.HasPrefix(a, b) || strings.HasPrefix(b, a) {
				return r, unsafeRoot
			}
		}
		*out[i] = p
	}
	return r, nil
}

type tree struct {
	hash map[string]string
	data map[string][]byte
}

func scan(ctx context.Context, dir string, source, locked bool) (tree, error) {
	t := tree{map[string]string{}, map[string][]byte{}}
	root, e := os.OpenRoot(dir)
	if !source && errors.Is(e, fs.ErrNotExist) {
		return t, nil
	}
	if e != nil {
		return t, unsafeRoot
	}
	defer root.Close()
	left, budget := 10000, 64<<20
	var visit func(string, int) error
	visit = func(folder string, depth int) error {
		if depth > 32 {
			return limit
		}
		d, e := root.Open(folder)
		if e != nil {
			return unsafeRoot
		}
		list, e := d.ReadDir(left + 1)
		d.Close()
		if e != nil && e != io.EOF {
			return unsafeRoot
		}
		left -= len(list)
		if left < 0 {
			return limit
		}
		for _, entry := range list {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			name := path.Join(folder, entry.Name())
			if !domain.Relative(name) || len(name) > 1024 {
				return unsafeRoot
			}
			if !source && name == lockFile {
				if locked || importLock(ctx, root) {
					continue
				}
				return foreign
			}
			if !source && name == ".phub-pending" {
				return foreign
			}
			if entry.IsDir() {
				t.hash[name] = "dir"
				if e := visit(name, depth+1); e != nil {
					return e
				}
				continue
			}
			if !entry.Type().IsRegular() {
				if !source {
					return foreign
				}
				t.hash[name] = "unsafe"
				continue
			}
			n := 16 << 20
			if source {
				n = 2 << 20
			}
			b, e := portfolio.Read(ctx, root, name, min(n, budget))
			if e != nil {
				return limit
			}
			budget -= len(b)
			t.hash[name] = digest(b)
			if source || name == manifestFile || name == journalFile || name == "workspace.md" || path.Base(name) == "project.md" {
				t.data[name] = b
			}
		}
		return nil
	}
	return t, visit(".", 0)
}
