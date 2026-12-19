package lease

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/procris/ProjectHub/internal/i18n"
)

type lockInfo struct {
	file             os.FileInfo
	path, data, root string
	pid              int
	stale            bool
}

// Conflict is a snapshot of only the markers overlapping this acquisition.
type Conflict struct {
	locks []lockInfo
}

func conflicts(base string, keys []string, acquired bool) error {
	own, parents := map[string]string{}, map[string]string{}
	for _, key := range keys {
		own[marker(key)] = key
		for _, name := range ancestors(key) {
			parents[name] = key
		}
	}
	files, err := os.ReadDir(base)
	if err != nil {
		return err
	}
	c := &Conflict{}
	for _, f := range files {
		if !strings.HasSuffix(f.Name(), ".lock") || acquired && own[f.Name()] != "" {
			continue
		}
		info, err := f.Info()
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return errors.New(i18n.T("Invalid lock file"))
		}
		path := filepath.Join(base, f.Name())
		b, err := os.ReadFile(path)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		fields := strings.Fields(string(b))
		root := own[f.Name()]
		if root == "" {
			root = parents[f.Name()]
		}
		for _, field := range fields {
			if root == "" {
				root = own[field]
			}
		}
		if root == "" && len(fields) > 0 {
			continue
		}
		l := lockInfo{file: info, path: path, data: string(b), root: root}
		if len(fields) > 0 {
			pid, err := strconv.ParseInt(fields[0], 10, 32)
			if err == nil && pid > 0 {
				l.pid = int(pid)
				l.stale = ownerGone(l.pid)
			}
		}
		c.locks = append(c.locks, l)
	}
	if len(c.locks) == 0 {
		return nil
	}
	return c
}

func (c *Conflict) Error() string {
	lines := []string{i18n.T("Working root busy: overlapping ProjectHub locks")}
	if len(c.locks) == 0 {
		return i18n.T("Lock changed; retry the operation")
	}
	for _, l := range c.locks {
		state := i18n.T("active or unverifiable")
		if l.stale {
			state = i18n.T("owner exited; possibly stale")
		}
		if l.pid == 0 {
			lines = append(lines, i18n.T("Invalid lock file")+" · "+l.file.Name())
		} else {
			lines = append(lines, fmt.Sprintf("PID %d · %s · %s", l.pid, state, l.root))
		}
	}
	return strings.Join(lines, "\n")
}

func (c *Conflict) CanClear() bool {
	if c == nil || len(c.locks) == 0 {
		return false
	}
	for _, l := range c.locks {
		if !l.stale {
			return false
		}
	}
	return true
}

// Clear requires explicit operator confirmation. A dead owner does not prove
// that all its children have stopped. Never remove a replacement marker.
func (c *Conflict) Clear() error {
	changed := errors.New(i18n.T("Lock changed; retry the operation"))
	if !c.CanClear() {
		return changed
	}
	dir := filepath.Join(filepath.Dir(c.locks[0].path), ".clearing")
	if err := os.Mkdir(dir, 0700); err != nil {
		return err
	}
	defer os.Remove(dir)
	for _, l := range c.locks {
		info, err := os.Lstat(l.path)
		if err != nil || !os.SameFile(info, l.file) || !info.ModTime().Equal(l.file.ModTime()) {
			return changed
		}
		b, err := os.ReadFile(l.path)
		if err != nil || string(b) != l.data || !ownerGone(l.pid) {
			return changed
		}
	}
	for _, l := range c.locks {
		if err := os.Remove(l.path); err != nil {
			return err
		}
	}
	return nil
}
