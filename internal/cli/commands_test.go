package cli

import (
	"bytes"
	tea "charm.land/bubbletea/v2"
	"context"
	"encoding/json"
	"github.com/procris/ProjectHub/internal/application"
	"github.com/procris/ProjectHub/internal/command"
	. "github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/tui"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestPushGitPartialFailureResume(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX hooks")
	}
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	a := fixture(t)
	p := a.Load().Find("test")
	var dirs, origins, base []string
	hook := func(dir, name, body string) {
		path := filepath.Join(dir, "hooks", name)
		put(t, path, "#!/bin/sh\n"+body+"\n")
		if err := os.Chmod(path, 0700); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{"a", "b", "c"} {
		d := repo(t, id)
		origin := t.TempDir()
		git(t, origin, "init", "--bare", "-b", "main")
		git(t, d, "config", "user.name", "Test")
		git(t, d, "config", "user.email", "test@example.invalid")
		put(t, filepath.Join(d, "VERSION"), "1.0.0\n")
		base = append(base, commit(t, d, "initial"))
		git(t, d, "remote", "add", "origin", origin)
		git(t, d, "push", "-u", "origin", "main")
		hook(filepath.Join(d, ".git"), "pre-push", "echo push >> .git/count")
		if id == "b" {
			hook(origin, "pre-receive", "exit 1")
		}
		p.Repos = append(p.Repos, Repo{ID: id, Title: id, Path: d, Ref: "refs/heads/main", Release: Policy{Enabled: true, Target: "production", Criterion: "deploy"}, Commands: CommandPolicy{Version: VersionPolicy{Adapter: "version"}, Validate: []string{"workspace/verify"}}})
		dirs = append(dirs, d)
		origins = append(origins, origin)
	}
	if err := a.Save(p); err != nil {
		t.Fatal(err)
	}
	if err := a.Commands.Save("test", "", "verify", "workspace", "---\nschema: 1\nkind: command\nid: verify\ntitle: Verify\nscope: workspace\nexecutor: process\ncwd: repo\nprogram: git\nargs: [diff, --check]\ntimeout_seconds: 10\n---\n", ""); err != nil {
		t.Fatal(err)
	}
	for i, r := range p.Repos {
		run(t, a, 0, recordArgs(r.ID, "1.0.0", base[i], i+1)...)
	}
	ledger := run(t, a, 0, "release", "history", "--project", "test", "--json")
	for _, d := range dirs[:2] {
		put(t, filepath.Join(d, "тест файл"), "changed")
	}
	fp := func() string { return fingerprint(t, dirs[0]) + fingerprint(t, dirs[1]) + fingerprint(t, dirs[2]) }
	before := fp()
	clean := fingerprint(t, dirs[2])
	dry := run(t, a, 0, "command", "run", "push git", "--project", "test", "--dry-run", "--json")
	if dry != run(t, a, 0, "command", "plan", "push git", "--project", "test", "--json") || fp() != before {
		t.Fatal("impure preview")
	}
	run(t, a, 1, "command", "run", "push git", "--project", "test", "--message", "update")
	if len(a.Commands.History("")) != 0 {
		t.Fatal("unapproved run")
	}
	now := time.Unix(1800000000, 0).UTC()
	a.Commands.Now = func() time.Time { return now }
	plan, e := a.Commands.Plan(t.Context(), command.Request{Project: "test", Name: "push git", Message: "update"})
	if e != nil || len(plan.Participants) != 2 {
		t.Fatal(e, plan.Lines())
	}
	approve := func(_ context.Context, r command.Review) bool { t.Log(r.Stage); return true }
	res := a.Commands.Execute(t.Context(), plan, approve, nil)
	if res.State != "failed" || !strings.Contains(strings.Join(res.Lines(), "\n"), "PUSH_REJECTED") {
		t.Fatal(res.Lines())
	}
	heads := []string{git(t, dirs[0], "rev-parse", "HEAD"), git(t, dirs[1], "rev-parse", "HEAD"), base[2]}
	a, e = application.New(a.Home)
	if e != nil {
		t.Fatal(e)
	}
	if !strings.Contains(run(t, a, 0, "command", "show", res.ID, "--json"), "PUSH_REJECTED") {
		t.Fatal("missing failure")
	}
	c := a.Scan(t.Context(), "")
	m := tui.New(c)
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 36})
	for _, k := range []string{"enter", "7"} {
		key := tea.KeyPressMsg{Text: k, Code: '7'}
		if k == "enter" {
			key = tea.KeyPressMsg{Code: tea.KeyEnter}
		}
		m.Update(key)
	}
	if !strings.Contains(m.View().Content, "push git") {
		t.Fatal(m.View().Content)
	}
	if e = os.Remove(filepath.Join(origins[1], "hooks", "pre-receive")); e != nil {
		t.Fatal(e)
	}
	res = a.Commands.Resume(t.Context(), res.ID, "update", approve, nil)
	if res.State != "succeeded" {
		t.Fatal(res.Lines())
	}
	p = a.Scan(t.Context(), "").Find("test")
	for i, d := range dirs {
		b, _ := os.ReadFile(filepath.Join(d, ".git", "count"))
		version, _ := os.ReadFile(filepath.Join(d, "VERSION"))
		if strings.Count(string(b), "push") != []int{1, 2, 0}[i] || string(version) != []string{"1.0.1\n", "1.0.1\n", "1.0.0\n"}[i] || git(t, d, "rev-parse", "HEAD") != heads[i] || git(t, origins[i], "rev-parse", "HEAD") != heads[i] || p.Repos[i].Pending() != (i < 2) {
			t.Fatal(i, string(b), string(version), p.Repos[i].State)
		}
	}
	if clean != fingerprint(t, dirs[2]) || ledger != run(t, a, 0, "release", "history", "--project", "test", "--json") {
		t.Fatal("unrelated change")
	}
}
func TestC30C33CommandCLI(t *testing.T) {
	a := fixture(t)
	for _, args := range [][]string{{"list", "--project", "test", "--json"}, {"plan", "push git", "--project", "test", "--json"}, {"run", "push git", "--project", "test", "--dry-run", "--json"}, {"history", "--project", "test", "--json"}} {
		if !json.Valid([]byte(run(t, a, 0, append([]string{"command"}, args...)...))) {
			t.Fatal(args)
		}
	}
	run(t, a, 2, "command", "run", "push git", "extra", "--project", "test")
	run(t, a, 2, "command", "run", "push git", "--project", "*")
	path := filepath.Join(a.Home, ".phub-pending")
	intent, err := json.Marshal([]map[string]string{
		{"Path": "projects/test/tasks/task.md", "Data": "---\nschema: 1\nkind: task\nid: task\nproject_id: test\ntitle: Verify\nstatus: doing\npriority: normal\ncreated_at: 2026-01-01T00:00:00Z\nupdated_at: 2026-01-02T00:00:00Z\n---\n"},
		{"Path": "projects/test/events/change.md", "Data": "---\nschema: 1\nkind: transition\nid: change\nproject_id: test\ntask_id: task\nfrom: todo\nto: doing\nactor: test\nrecorded_at: 2026-01-02T00:00:00Z\n---\n"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, intent, 0600); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(run(t, a, 1, "command", "run", "push git", "--project", "test", "--dry-run", "--json"), "WORKSPACE_BUSY") {
		t.Fatal("missing blocker")
	}
	if b, _ := os.ReadFile(path); !bytes.Equal(b, intent) {
		t.Fatal("consumed intent")
	}
	for _, name := range []string{"runs", ".phub-lock"} {
		if _, err := os.Stat(filepath.Join(a.Home, name)); !os.IsNotExist(err) {
			t.Fatal(name)
		}
	}
	if err := a.Recover(); err != nil {
		t.Fatal(err)
	}
	if p := a.Load().Find("test"); len(p.Changes) != 1 || p.Task("task") == nil {
		t.Fatal("normal recovery failed")
	}
}
func TestCommandTerminal(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX interpreter")
	}
	a := fixture(t)
	text := "---\nschema: 1\nkind: command\nid: check\ntitle: Build here\nscope: workspace\nexecutor: process\ncwd: workspace\nprogram: sh\nargs: [build.sh]\ntimeout_seconds: 10\n---\n"
	if e := a.Commands.Save("test", "", "check", "workspace", text, ""); e != nil {
		t.Fatal(e)
	}
	put(t, filepath.Join(a.Home, "build.sh"), "echo ok >> proof\nexec sleep 8\n")
	args := []string{"--home", a.Home, "command", "run", "Build here", "--project", "test", "--json"}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var out, diagnostics bytes.Buffer
	done := make(chan int, 1)
	go func() { done <- RunInput(ctx, args, strings.NewReader("yes\nyes\n"), true, &out, &diagnostics, nil) }()
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-timer.C:
			cancel()
			t.Fatal("interrupt timed out")
		case <-ticker.C:
			if _, e := os.Stat(filepath.Join(a.Home, "proof")); e == nil {
				cancel()
			}
		case code := <-done:
			if code != 130 || !json.Valid(out.Bytes()) || !strings.Contains(out.String(), `"state":"cancelled"`) {
				t.Fatal(code, out.String(), diagnostics.String())
			}
			return
		}
	}
}
