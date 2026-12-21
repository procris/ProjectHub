package tui

import (
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/procris/ProjectHub/internal/command"
	"github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/storage/markdown"
)

func TestH38IntegratedV08(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Linux prompt fixture")
	}
	fixture, _ := releaseFixture(t)
	id, tip := fixture.project, fixture.modal.values()[2]
	m := New(fixture.C)
	m.app = fixture.app
	size(m, 120, 36)
	bin := t.TempDir()
	exe := filepath.Join(bin, "opencode")
	if err := os.WriteFile(exe, []byte("#!/bin/sh\n: > \"$0.called\"\nexit 1\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("DISPLAY", ":fake")
	for _, name := range []string{"konsole", "xterm"} {
		if err := os.Symlink(exe, filepath.Join(bin, name)); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now().UTC().Add(-24 * time.Hour)
	other := domain.Project{Meta: domain.Meta{Doc: markdown.Fresh("project"), Title: "Unrelated", Created: now, Updated: now}, Stage: "active"}
	if err := m.app.Save(&other); err != nil {
		t.Fatal(err)
	}
	otherFiles := func() map[string]string {
		t.Helper()
		files := map[string]string{}
		root := os.DirFS(filepath.Join(m.app.Home, "projects", other.ID))
		err := fs.WalkDir(root, ".", func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			data, err := fs.ReadFile(root, path)
			files[path] = string(data)
			return err
		})
		if err != nil || len(files) == 0 {
			t.Fatalf("read unrelated project: %v", err)
		}
		return files
	}
	const prompt = `---
schema: 1
kind: command
scope: workspace
id: review
title: Review
executor: prompt
cwd: workspace
terminal: separate
---
Review synthetic changes.
`
	if err := m.app.Commands.Save(id, "", "review", "workspace", prompt, ""); err != nil {
		t.Fatal(err)
	}
	shortcutSave(t, m, map[string]string{command.Builtin: "GP"})
	m.C = m.app.Scan(t.Context(), "")
	before := otherFiles()

	shortcutCtrl(m, 'e')
	if m.modal == nil || m.modal.actionInput == nil || m.modal.actionInput.projectID != id {
		t.Fatal(view(m))
	}
	m.Update(tea.PasteMsg{Content: `create task --title "Review release"`})
	press(m, "enter")
	if m.modal == nil || m.modal.kind != "form" || m.modal.values()[0] != "Review release" {
		t.Fatal(view(m))
	}
	save := press(m, "ctrl+s")
	if save == nil {
		t.Fatal(view(m))
	}
	m.Update(save())
	m.C = m.app.Scan(t.Context(), "")
	m.busy = false
	p := m.C.Find(id)
	if m.modal != nil || p == nil || len(p.Tasks) != 1 || p.Tasks[0].Title != "Review release" {
		t.Fatal(view(m))
	}

	if m.project == "" {
		press(m, "enter")
	}
	shortcutCtrl(m, 'p')
	press(m, "down", "enter")
	if m.modal == nil || m.modal.actions["l"] == nil || m.job != nil {
		t.Fatal(view(m))
	}
	preview := strings.Join(m.modal.lines, "\n")
	for _, want := range []string{id, "workspace/review", "OpenCode", exe, "Review synthetic changes.", "→ konsole"} {
		if !strings.Contains(preview, want) {
			t.Fatalf("missing %q in prompt preview: %s", want, preview)
		}
	}
	size(m, 80, 24)
	press(m, "t")
	if len(m.modal.lines) < 4 || m.modal.lines[1] != "konsole · Available" || m.modal.lines[2] != "xterm · Available" || m.modal.lines[3] != "ptyxis · Unavailable" {
		t.Fatal(view(m))
	}
	press(m, "down", "down", "down", "enter")
	if saved, err := m.app.Commands.Profile(); err != nil || saved != "" || !strings.Contains(m.modal.err, "ptyxis") {
		t.Fatal(saved, err, view(m))
	}
	press(m, "up", "enter")
	if saved, err := m.app.Commands.Profile(); err != nil || saved != "xterm" || m.modal.actions["l"] == nil {
		t.Fatal(saved, err, view(m))
	}
	size(m, 120, 36)
	press(m, "esc", "esc", "2", "r", "ctrl+g")
	if m.modal == nil || m.modal.kind != "form" || m.modal.values()[2] != tip {
		t.Fatal(view(m))
	}
	m.modal.fields[1].input.SetValue("v0.8-test")
	m.modal.fields[4].input.SetValue("https://example.org/build")
	m.modal.fields[5].input.SetValue("Synthetic release")
	releaseReview(t, m)
	releaseConfirm(t, m)
	m.C = m.app.Scan(t.Context(), "")
	m.busy = false
	streams := tracked(m.C.Find(id))
	if m.modal != nil || len(streams) != 1 || !streams[0].Current() || streams[0].Last.SHA != tip || streams[0].Last.Version != "v0.8-test" {
		t.Fatal(view(m))
	}

	shortcutCtrl(m, 'p')
	palette := m.modal
	shortcutCtrl(m, 'g')
	shortcutCtrl(m, 'p')
	if palette == nil || m.modal == nil || m.modal.prev != palette || !strings.Contains(m.modal.title, "push git") || m.job != nil || m.project != id {
		t.Fatal(view(m))
	}
	if _, err := os.Stat(exe + ".called"); !os.IsNotExist(err) {
		t.Fatalf("expected no OpenCode invocation, marker stat: %v", err)
	}
	if !maps.Equal(before, otherFiles()) {
		t.Fatal("unrelated project files changed")
	}
}
