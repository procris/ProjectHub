package tui

import (
	tea "charm.land/bubbletea/v2"
	"context"
	"github.com/procris/ProjectHub/internal/command"
	. "github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/i18n"
	"github.com/procris/ProjectHub/internal/storage/markdown"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestDeleteCustomCommand(t *testing.T) {
	m, p := shortcutFixture(t)
	m.W, m.H = 80, 24
	shortcutDefinition(t, m, "audit", "process\ndisabled: true")
	m.loadCommands(p)
	del := tea.KeyPressMsg{Code: tea.KeyDelete}
	m.Update(del)
	if m.modal != nil || strings.Contains(view(m), "Del Delete") {
		t.Fatal("built-in offered deletion")
	}
	m.row = 1
	if !strings.Contains(view(m), "Del Delete") {
		t.Fatal(view(m))
	}
	m.Update(del)
	if m.modal == nil || !strings.Contains(view(m), "commands/audit.md") {
		t.Fatal(view(m))
	}
	press(m, "enter")
	if m.modal != nil || len(m.app.Commands.List(p)) != 2 {
		t.Fatal("default choice must cancel")
	}
	m.Update(del)
	press(m, "tab")
	m.Update(m.dialogKey("enter", nil)())
	if m.modal != nil || len(m.app.Commands.List(p)) != 1 {
		t.Fatal("command still present")
	}
}

func TestCommandEnableDisable(t *testing.T) {
	m, p := shortcutFixture(t)
	shortcutDefinition(t, m, "audit", "workflow\nselect: explicit\non_error: stop\nsteps:\n  - use: preflight\ndisabled: true # paused")
	m.loadCommands(p)
	m.row = 1
	original := m.entries[1].Text
	for _, action := range []string{"Enable", "Disable"} {
		if !strings.Contains(view(m), "D "+action) {
			t.Fatal(view(m))
		}
		cmd := press(m, "d")
		if cmd == nil || m.modal == nil || m.modal.kind == "confirm" {
			t.Fatal(view(m))
		}
		m.Update(cmd())
		m.loadCommands(p)
		want := original
		if action == "Enable" {
			want = strings.Replace(original, "disabled: true", "disabled: false", 1)
		}
		if m.entries[1].Text != want {
			t.Fatal(m.entries[1])
		}
	}
}

func TestCommandEnableInvalid(t *testing.T) {
	m, p := shortcutFixture(t)
	shortcutDefinition(t, m, "invalid", "process\ndisabled: true")
	e := m.app.Commands.List(p)[1]
	if m.app.Commands.Enable(e) == nil || m.app.Commands.List(p)[1].Text != e.Text {
		t.Fatal("invalid command must stay disabled")
	}
}

func TestMixedCommandHistory(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX test program")
	}
	m := taskModel(t)
	p := m.C.Find(m.project)
	p.Repos = []Repo{{ID: "repo", Title: "Repo", Ref: "refs/heads/main", Path: t.TempDir(), Release: Policy{Enabled: true, Target: "production", Criterion: "deploy"}}}
	save := func(v any) {
		t.Helper()
		if err := m.app.Save(v); err != nil {
			t.Fatal(err)
		}
	}
	save(p)
	at := time.Unix(123556, 0).UTC()
	task := p.Tasks[0]
	task.Updated = at
	task.Status = "doing"
	task.Remind = at
	save(&task)
	d := Decision{Doc: markdown.Fresh("decision"), Title: "Decision", Outcome: "Test", Project: p.ID, Task: task.ID, Recorded: at}
	save(&d)
	a := AgentRun{Doc: markdown.Fresh("run"), Task: task.ID, Project: p.ID, Repo: "repo", Tool: "opencode", Mode: "run", Start: at, Status: "unverified"}
	a.ID = "run-" + a.ID
	save(&a)
	a.Status = "success"
	a.End = at.Add(time.Second)
	save(&a)
	ev := Event{Doc: markdown.Fresh("release"), Project: p.ID, Repo: "repo", Target: "production", Criterion: "deploy", Source: "manual", SHA: strings.Repeat("a", 40), Version: "1", Recorded: at, Released: at}
	if _, err := m.app.Append(ev, m.app.Load().Find(p.ID).Hash); err != nil {
		t.Fatal(err)
	}
	s := m.app.Commands
	if err := s.Save(p.ID, "", "fail", "workspace", "---\nschema: 1\nkind: command\nid: fail\ntitle: Fail\nscope: workspace\nexecutor: process\ncwd: repo\nprogram: false\ntimeout_seconds: 10\n---\n", ""); err != nil {
		t.Fatal(err)
	}
	q := command.Request{Project: p.ID, Name: "workspace/fail", Task: &command.TaskRef{Scope: "project", Owner: p.ID, ID: task.ID}}
	for range 2 {
		plan, e := s.Plan(t.Context(), q)
		if e != nil {
			t.Fatal(e)
		}
		r := s.Execute(t.Context(), plan, func(context.Context, command.Review) bool { return true }, nil)
		if r.State != "failed" {
			t.Fatal(plan.Lines(), r.Lines())
		}
	}
	// A broken checkout still needs attention; an ordinary source folder does not.
	if err := os.WriteFile(filepath.Join(p.Repos[0].Path, ".git"), []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	m.app.Commands = command.New(m.app.Store)
	m.C = m.app.Scan(t.Context(), "")
	p = m.C.Find(m.project)
	if len(p.Changes) != 1 || len(feed(p, historyReleases)) != 1 || len(feed(p, historyDecisions)) != 1 || len(feed(p, historyAgents)) != 1 || len(feed(p, historyCommands)) != 2 || p.Invalid {
		t.Fatal(feed(p, historyAll), m.C.Diagnostics)
	}
	seen := map[string]bool{}
	for _, reason := range p.Reasons {
		if id, ok := reason.Facts["run_id"].(string); ok {
			m.jump(reason)
			if !strings.Contains(view(m), id) {
				t.Fatal(view(m))
			}
			press(m, "esc")
			seen[id] = true
		} else if reason.Task != "" {
			seen["reminder"] = true
		} else if reason.Repo != "" {
			seen["release"] = true
		}
	}
	if len(seen) != 4 {
		t.Fatal(p.Reasons)
	}
	id := p.Commands[0].ID
	m.attention()
	for i, reason := range reasons(m.C) {
		if reason.Facts["run_id"] == id {
			m.modal.idx = i
		}
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyDelete})
	if m.modal.kind != "confirm" {
		t.Fatal(view(m))
	}
	press(m, "tab")
	m.Update(m.dialogKey("enter", nil)())
	p = m.app.Scan(t.Context(), "").Find(p.ID)
	if len(p.Commands) != 1 || p.Commands[0].ID == id || len(p.HiddenReasons) != 0 || len(p.Reasons) != 3 {
		t.Fatal(p.Commands, p.Reasons, view(m))
	}
	if _, err := os.Stat(filepath.Join(m.app.Home, "runs", id)); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	// Simulate a command deleted by an older version, leaving the other failed run.
	if err := os.Remove(filepath.Join(m.app.Home, "commands", "fail.md")); err != nil {
		t.Fatal(err)
	}
	m.showCommand(p.Commands[0].ID)
	if !strings.Contains(view(m), "Del Clear history") {
		t.Fatal(view(m))
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyDelete})
	press(m, "tab")
	m.Update(m.dialogKey("enter", nil)())
	p = m.app.Scan(t.Context(), "").Find(p.ID)
	if len(p.Commands) != 0 || len(feed(p, historyCommands)) != 0 || len(feed(p, historyReleases)) != 1 || len(feed(p, historyAgents)) != 1 {
		t.Fatal(feed(p, historyAll))
	}
	for _, reason := range p.Reasons {
		if reason.Facts["run_id"] != nil {
			t.Fatal(reason)
		}
	}
}

