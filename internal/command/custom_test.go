package command

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/lease"
)

func bashDefinition(cwd string) string {
	return fmt.Sprintf(`---
schema: 1
kind: command
id: check-script
title: Run repository checks
scope: project
executor: process
cwd: %s
program: bash
args: ["scripts/check file.sh", "--verbose", "two words"]
timeout_seconds: 300
env_allow: []
---
`, cwd)
}

func TestCustomDecode(t *testing.T) {
	for _, path := range []string{"", ".", "..", "/abs", `C:\temp`, "dir/../dir", "a//b", "a/.", ".git", "root://", "root://dev/../bad", "root://dev//a", "${repo.path}"} {
		e := Entry{Key: "project/p/check-script", Text: bashDefinition("custom\ncwd_path: " + fmt.Sprintf("%q", path))}
		if Decode(&e) == "" {
			t.Errorf("accepted %q", path)
		}
	}
	for _, text := range []string{
		bashDefinition("repo\ncwd_path: sub"),
		bashDefinition("workspace"),
		bashDefinition("repo\nplatforms: {windows: {program: bash, args: [-c, echo]}}"),
		strings.Replace(bashDefinition("repo"), "scripts/check file.sh", "${task.id}", 1),
		strings.Replace(bashDefinition("repo"), "scripts/check file.sh", "-c", 1),
		strings.Replace(bashDefinition("repo"), "scripts/check file.sh", "../script", 1),
		strings.Replace(bashDefinition("repo"), "scripts/check file.sh", "link/../script", 1),
	} {
		if Decode(&Entry{Key: "project/p/check-script", Text: text}) == "" {
			t.Errorf("accepted %s", text)
		}
	}
}

func TestBashUnavailable(t *testing.T) {
	s, _ := setup(t, 0)
	file(t, filepath.Join(s.Store.Home, "projects/p/commands/check-script.md"), bashDefinition("repo"))
	t.Setenv("PATH", t.TempDir())
	p, err := s.Plan(t.Context(), Request{Project: "p", Name: "project/p/check-script"})
	if err != nil || strings.Join(p.Blockers, ",") != "BASH_UNAVAILABLE" {
		t.Fatal(err, p.Lines())
	}
}

func requireBash(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil || runtime.GOOS == "windows" {
		t.Skip("requires POSIX Bash")
	}
}

func TestBashCustomAndRepo(t *testing.T) {
	requireBash(t)
	s, dirs := setup(t, 1)
	def := filepath.Join(s.Store.Home, "projects/p/commands/check-script.md")
	q := Request{Project: "p", Name: "project/p/check-script"}
	for _, sub := range []string{"", "working folder"} {
		cwd := "repo"
		if sub != "" {
			cwd = "custom\ncwd_path: " + sub
			file(t, def, bashDefinition(cwd))
			if p, _ := s.Plan(t.Context(), q); len(p.Blockers) == 0 {
				t.Fatal("implicit repository")
			}
			q.Repos = []string{"a"}
		}
		file(t, def, bashDefinition(cwd))
		dir := filepath.Join(dirs[0], sub)
		script := filepath.Join(dir, "scripts/check file.sh")
		file(t, script, `printf '%s\n' "$PWD" "$#" "$@" > result`)
		p := mustPlan(t, s, q)
		v := p.Participants[0].Programs[0]
		seen := false
		r := s.Execute(t.Context(), p, func(_ context.Context, review Review) bool {
			if review.Stage == "trust" {
				lines := strings.Join(review.Lines(), "\n")
				seen = len(v.ExeHash) == 64 && len(v.ScriptHash) == 64 && strings.Contains(lines, v.ExeHash) && strings.Contains(lines, v.ScriptHash)
			}
			return true
		}, nil)
		if !seen || r.State != "succeeded" || readText(t, filepath.Join(dir, "result")) != v.Dir+"\n2\n--verbose\ntwo words\n" {
			t.Fatal(r.Lines())
		}
		s.Revoke()
		r = s.Execute(t.Context(), p, func(_ context.Context, review Review) bool {
			if review.Stage == "trust" {
				file(t, script, "exit 1")
			}
			return true
		}, nil)
		if r.Code != "COMMAND_DRIFT" {
			t.Fatal(r.Lines())
		}
		if err := os.Remove(script); err != nil {
			t.Fatal(err)
		}
		outside := filepath.Join(t.TempDir(), "outside.sh")
		file(t, outside, "exit 0")
		if err := os.Symlink(outside, script); err != nil {
			t.Fatal(err)
		}
		if p, _ := s.Plan(t.Context(), q); len(p.Blockers) == 0 {
			t.Fatal("escaped script")
		}
		if sub != "" {
			q.Release = &ReleaseBinding{Project: "p", Repo: "a", Method: q.Name}
			if _, err := s.Plan(t.Context(), q); err == nil || err.Error() != "INVALID_RELEASE_BINDING" {
				t.Fatal(err)
			}
		}
	}
}

