package markdown

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestShortcutFileConflictAndPreservation(t *testing.T) {
	s := Store{Home: t.TempDir()}
	path := filepath.Join(s.Home, shortcutPath)
	initial := "---\r\nschema: 1\r\nkind: command-shortcuts\r\nextra: keep\r\nbindings: {}\r\n---\r\nNotes\r\n"
	if err := os.WriteFile(path, []byte(initial), 0600); err != nil {
		t.Fatal(err)
	}
	data, err := s.Shortcuts()
	if err != nil {
		t.Fatal(err)
	}
	data.Bindings["builtin/push-git"] = "GP"
	if err = s.SaveShortcuts(data); err != nil {
		t.Fatal(err)
	}
	if s.SaveShortcuts(data) == nil {
		t.Fatal("stale writer succeeded")
	}
	b, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(b), "extra: keep\r\n") || !strings.HasSuffix(string(b), "---\r\nNotes\r\n") {
		t.Fatalf("%q %v", b, err)
	}
	if err = os.WriteFile(path, []byte(strings.Replace(initial, "{}", "\r\n  workspace/a: GP\r\n  workspace/a: GA", 1)), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Shortcuts(); err == nil {
		t.Fatal("duplicate key accepted")
	}
}
