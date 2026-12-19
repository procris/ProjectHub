package lease

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestConflictOwners(t *testing.T) {
	cache, root := t.TempDir(), t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cache)
	child := filepath.Join(root, "child")
	if err := os.Mkdir(child, 0700); err != nil {
		t.Fatal(err)
	}
	current, err := Acquire(root)
	if err != nil {
		t.Fatal(err)
	}
	conflict := func(path string) *Conflict {
		t.Helper()
		l, err := Acquire(path)
		var c *Conflict
		if !errors.As(err, &c) {
			l.Release()
			t.Fatal(err)
		}
		return c
	}
	active := conflict(child)
	if active.CanClear() || active.Clear() == nil || !strings.Contains(active.Error(), strconv.Itoa(os.Getpid())) {
		t.Fatal(active)
	}
	current.Release()
	// Linux PIDs never reach MaxInt32.
	write := func(path string) {
		t.Helper()
		if err := os.WriteFile(path, []byte("2147483647\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	base := filepath.Join(cache, "projecthub", "leases")
	first, second, other := filepath.Join(base, marker(root)), filepath.Join(base, marker(child)), filepath.Join(base, marker("other"))
	write(first)
	write(second)
	write(other)
	stale := conflict(child)
	if !stale.CanClear() || len(stale.locks) != 2 {
		t.Fatal(stale)
	}
	if err := os.WriteFile(second, []byte(strconv.Itoa(os.Getpid())), 0600); err != nil {
		t.Fatal(err)
	}
	if stale.Clear() == nil {
		t.Fatal("removed replacement")
	}
	if _, err := os.Stat(first); err != nil {
		t.Fatal(err)
	}
	write(second)
	if err := conflict(child).Clear(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(other); err != nil {
		t.Fatal(err)
	}
	l, err := Acquire(child)
	if err != nil {
		t.Fatal(err)
	}
	l.Release()
}
