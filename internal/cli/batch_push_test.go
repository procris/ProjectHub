package cli

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/procris/ProjectHub/internal/application"
	"github.com/procris/ProjectHub/internal/command"
	. "github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/storage/markdown"
)

func TestBatchPushReconcileAfterChildSuccess(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX hooks")
	}
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_ALLOW_PROTOCOL", "file")
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	ctx := t.Context()
	a := fixture(t)
	b := Batch{Doc: markdown.Fresh("batch"), Action: "command", Command: "builtin/push-git", Created: time.Now().UTC()}
	var dirs, origins, bases []string
	for _, id := range []string{"test", "second", "third"} {
		d, origin := repo(t, id), t.TempDir()
		git(t, origin, "init", "--bare", "-b", "main")
		git(t, d, "config", "user.name", "Test")
		git(t, d, "config", "user.email", "test@example.invalid")
		put(t, filepath.Join(d, "VERSION"), "1.0.0\n")
		bases = append(bases, commit(t, d, "initial"))
		git(t, d, "remote", "add", "origin", origin)
		git(t, d, "push", "-u", "origin", "main")
		hook := filepath.Join(d, ".git", "hooks", "pre-push")
		put(t, hook, "#!/bin/sh\necho push >> .git/count\n")
		mustOK(t, os.Chmod(hook, 0700))
		put(t, filepath.Join(d, "тест файл"), "changed")
		p := a.Load().Find("test")
		if id != "test" {
			p.Doc = markdown.Fresh("project")
			p.ID, p.Title = id, id
		}
		p.Repos = []Repo{{
			ID: "web", Title: "Web", Path: d, Ref: "refs/heads/main",
			Commands: CommandPolicy{Version: VersionPolicy{Adapter: "version"}},
		}}
		mustOK(t, a.Save(p))
		b.Targets = append(b.Targets, BatchTarget{Project: id, Repo: "web"})
		dirs, origins = append(dirs, d), append(origins, origin)
	}

	const message = "update"
	b, _, err := a.PreviewBatch(ctx, b, message)
	mustOK(t, err)
	mustOK(t, a.ConfirmBatch(ctx, b, message))
	view := func() BatchView {
		t.Helper()
		v, err := a.Batch(b.ID)
		mustOK(t, err)
		return v
	}
	approve := func(context.Context, command.Review) bool { return true }
	mustOK(t, a.BatchStep(ctx, view(), message, nil, approve, nil))
	v := view()
	if v.Next() != 1 || v.Items[0].State != "succeeded" {
		t.Fatal(v.Items)
	}

	// Stop between the child's durable finish and the parent's acknowledgement.
	target := b.Targets[1]
	plan, err := a.Commands.Plan(ctx, command.Request{
		Project: target.Project, Repos: []string{target.Repo}, Name: b.Command, Message: message,
	})
	mustOK(t, err)
	if plan.Fingerprint != target.Plan {
		t.Fatal("second plan changed", plan.Lines())
	}
	runID := markdown.Fresh("run").ID
	mustOK(t, a.AdvanceBatch(v, "running", runID, ""))
	child := a.Commands.ExecuteReserved(ctx, plan, runID, approve, nil)
	if child.State != "succeeded" || child.ID != runID {
		t.Fatal(child.Lines())
	}
	heads := []string{git(t, dirs[0], "rev-parse", "HEAD"), git(t, dirs[1], "rev-parse", "HEAD"), bases[2]}
	third := fingerprint(t, dirs[2])
	checkEffects := func(done int) {
		t.Helper()
		if runs := a.Commands.History(""); len(runs) != done {
			t.Fatalf("want %d child runs, got %v", done, runs)
		}
		for i, d := range dirs {
			count, err := os.ReadFile(filepath.Join(d, ".git", "count"))
			if i < done {
				if err != nil || string(count) != "push\n" || heads[i] == bases[i] {
					t.Fatalf("project %d: pushes %q, HEAD %s, error %v", i+1, count, heads[i], err)
				}
			} else if !os.IsNotExist(err) || fingerprint(t, d) != third {
				t.Fatal("third project ran before explicit continuation")
			}
			if git(t, d, "rev-parse", "HEAD") != heads[i] || git(t, origins[i], "rev-parse", "HEAD") != heads[i] {
				t.Fatalf("project %d: expected local and remote HEAD %s", i+1, heads[i])
			}
		}
	}
	checkEffects(2)
	a, err = application.New(a.Home)
	mustOK(t, err)
	v = view()
	if v.Next() != 1 || v.Items[1].State != "running" || v.Items[1].Run != runID {
		t.Fatal(v.Items)
	}
	if err := a.BatchStep(ctx, v, message, nil, approve, nil); err == nil || err.Error() != "REVIEW_REQUIRED" {
		t.Fatalf("expected reconciliation gate, got %v", err)
	}
	mustOK(t, a.BatchDecision(v, "reconcile", ""))
	v = view()
	if v.Next() != 2 || v.Items[1].State != "succeeded" || v.Items[1].Run != runID ||
		v.Items[1].Attempt != 1 || v.Items[2].State != "ready" || v.Items[2].Run != "" {
		t.Fatal(v.Items)
	}
	checkEffects(2)
	mustOK(t, a.BatchStep(ctx, v, message, nil, approve, nil))
	v = view()
	if v.Next() != -1 || v.Counts["succeeded"] != 3 {
		t.Fatal(v.Items)
	}
	heads[2] = git(t, dirs[2], "rev-parse", "HEAD")
	checkEffects(3)
}