func TestPalettePendingAndSelection(t *testing.T) {
	m := taskModel(t)
	p := m.C.Find(m.project)
	q := *p
	q.Doc = markdown.Fresh("project")
	q.Title = "Other"
	if err := m.app.Save(&q); err != nil {
		t.Fatal(err)
	}
	press(m, "0")
	m.C = m.app.Scan(m.ctx, "")
	want := m.visible()[0].ID
	press(m, ":", "push git")
	m.row = 1
	press(m, "enter")
	if !strings.Contains(view(m), want) {
		t.Fatal(view(m))
	}
	press(m, "esc", "esc")
	intent := filepath.Join(m.app.Home, ".phub-pending")
	if err := os.WriteFile(intent, []byte("leave untouched"), 0600); err != nil {
		t.Fatal(err)
	}
	press(m, "ctrl+p", "enter")
	if !strings.Contains(view(m), "WORKSPACE_BUSY") {
		t.Fatal(view(m))
	}
	if b, _ := os.ReadFile(intent); string(b) != "leave untouched" {
		t.Fatal("recovered")
	}
}
func TestC32C35CommandTimeline(t *testing.T) {
	m := taskModel(t)
	p := m.C.Find(m.project)
	p.Commands = []CommandSummary{{ID: "run1", Title: "Build", State: "failed"}, {ID: "run2", Title: "Build", State: "uncertain"}}
	p.CommandReasons()
	if len(p.Reasons) != 2 || reasonKey(p.Reasons[0]) == reasonKey(p.Reasons[1]) {
		t.Fatal(p.Reasons)
	}
	if len(feed(p, historyCommands)) != 2 || len(feed(p, historyAgents)) != 0 || len(feed(p, historyReleases)) != 0 {
		t.Fatal(feed(p, historyAll))
	}
	m.jump(p.Reasons[0])
	if m.modal == nil || !strings.Contains(view(m), "run1") {
		t.Fatal(view(m))
	}
}
func TestC36CommandTabs(t *testing.T) {
	defer i18n.Use(i18n.Current())
	m := taskModel(t)
	m.app.Configure()
	t.Setenv("NO_COLOR", "1")
	for _, pack := range append(m.app.Packs, i18n.Pack{Code: "zz", Messages: map[string]string{"Commands": strings.Repeat("Long", 30)}}) {
		i18n.Use(pack)
		for _, w := range []int{80, 120} {
			size(m, w, w*3/10)
			press(m, "6")
			if !strings.Contains(view(m), "▸ 6 ") || len(sources()) != 8 || sources()[7] != i18n.T("Relationships") {
				t.Fatal(view(m))
			}
			for _, h := range m.hits {
				if h.key == "7" {
					m.mouse(h.x, h.y)
					break
				}
			}
			if m.page != "7" {
				t.Fatal(view(m))
			}
			_ = view(m)
			for _, h := range m.hits {
				if h.key == "source" && h.row == 6 {
					if h.x+h.w > w {
						t.Fatal("clipped filter")
					}
					m.mouse(h.x, h.y)
					break
				}
			}
			if m.source != historyCommands || !strings.Contains(view(m), "▸ ") {
				t.Fatal(view(m))
			}
			press(m, "3", "n", "x:y")
			if m.modal.values()[0] != "x:y" {
				t.Fatal(view(m))
			}
			press(m, "esc", "tab", "enter")
		}
	}
}
func TestHistoryRegistry(t *testing.T) {
	old := historyOrder
	defer func() { historyOrder = old; i18n.Use(i18n.Pack{}) }()
	historyOrder = []historySource{historyAll, historyCommands, historyDecisions, historyAgents, historyReleases, historyTasks, historyGit}
	m := taskModel(t)
	m.app.Configure()
	p := m.C.Find(m.project)
	p.Commands = []CommandSummary{{ID: "run1", Title: "Check"}}
	p.Decisions = []Decision{{Doc: Doc{ID: "decision"}, Title: "Choice"}}
	p.Events = []Event{{Doc: Doc{ID: "release"}, Version: "1.2.3"}}
	p.Runs = []AgentRun{{Doc: Doc{ID: "agent"}, Status: "failed"}}
	press(m, "7")
	for _, pack := range m.app.Packs {
		i18n.Use(pack)
		for i, id := range historyOrder[1:5] {
			_ = view(m)
			for _, h := range m.hits {
				if h.key == "source" && h.row == i+1 {
					m.mouse(h.x, h.y)
					break
				}
			}
			if m.source != id || feed(p, id)[0].source != string(id) {
				t.Fatal(id)
			}
			press(m, "enter")
			if m.modal == nil {
				t.Fatal(view(m))
			}
			press(m, "esc")
		}
	}
}
