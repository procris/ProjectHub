package tui

import (
	"errors"
	"github.com/procris/ProjectHub/internal/application"
	. "github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/i18n"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNoteAndTemplate(t *testing.T) {
	m := taskModel(t)
	root := m.app.Home
	if err := os.Mkdir(filepath.Join(root, "templates"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "templates", "local.md"), []byte("Check {{task}}. Files: {{paths}}"), 0600); err != nil {
		t.Fatal(err)
	}
	doc := Resource{ID: "note", Type: "obsidian", Path: "root://docs", Note: "Note"}
	roots := map[string]string{"docs": root}
	path := filepath.Join(root, "Note.md")
	if err := os.WriteFile(path, []byte("test"), 0600); err != nil {
		t.Fatal(err)
	}
	got, _ := application.Reference(doc, roots, root)
	if filepath.Base(got) != "Note.md" {
		t.Fatal(got)
	}
	p := m.C.Find(m.project)
	p.Resources = []Resource{doc}
	p.Tasks[0].Repositories = []string{"a", "b"}
	d := application.NewDraft(p, p.Tasks[0], root)
	if d.Repo != "" {
		t.Fatal("implicit choice")
	}
	d.Template = 3
	d.Selected["note"] = got
	d.Generate(p)
	if strings.Count(d.Text, got) != 1 || strings.Count(d.Text, d.Task.ID) != 1 || !strings.HasPrefix(d.Text, "Check ") {
		t.Fatal(d.Text)
	}
	doc.Note = "../invalid"
	if got, _ = application.Reference(doc, roots, root); got != "" {
		t.Fatal(got)
	}
}

func TestPromptSelection(t *testing.T) {
	defer i18n.Use(i18n.Current())
	m := taskModel(t)
	m.app.Configure()
	p := m.C.Find(m.project)
	body := "## Приёмка\r\n- [ ] 原文 {{paths}}"
	p.Tasks[0].Body = body
	for _, name := range []string{"one.md", "two.pdf", "private.md", "missing.md"} {
		path := filepath.Join(m.app.Home, name)
		if name != "missing.md" {
			if err := os.WriteFile(path, []byte("private content"), 0600); err != nil {
				t.Fatal(err)
			}
		}
		p.Resources = append(p.Resources, Resource{ID: strings.Split(name, ".")[0], Title: name, Type: "file", Path: path})
	}
	p.Tasks[0].Resources = []string{"private"}
	press(m, "a", "down", "down", "down", "down", "down", "enter", "tab", "enter", "down", "enter")
	if !strings.Contains(view(m), "PDF") {
		t.Fatal(view(m))
	}
	press(m, "tab", "enter")
	d := m.draft
	if !strings.Contains(view(m), "Repository unavailable") {
		t.Fatal(view(m))
	}
	if !strings.Contains(d.Text, "one.md") || !strings.Contains(d.Text, "two.pdf") || strings.Contains(d.Text, "private") || strings.Count(d.Text, body) != 1 {
		t.Fatal(d.Text)
	}
	press(m, "down", "down", "enter")
	if !strings.Contains(view(m), "File unavailable") {
		t.Fatal(view(m))
	}
	press(m, "esc", "e", "extra", "ctrl+s")
	edited := d.Text
	if !strings.Contains(edited, "extra") {
		t.Fatal(edited)
	}
	if err := i18n.Select(m.app.Packs, "ru"); err != nil {
		t.Fatal(err)
	}
	size(m, 80, 24)
	press(m, "g", "esc")
	if d.Text != edited {
		t.Fatal("discarded edit")
	}
	press(m, "g", "tab", "enter")
	if !strings.Contains(d.Text, "Implement") || !strings.Contains(d.Text, body) {
		t.Fatal(d.Text)
	}
	m.copyDraft(func(string) error { return errors.New("unavailable") })
	if !m.modal.manual || !strings.Contains(view(m), "Буфер") {
		t.Fatal(view(m))
	}
}
func TestMissingExecutable(t *testing.T) {
	m := taskModel(t)
	t.Setenv("PATH", t.TempDir())
	p := m.C.Find(m.project)
	p.Repos = []Repo{{ID: "repo", Scan: Scan{Dir: t.TempDir(), Head: "(initial)"}}}
	press(m, "a")
	m.draft.Mode = "run"
	press(m, "l")
	if !strings.Contains(view(m), "OpenCode unavailable") {
		t.Fatal(view(m))
	}
	press(m, "p")
	if !strings.Contains(view(m), "Implement") {
		t.Fatal(view(m))
	}
	if len(m.app.Load().Find(p.ID).Runs) != 0 {
		t.Fatal("unexpected run")
	}
}
