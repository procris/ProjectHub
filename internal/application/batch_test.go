package application

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/procris/ProjectHub/internal/command"
	. "github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/storage/markdown"
)

func batchOK(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func batchFixture(t *testing.T, action string) (App, Batch, []string) {
	t.Helper()
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("requires sh")
	}
	for _, entry := range os.Environ() {
		if key, _, _ := strings.Cut(entry, "="); strings.HasPrefix(key, "GIT_") {
			t.Setenv(key, "")
			batchOK(t, os.Unsetenv(key))
		}
	}
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	a, err := New(t.TempDir())
	batchOK(t, err)
	batchOK(t, a.Init())
	b := Batch{Doc: markdown.Fresh("batch"), Action: action, Created: time.Now().UTC(), Title: "Check changes", Priority: "normal"}
	if action == "agent" {
		b.Body = "Inspect the local changes"
		b.Source, b.Revision = b.ID, Seal(b.Body)
	} else {
		b.Command = "workspace/check"
	}
	var dirs []string
	for _, id := range []string{"alpha", "beta"} {
		dir := t.TempDir()
		dirs = append(dirs, dir)
		batchOK(t, os.WriteFile(filepath.Join(dir, "check.sh"), []byte(`printf '%s\n' "$@" >> result`), 0600))
		git := func(args ...string) {
			t.Helper()
			cmd := exec.CommandContext(t.Context(), "git", args...)
			cmd.Dir = dir
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("git %v: %v: %s", args, err, out)
			}
		}
		git("init", "-b", "main")
		git("add", "check.sh")
		git("-c", "user.name=test", "-c", "user.email=test@example.invalid", "commit", "-m", "base")
		p := Project{Stage: "active", Repos: []Repo{{ID: "api", Title: "API", Path: dir, Ref: "refs/heads/main"}}}
		p.Doc = markdown.Fresh("project")
		p.ID, p.Title, p.Created, p.Updated = id, id, b.Created, b.Created
		batchOK(t, a.Save(&p))
		b.Targets = append(b.Targets, BatchTarget{Project: id, Repo: "api"})
	}
	if action == "command" {
		const def = `---
schema: 1
kind: command
id: check
title: Check
scope: workspace
executor: process
cwd: repo
program: sh
args: ["check.sh", "workspace", "${project.id}"]
timeout_seconds: 5
env_allow: []
---
`
		for _, scope := range []string{"workspace", "project"} {
			batchOK(t, a.Commands.Save("alpha", "", "check", scope, strings.ReplaceAll(def, "workspace", scope), ""))
		}
	}
	return a, b, dirs
}

func batchView(t *testing.T, a App, b Batch) BatchView {
	t.Helper()
	v, err := a.Batch(b.ID)
	batchOK(t, err)
	return v
}

func confirmedBatch(t *testing.T, a App, b Batch) BatchView {
	t.Helper()
	b, lines, err := a.PreviewBatch(t.Context(), b, "")
	if err != nil {
		t.Fatalf("preview: %v: %v", err, lines)
	}
	batchOK(t, a.ConfirmBatch(t.Context(), b, ""))
	return batchView(t, a, b)
}

func TestBatchWorkspaceProcessConcurrentStarts(t *testing.T) {
	a, b, dirs := batchFixture(t, "command")
	ctx := t.Context()
	b, lines, err := a.PreviewBatch(ctx, b, "")
	batchOK(t, err)
	preview := strings.Join(lines, "\n")
	for i, target := range b.Targets {
		if !strings.Contains(preview, dirs[i]) || !strings.Contains(preview, target.Project+" · workspace/check") || target.Plan == "" {
			t.Fatal(lines)
		}
	}
	batchOK(t, a.ConfirmBatch(ctx, b, ""))
	v := batchView(t, a, b)
	approve := func(context.Context, command.Review) bool { return true }
	start, results := make(chan struct{}), make(chan error, 2)
	for range 2 {
		go func() {
			<-start
			results <- a.BatchStep(ctx, v, "", nil, approve, nil)
		}()
	}
	close(start)
	if x, y := <-results, <-results; (x == nil) == (y == nil) {
		t.Fatalf("expected one accepted start: %v, %v", x, y)
	}
	first := batchView(t, a, b)
	if first.Next() != 1 || first.Items[0].State != "succeeded" || first.Items[0].Attempt != 1 || first.Items[1].State != "ready" {
		t.Fatal(first.Items)
	}
	if _, err := os.Stat(filepath.Join(dirs[1], "result")); !os.IsNotExist(err) {
		t.Fatalf("second target ran without continuation: %v", err)
	}
	if err := a.BatchStep(ctx, v, "", nil, approve, nil); !errors.Is(err, batchDrift) {
		t.Fatalf("stale cursor: %v", err)
	}
	batchOK(t, a.BatchStep(ctx, first, "", nil, approve, nil))
	done := batchView(t, a, b)
	if done.Next() != -1 || done.Counts["succeeded"] != 2 {
		t.Fatal(done.Items)
	}
	for i, item := range done.Items {
		data, err := os.ReadFile(filepath.Join(dirs[i], "result"))
		batchOK(t, err)
		run, err := a.Commands.Show(item.Run)
		batchOK(t, err)
		if string(data) != "workspace\n"+item.Project+"\n" || run.Plan.Fingerprint != b.Targets[i].Plan || run.Project != item.Project {
			t.Fatalf("wrong execution: %v %q", item, data)
		}
	}
}