func TestMappedGitLeaseAndResume(t *testing.T) {
	requireBash(t)
	s, dirs := setup(t, 1)
	tree := filepath.Join(t.TempDir(), "linked")
	git(t, dirs[0], "worktree", "add", "--detach", tree)
	tree, err := filepath.EvalSymlinks(tree)
	if err != nil {
		t.Fatal(err)
	}
	file(t, filepath.Join(tree, "sub/scripts/check file.sh"), "exit 0")
	m := domain.Machine{Doc: domain.Doc{Schema: 1, Kind: "machine", ID: "test"}, Roots: map[string]string{"dev": tree}}
	if err := s.Store.Save(&m); err != nil {
		t.Fatal(err)
	}
	def := filepath.Join(s.Store.Home, "projects/p/commands/check-script.md")
	q := Request{Project: "p", Name: "project/p/check-script"}
	for _, target := range []string{filepath.Join(tree, "sub"), t.TempDir()} {
		link := filepath.Join(tree, "alias")
		file(t, filepath.Join(target, "scripts/check file.sh"), "exit 0")
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
		file(t, def, bashDefinition("custom\ncwd_path: root://dev/alias"))
		if p, _ := s.Plan(t.Context(), q); len(p.Blockers) == 0 {
			t.Fatal("alias")
		}
		if err := os.Remove(link); err != nil {
			t.Fatal(err)
		}
	}
	file(t, def, bashDefinition("custom\ncwd_path: root://dev/sub"))
	multi := q
	multi.Repos = []string{"a", "b"}
	if plan, err := s.Plan(t.Context(), multi); err != nil || len(plan.Blockers) == 0 {
		t.Fatal("expected ambiguous target", err, plan.Lines())
	}
	p := mustPlan(t, s, q)
	other, err := lease.Acquire(dirs[0])
	if err != nil {
		t.Fatal(err)
	}
	defer other.Release()
	if r := s.Execute(t.Context(), p, approve, nil); r.Code != "ROOT_BUSY" {
		t.Fatal(r.Lines())
	}
	other.Release()
	s.beforeJournal = func(e EventRecord) error {
		if e.State == "intent" {
			return fmt.Errorf("interrupted")
		}
		return nil
	}
	r := s.Execute(t.Context(), p, approve, nil)
	if r.State != "uncertain" {
		t.Fatal(r.Lines())
	}
	s = New(s.Store)
	m = s.Store.Load().Machine
	m.Roots["dev"] = t.TempDir()
	file(t, filepath.Join(m.Roots["dev"], "sub/scripts/check file.sh"), "exit 0")
	if err := s.Store.Save(&m); err != nil {
		t.Fatal(err)
	}
	if got := s.Resume(t.Context(), r.ID, "", approve, nil); got.Code != "COMMAND_DRIFT" {
		t.Fatal(got.Lines())
	}
	if got := s.Execute(t.Context(), p, approve, nil); got.Code != "COMMAND_DRIFT" {
		t.Fatal(got.Lines())
	}
	fresh := mustPlan(t, s, q)
	if got := s.Execute(t.Context(), fresh, approve, nil); got.State != "succeeded" {
		t.Fatal(got.Lines())
	}
}
