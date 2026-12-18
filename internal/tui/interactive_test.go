package tui

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	. "github.com/procris/ProjectHub/internal/domain"
)

func TestAgentChooserTaskAndShortcut(t *testing.T) {
	p := &Project{Tasks: []Task{{Rank: 1}, {Rank: 2}}}
	p.ID = "example"
	p.Tasks[0].ID, p.Tasks[1].ID = "first", "second"
	m := New(Catalog{Projects: []*Project{p}})
	m.project, m.page = p.ID, "3"
	m.agentChooser(p)
	m.dialogKey("enter", nil)
	if len(m.modal.lines) != 2 || !strings.Contains(m.modal.lines[1], "second") {
		t.Fatal("chooser skipped task picker")
	}
	m.dialogKey("down", nil)
	m.dialogKey("enter", nil)
	if m.modal != nil || m.draft.Task.ID != "second" {
		t.Fatal("wrong task from chooser")
	}
	m.handoff(p, &p.Tasks[0])
	if m.modal != nil || m.draft.Task.ID != "first" {
		t.Fatal("direct handoff intercepted")
	}
}

func TestAgentChooserRepositories(t *testing.T) {
	p := &Project{}
	m := New(Catalog{})
	open := func() {
		m.agentChooser(p)
		m.dialogKey("down", nil)
		m.dialogKey("enter", nil)
	}
	m.agentChooser(p)
	menu := m.modal
	m.dialogKey("enter", nil)
	if m.modal != menu || m.modal.err == "" {
		t.Fatal("empty task picker enabled")
	}
	open()
	m.dialogKey("enter", nil)
	if m.modal.kind != "form" || m.draft != nil {
		t.Fatal("expected Add repository")
	}
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	dir := filepath.Join(t.TempDir(), "with spaces")
	p.Repos = []Repo{{Title: "One", Scan: Scan{Dir: dir, Branch: "main", Head: "abc"}}}
	open()
	if m.modal.err == "" || m.modal.kind != "menu" {
		t.Fatal("missing binary not explained")
	}
	name := "opencode"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	path := filepath.Join(bin, name)
	if err := os.WriteFile(path, []byte("fake"), 0700); err != nil {
		t.Fatal(err)
	}
	open()
	if m.modal.kind != "confirm" || !strings.Contains(m.modal.lines[0], path) || !strings.Contains(m.modal.lines[0], dir) {
		t.Fatal("wrong launch confirmation", m.modal.lines)
	}
	m.dialogKey("esc", nil)
	if m.modal.idx != 1 || m.modal.kind != "menu" {
		t.Fatal("cancel lost focus")
	}
	p.Repos = append(p.Repos, Repo{Title: "Two", Scan: Scan{Problem: "blocked"}}, Repo{Inactive: true})
	open()
	menu = m.modal
	if len(menu.lines) != 2 || !strings.Contains(menu.lines[0], "One · main · "+dir) || !strings.Contains(menu.lines[1], "blocked") {
		t.Fatal(menu.lines)
	}
	m.dialogKey("down", nil)
	m.dialogKey("enter", nil)
	if m.modal != menu || menu.err != "blocked" {
		t.Fatal("blocked root allowed")
	}
	m.dialogKey("up", nil)
	m.dialogKey("enter", nil)
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m.dialogKey("enter", nil)
	if m.modal != menu || m.draft != nil || len(p.Tasks) != 0 {
		t.Fatal("cancel did not restore repository selection")
	}
}

func TestInteractiveExitRestoresFocus(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX fake process")
	}
	p := &Project{Tasks: []Task{{Status: "todo"}, {Status: "todo"}}}
	p.ID = "example"
	p.Tasks[0].ID, p.Tasks[1].ID = "first", "second"
	for _, code := range []string{"0", "7", "130"} {
		m := New(Catalog{Projects: []*Project{p}})
		m.project, m.page, m.row = p.ID, "3", 1
		m.remember()
		m.agentChooser(p)
		m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
		err := exec.Command("/bin/sh", "-c", `exit "$1"`, "fake", code).Run()
		m.finishInteractive(err)
		if m.modal != nil || !m.busy || m.page != "3" || m.row != 1 || m.selected != "second" || m.notice == "" {
			t.Fatalf("exit %s: focus or refresh lost", code)
		}
		if code == "7" && !strings.Contains(m.notice, "7") {
			t.Fatal(m.notice)
		}
		m.cancelScan()
	}
}