func TestBatchTreeDrift(t *testing.T) {
	a, b, dirs := batchFixture(t, "command")
	ctx := t.Context()
	b, _, err := a.PreviewBatch(ctx, b, "")
	batchOK(t, err)
	path := filepath.Join(dirs[0], "untracked")
	batchOK(t, os.WriteFile(path, []byte("before confirmation"), 0600))
	if err := a.ConfirmBatch(ctx, b, ""); !errors.Is(err, batchDrift) {
		t.Fatalf("confirmation after drift: %v", err)
	}
	v := confirmedBatch(t, a, b)
	batchOK(t, os.WriteFile(path, []byte("after confirmation"), 0600))
	if err := a.BatchStep(ctx, v, "", nil, nil, nil); !errors.Is(err, batchDrift) {
		t.Fatalf("dispatch after drift: %v", err)
	}
	if got := batchView(t, a, b); got.Cursor() != v.Cursor() || got.Items[0].Run != "" {
		t.Fatal(got.Items)
	}
}

type batchAgent struct {
	dirs, prompts []string
}

func (f *batchAgent) Command(ctx context.Context, dir, mode, prompt string) (*exec.Cmd, error) {
	if mode != "run" {
		return nil, errors.New("expected run mode")
	}
	f.dirs = append(f.dirs, dir)
	f.prompts = append(f.prompts, prompt)
	cmd := exec.CommandContext(ctx, "sh", "check.sh", "agent")
	cmd.Dir = dir
	return cmd, nil
}

func TestBatchAgentReview(t *testing.T) {
	a, b, dirs := batchFixture(t, "agent")
	v := confirmedBatch(t, a, b)
	fake := &batchAgent{}
	for i, dir := range dirs {
		if err := a.BatchStep(t.Context(), v, "", fake, nil, nil); err != nil {
			t.Fatalf("dispatch %s: %v", v.Items[i].Project, err)
		}
		v = batchView(t, a, b)
		item := v.Items[i]
		if v.Next() != i || item.State != "review" || item.Reason != "success" || item.Status != "todo" {
			t.Fatal(v.Items)
		}
		if len(fake.dirs) != i+1 || fake.dirs[i] != dir || !strings.Contains(fake.prompts[i], b.Body) || strings.Contains(fake.prompts[i], dirs[1-i]) {
			t.Fatal(fake)
		}
		runs := a.Load().Find(item.Project).Runs
		if len(runs) != 1 || runs[0].ID != item.Run || runs[0].Task != item.Child || runs[0].End.IsZero() {
			t.Fatal(runs)
		}
		if err := a.BatchStep(t.Context(), v, "", fake, nil, nil); err == nil || err.Error() != "REVIEW_REQUIRED" || len(fake.dirs) != i+1 {
			t.Fatalf("review bypass: %v", err)
		}
		batchOK(t, a.BatchDecision(v, "review", ""))
		v = batchView(t, a, b)
		if v.Items[i].State != "succeeded" || v.Items[i].Status != "todo" {
			t.Fatal(v.Items)
		}
	}
}

