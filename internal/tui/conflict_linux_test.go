package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/procris/ProjectHub/internal/command"
	"github.com/procris/ProjectHub/internal/lease"
)

func TestCommandStaleLockDialog(t *testing.T) {
	cache := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cache)
	m, p := shortcutFixture(t)
	shortcutDefinition(t, m, "status", "process\ncwd: workspace\nprogram: git\nargs: [status]\ntimeout_seconds: 10")
	held, err := lease.Acquire(m.app.Store.Home)
	if err != nil {
		t.Fatal(err)
	}
	defer held.Release()
	markers, err := filepath.Glob(filepath.Join(cache, "projecthub", "leases", "*.lock"))
	if err != nil || len(markers) != 1 {
		t.Fatal(markers, err)
	}
	run := func() {
		t.Helper()
		m.preview(command.Request{Project: p.ID, Name: "workspace/status"}, nil)
		cmd := press(m, "l")
		if cmd == nil {
			t.Fatal(view(m))
		}
		m.Update(cmd())
		if s := view(m); !strings.Contains(s, "ROOT_BUSY") || !strings.Contains(s, "PID") {
			t.Fatal(s)
		}
	}
	run()
	if m.modal.actions["c"] != nil {
		t.Fatal("live owner can be cleared")
	}
	if err := os.WriteFile(markers[0], []byte("2147483647\n"), 0600); err != nil {
		t.Fatal(err)
	}
	run()
	if s := view(m); !strings.Contains(s, "2147483647") || !strings.Contains(s, "C Clear stale locks") {
		t.Fatal(s)
	}
	press(m, "c", "enter")
	if _, err := os.Stat(markers[0]); err != nil {
		t.Fatal(err)
	}
	cmd := press(m, "c", "tab", "enter")
	if cmd == nil {
		t.Fatal(view(m))
	}
	m.Update(cmd())
	if _, err := os.Stat(markers[0]); !os.IsNotExist(err) || m.job != nil || len(m.app.Commands.History("")) != 0 {
		t.Fatal(err)
	}
}
