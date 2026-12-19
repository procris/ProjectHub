// Package lease coordinates ProjectHub writers across workspaces. Markers
// intentionally survive crashes: another writer must not guess child liveness.
package lease

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"github.com/procris/ProjectHub/internal/gitcli"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

type Lease struct{ files []string }

func marker(path string) string { return fmt.Sprintf("%x.lock", sha256.Sum256([]byte(path))) }
func ancestors(path string) []string {
	var names []string
	for parent := filepath.Dir(path); parent != path; parent = filepath.Dir(path) {
		names = append(names, marker(parent))
		path = parent
	}
	return names
}
func (l *Lease) Release() {
	if l == nil {
		return
	}
	for _, p := range l.files {
		_ = os.Remove(p)
	}
	l.files = nil
}
func Acquire(paths ...string) (*Lease, error) {
	return acquire(paths, false)
}

// Check reports existing blockers before handing off to another terminal.
// The helper must still acquire the actual lease before spawning a process.
func Check(path string) error {
	_, err := acquire([]string{path}, true)
	return err
}

func acquire(paths []string, checkOnly bool) (*Lease, error) {
	base, err := os.UserCacheDir()
	if err != nil {
		return nil, err
	}
	base = filepath.Join(base, "projecthub", "leases")
	if err = os.MkdirAll(base, 0700); err != nil {
		return nil, err
	}
	var keys []string
	for _, path := range paths {
		root, err := filepath.EvalSymlinks(path)
		if err != nil {
			return nil, err
		}
		keys = append(keys, root)
		if !filepath.IsAbs(root) {
			return nil, errors.New("INVALID_ROOT")
		}
		if _, err := os.Stat(filepath.Join(root, ".git")); err == nil {
			common, e := gitcli.Evidence(context.Background(), root, "common")
			if e != nil {
				return nil, e
			}
			common, e = filepath.EvalSymlinks(common)
			if e != nil {
				return nil, e
			}
			keys = append(keys, common)
		} else if !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
	}
	for i, k := range keys {
		if runtime.GOOS != "linux" {
			keys[i] = strings.ToLower(k)
		}
	}
	slices.Sort(keys)
	keys = slices.Compact(keys)
	if checkOnly {
		return nil, conflicts(base, keys, false)
	}
	l := &Lease{}
	for _, k := range keys {
		file := filepath.Join(base, marker(k))
		f, e := os.OpenFile(file, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if e != nil {
			l.Release()
			if errors.Is(e, fs.ErrExist) {
				if err := conflicts(base, keys, false); err != nil {
					return nil, err
				}
				return nil, &Conflict{}
			}
			return nil, e
		}
		l.files = append(l.files, file)
		names := ancestors(k)
		_, e = fmt.Fprintln(f, os.Getpid(), strings.Join(names, " "))
		f.Close()
		if e != nil {
			l.Release()
			return nil, e
		}
	}
	// Publish before checking overlap. A racing writer must see our markers
	// or we see theirs. Storing only hashes keeps unrelated root names private.
	if err := conflicts(base, keys, true); err != nil {
		l.Release()
		return nil, err
	}
	return l, nil
}