func TestBatchAgentUnknownLaunch(t *testing.T) {
	a, b, _ := batchFixture(t, "agent")
	v := confirmedBatch(t, a, b)
	// Simulate a crash after the reservation but before a child result exists.
	batchOK(t, a.AdvanceBatch(v, "running", "run-unknown", ""))
	a, err := New(a.Home)
	batchOK(t, err)
	fake := &batchAgent{}
	for _, state := range []string{"running", "uncertain"} {
		v = batchView(t, a, b)
		if v.Items[0].State != state || v.Items[0].Run != "run-unknown" {
			t.Fatal(v.Items)
		}
		if err := a.BatchStep(t.Context(), v, "", fake, nil, nil); err == nil || err.Error() != "REVIEW_REQUIRED" || len(fake.dirs) != 0 {
			t.Fatalf("unsafe relaunch: %v", err)
		}
		if err := a.BatchDecision(v, "review", ""); !errors.Is(err, batchDrift) {
			t.Fatalf("review without result: %v", err)
		}
		if state == "running" {
			batchOK(t, a.BatchDecision(v, "reconcile", ""))
		}
	}
	batchOK(t, a.BatchDecision(v, "skipped", "checked manually"))
	batchOK(t, a.BatchDecision(batchView(t, a, b), "cancelled", ""))
	if got := batchView(t, a, b); got.Next() != -1 || got.Items[0].State != "skipped" || got.Items[1].State != "cancelled" {
		t.Fatal(got.Items)
	}
}

func TestBatchPauseSkipCancel(t *testing.T) {
	a, b, _ := batchFixture(t, "agent")
	v := confirmedBatch(t, a, b)
	if a.BatchDecision(v, "skipped", "  ") == nil {
		t.Fatal("empty skip reason")
	}
	batchOK(t, a.BatchDecision(v, "skipped", "manual follow-up"))
	a, err := New(a.Home)
	batchOK(t, err)
	v = batchView(t, a, b)
	if v.Next() != 1 || v.Items[0].Reason != "manual follow-up" {
		t.Fatal(v.Items)
	}
	batchOK(t, a.BatchDecision(v, "cancelled", ""))
	v = batchView(t, a, b)
	if v.Next() != -1 || v.Counts["cancelled"] != 1 || v.Counts["skipped"] != 1 || v.Items[1].Status != "todo" {
		t.Fatal(v)
	}
	if a.BatchStep(t.Context(), v, "", &batchAgent{}, nil, nil) == nil {
		t.Fatal("terminal replay")
	}
}

func TestBatchRejectSharedRootAndReorder(t *testing.T) {
	a, b, dirs := batchFixture(t, "command")
	ctx := t.Context()
	reviewed, _, err := a.PreviewBatch(ctx, b, "")
	batchOK(t, err)
	reviewed.Targets[0], reviewed.Targets[1] = reviewed.Targets[1], reviewed.Targets[0]
	if a.ConfirmBatch(ctx, reviewed, "") == nil {
		t.Fatal("order changed without preview")
	}
	p := a.Load().Find("beta")
	p.Repos[0].Path = dirs[0]
	batchOK(t, a.Save(p))
	_, _, err = a.PreviewBatch(ctx, b, "")
	if err == nil || !strings.Contains(err.Error(), "SHARED_WORKING_DIRECTORY") {
		t.Fatal(err)
	}
	views, err := a.Batches()
	batchOK(t, err)
	if len(views) != 0 {
		t.Fatal("blocked preview published")
	}
}

func TestBatchReviewLinksAndChildDrift(t *testing.T) {
	a, b, _ := batchFixture(t, "agent")
	v := confirmedBatch(t, a, b)
	p := a.Load().Find("alpha")
	child := p.Task(v.Items[0].Child)
	child.Title = "local edit"
	child.Updated = time.Now().UTC()
	batchOK(t, a.Save(child))
	fake := &batchAgent{}
	if a.BatchStep(t.Context(), v, "", fake, nil, nil) == nil || len(fake.dirs) != 0 {
		t.Fatal("stale child launched")
	}
	batchOK(t, a.AdvanceBatch(v, "running", "run-lost", ""))
	batchOK(t, a.BatchDecision(batchView(t, a, b), "reconcile", ""))
	c := a.Scan(t.Context(), "")
	if len(c.Find("alpha").Batches) != 1 || len(c.WorkspaceReasons) == 0 || c.WorkspaceReasons[0].Facts["batch_id"] != b.ID {
		t.Fatal(c.WorkspaceReasons)
	}
	report, err := a.Resume(t.Context(), "alpha")
	batchOK(t, err)
	for _, section := range report.Sections {
		for _, item := range section.Items {
			if item.Kind == "batch" && item.ID == b.ID {
				return
			}
		}
	}
	t.Fatal("missing Resume link")
}
