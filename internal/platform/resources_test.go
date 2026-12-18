package platform

import (
	"context"
	. "github.com/procris/ProjectHub/internal/domain"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOpen(t *testing.T) {
	dir := t.TempDir()
	roots := map[string]string{"docs": dir}
	for _, name := range []string{"Заметка.md", "Файл с пробелами.pdf"} {
		path := filepath.Join(dir, name)
		if e := os.WriteFile(path, []byte("x"), 0600); e != nil {
			t.Fatal(e)
		}
		addr, e := Address(Resource{Type: "file", Path: "root://docs/" + name}, roots)
		if e != nil {
			t.Fatal(e)
		}
		calls := 0
		e = Open(context.Background(), addr, func(_ context.Context, arg string) error {
			calls++
			if filepath.Base(arg) != name {
				t.Fatal(arg)
			}
			return nil
		})
		if e != nil || calls != 1 {
			t.Fatal(e, calls)
		}
	}
	addr, e := Address(Resource{Type: "obsidian", Vault: "A & B", Note: "Я/1+2"}, nil)
	if e != nil || addr != "obsidian://open?vault=A%20%26%20B&file=%D0%AF%2F1%2B2" {
		t.Fatal(addr, e)
	}
	if _, e = Resolve("root://none/a", roots); e == nil || !strings.Contains(e.Error(), "Configure root") {
		t.Fatal(e)
	}
	if _, e = Resolve("root://docs/../a", roots); e == nil {
		t.Fatal("escape")
	}
	if e = os.Symlink(t.TempDir(), filepath.Join(dir, "out")); e == nil {
		if _, e = Resolve("root://docs/out", roots); e == nil {
			t.Fatal("symlink")
		}
	}
}
