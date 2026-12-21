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

func TestActivityLoader(t *testing.T) {
	m := New(Catalog{})
	size(m, 80, 24)
	m.animate = true
	if m.nextFrame() != nil {
		t.Fatal("idle timer")
	}
	m.busy = true
	if m.nextFrame() == nil || m.nextFrame() != nil || !strings.Contains(view(m), "⠋") {
		t.Fatal(view(m))
	}
	m.busy = false
	m.prompts = 1
	if _, cmd := m.Update(loaderTick{}); cmd == nil || !strings.Contains(view(m), "⠙ OpenCode") {
		t.Fatal(view(m))
	}
	m.prompts = 0
	m.details("Test", "Waiting")
	m.modal.wait = true
	if _, cmd := m.Update(loaderTick{}); cmd == nil || !strings.Contains(view(m), "⠹") {
		t.Fatal(view(m))
	}
	m.modal.wait = false
	if _, cmd := m.Update(loaderTick{}); cmd != nil || m.framePending || strings.Contains(view(m), m.loader()) {
		t.Fatal(view(m))
	}
}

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
	open := func() tea.Cmd {
		m.agentChooser(p)
		m.dialogKey("down", nil)
		return m.dialogKey("enter", nil)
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
	if open() == nil || m.modal.kind != "details" || !m.modal.wait || m.modal.lines[0] != path || m.modal.lines[1] != dir {
		t.Fatal("expected direct launch", m.modal.lines)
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
	cmd := m.dialogKey("enter", nil)
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	if cmd == nil || !m.modal.wait || m.draft != nil || len(p.Tasks) != 0 {
		t.Fatal("repository selection did not launch directly")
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
