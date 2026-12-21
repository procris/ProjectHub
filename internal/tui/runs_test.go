package tui

import (
	"context"
	"github.com/procris/ProjectHub/internal/application"
	. "github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/lease"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

const fakePrompt = "line one '\" ; $(touch injected)\n中文 & | < > %PATH%"

func TestMain(m *testing.M) {
	if mode := os.Getenv("PHUB_FAKE_CHILD"); mode != "" && strings.HasPrefix(filepath.Base(os.Args[0]), "opencode") {
		if len(os.Args) != 2 || os.Args[1] != "run" {
			os.Exit(11)
		}
		b, err := io.ReadAll(os.Stdin)
		if err != nil || string(b) != fakePrompt {
			os.Exit(12)
		}
		if _, err := os.Stat(".git"); err != nil {
			os.Exit(13)
		}
		os.Stdout.WriteString("\x1b[2Jprivate transcript")
		switch mode {
		case "failed":
			os.Exit(7)
		case "interrupted":
			os.Exit(130)
		case "cancelled":
			time.Sleep(15 * time.Second)
			os.Exit(8)
		}
		if os.WriteFile("observed", []byte("modified"), 0600) != nil {
			os.Exit(14)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

type fakeAgent struct{ path string }

func (a fakeAgent) Command(ctx context.Context, dir, mode, prompt string) (*exec.Cmd, error) {
	cmd, err := (application.OpenCode{}).Command(ctx, dir, mode, prompt)
	if err != nil {
		return nil, err
	}
	// Refuse any PATH fallback to an installed executable.
	if cmd.Path != a.path {
		panic("unexpected executable")
	}
	return cmd, nil
}
func TestSourceFolderAgent(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX fake OpenCode")
	}
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	if err := os.WriteFile(filepath.Join(bin, "opencode"), []byte(`#!/bin/sh
case "$1" in
  session) echo '[]';;
  run) read -r line; printf '%s' "$line" > result;;
  *) exit 1;;
esac
`), 0700); err != nil {
		t.Fatal(err)
	}
	for _, explicit := range []bool{false, true} {
		m := taskModel(t)
		p := m.C.Find(m.project)
		dir := t.TempDir()
		r := Repo{ID: "main", Title: "Source", Path: dir, Unversioned: explicit}
		if !explicit {
			r.Ref = "refs/heads/main"
			r.Release = Policy{Enabled: true, Target: "production", Criterion: "deploy"}
		}
		p.Repos = []Repo{r}
		if err := m.app.Save(p); err != nil {
			t.Fatal(err)
		}
		m.C = m.app.Scan(m.ctx, "")
		p = m.C.Find(p.ID)
		if len(m.C.Diagnostics) != 0 || len(p.Reasons) != 0 || len(tracked(p)) != 0 || !strings.Contains(repoStatus(p.Repos[0]), "No Git") {
			t.Fatal(m.C.Diagnostics, p.Reasons, p.Repos)
		}
		press(m, "a")
		m.draft.Mode, m.draft.Text = "run", "test task"
		cmd := press(m, "l")
		for range 4 {
			if cmd == nil {
				t.Fatal(view(m))
			}
			_, cmd = m.Update(cmd())
		}
		p = m.C.Find(p.ID)
		if len(p.Runs) != 1 || p.Runs[0].Status != "success" || !strings.Contains(view(m), "No Git") || strings.Contains(view(m), "HEAD") {
			t.Fatal(view(m), p.Runs)
		}
		if b, err := os.ReadFile(filepath.Join(dir, "result")); err != nil || string(b) != "test task" {
			t.Fatal(string(b), err)
		}
		if _, err := os.Lstat(filepath.Join(dir, ".git")); !os.IsNotExist(err) {
			t.Fatal("unexpected Git initialization", err)
		}
	}
}

func TestAgentReturn(t *testing.T) {
	bin := t.TempDir()
	name := "opencode"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	path := filepath.Join(bin, name)
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, data, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("TEST_SECRET", "secret-token-value")
	for _, outcome := range []string{"success", "failed", "interrupted", "cancelled", "launch_failed"} {
		t.Run(outcome, func(t *testing.T) {
			t.Setenv("PHUB_FAKE_CHILD", outcome)
			m := taskModel(t)
			m.agent = fakeAgent{path}
			dir := filepath.Join(t.TempDir(), "work tree & 文")
			if b, err := exec.Command("git", "init", "-b", "main", dir).CombinedOutput(); err != nil {
				t.Fatal(err, string(b))
			}
			if b, err := exec.Command("git", "-C", dir, "-c", "user.name=test", "-c", "user.email=test@example.invalid", "commit", "--allow-empty", "-m", "initial").CombinedOutput(); err != nil {
				t.Fatal(err, string(b))
			}
			p := m.C.Find(m.project)
			p.Repos = []Repo{{ID: "repo", Title: "Test", Ref: "refs/heads/main", Path: dir}}
			if err := m.app.Save(p); err != nil {
				t.Fatal(err)
			}
			m.C = m.app.Scan(m.ctx, "")
			press(m, "k", "a")
			m.draft.Text = fakePrompt
			m.draft.Mode = "run"
			if outcome == "success" {
				other, e := lease.Acquire(dir)
				if e != nil {
					t.Fatal(e)
				}
				try := press(m, "l")
				m.Update(try())
				other.Release()
				if len(m.app.Load().Find(p.ID).Runs) != 0 {
					t.Fatal("agent started during command")
				}
				if m.modal != nil {
					press(m, "esc")
				}
			}
			cmd := press(m, "l")
			step := func() {
				t.Helper()
				if cmd == nil {
					t.Fatal(view(m))
				}
				_, cmd = m.Update(cmd())
			}
			step()
			if held, err := lease.Acquire(dir); err == nil {
				held.Release()
				t.Fatal("agent lease missing")
			}
			if runs := m.app.Load().Find(p.ID).Runs; len(runs) != 1 || runs[0].Status != "unverified" {
				t.Fatal(runs, view(m))
			}
			size(m, 80, 24)
			if outcome == "cancelled" {
				press(m, "esc")
			}
			if outcome == "launch_failed" {
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
			}
			step()
			step()
			step()
			p = m.C.Find(m.project)
			held, err := lease.Acquire(dir)
			if err != nil {
				t.Fatal(err)
			}
			held.Release()
			if m.page != "3" || !m.board || p.Tasks[0].Status != "todo" || len(p.Events) != 0 || len(p.Runs) != 1 || p.Runs[0].Status != outcome {
				t.Fatal(view(m), p.Runs)
			}
			r := p.Runs[0]
			if outcome == "success" && (r.Before != r.After || r.DirtyAfter != 1 || r.DirtyBefore != 0 || m.modal.actions["r"] == nil) {
				t.Fatal(view(m), r)
			}
			if _, err := os.Stat(filepath.Join(dir, "injected")); !os.IsNotExist(err) {
				t.Fatal("shell expansion")
			}
			b, err := os.ReadFile(filepath.Join(m.app.Home, "projects", p.ID, "events", r.ID+".md"))
			if err != nil {
				t.Fatal(err)
			}
			for _, private := range []string{"line one", "secret-token-value", "private transcript"} {
				if strings.Contains(string(b), private) || strings.Contains(view(m), private) {
					t.Fatal("private text leaked")
				}
			}
		})
	}
}
