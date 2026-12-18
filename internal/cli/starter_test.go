package cli

import (
	"context"
	"fmt"
	"github.com/procris/ProjectHub/internal/application"
	"github.com/procris/ProjectHub/internal/command"
	. "github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/lease"
	"github.com/procris/ProjectHub/internal/storage/markdown"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func compose(t *testing.T, metadata bool) (application.App, Project, Starter, string, string) {
	t.Helper()
	a, src, target := linked(t)
	ctx := t.Context()
	other := repo(t, "core")
	put(t, filepath.Join(other, "auth"), "login\n")
	put(t, filepath.Join(other, "package.json"), "second")
	commit(t, other, "auth")
	put(t, filepath.Join(src, "package.json"), "first")
	commit(t, src, "manifest")
	p := a.Load().Find("test")
	note := filepath.Join(t.TempDir(), "architecture.md")
	put(t, note, "private source text\n")
	p.Resources = []Resource{{ID: "note", Title: "Design", Path: note, Type: "file"}}
	mustOK(t, a.Save(p))
	p.Doc = markdown.Fresh("project")
	p.ID = "core"
	p.Resources = nil
	p.Repos[0].Path = other
	mustOK(t, a.Save(p))
	now := time.Now().UTC()
	dest := Project{Meta: Meta{Doc: markdown.Fresh("project"), Title: "Starter", Created: now, Updated: now}, Stage: "active"}
	l := uiLink()
	l.Include = append(l.Include, "package.json")
	auth := l
	auth.Source = "core"
	auth.Include = []string{"auth", "package.json"}
	auth.Type = "authentication"
	doc := Link{Source: "test", Resource: "note", Mode: "snapshot", Watch: Watch{Kind: "resource"}, Type: "template", Destination: "notes"}
	s := Starter{Inputs: []Input{{Link: l, Technology: "node", Version: "20", Purpose: "UI"}, {Link: auth, Technology: "node", Version: "22"}, {Link: doc}}}
	if !metadata {
		dest.Repos = []Repo{{ID: "web", Title: "Web", Path: target, Ref: "refs/heads/main"}}
		s.Repo = "web"
	}
	s, e := a.PreviewStarter(ctx, dest, s)
	mustOK(t, e)
	if len(s.Conflicts) != 2 || s.State != "draft" || a.Load().Find(dest.ID) != nil {
		t.Fatal(s.Conflicts)
	}
	s.Choices = map[string]Choice{"version::node": {Action: "manual", Reason: "review compatibility"}, s.Inputs[1].ID + ":package.json": {Action: "manual", Reason: "reconcile dependencies"}}
	s, e = a.PreviewStarter(ctx, dest, s)
	mustOK(t, e)
	if s.State != "ready" || strings.Contains(s.Brief, "private source text") || !strings.Contains(s.Brief, "reconcile dependencies") {
		t.Fatal(s.Conflicts)
	}
	again, e := a.PreviewStarter(ctx, dest, s)
	mustOK(t, e)
	if again.Fingerprint != s.Fingerprint {
		t.Fatal("unstable")
	}
	return a, dest, s, src, target
}
func TestStarterPublication(t *testing.T) {
	for _, meta := range []bool{true, false} {
		a, p, s, _, target := compose(t, meta)
		for range 2 {
			mustOK(t, a.SaveStarter(t.Context(), p, s))
		}
		a, e := application.New(a.Home)
		mustOK(t, e)
		c := a.Load()
		q := c.Find(p.ID)
		if len(c.Diagnostics) > 0 || q == nil || len(q.Uses) != 3 || len(q.Starters) != 1 || q.Starter(s.ID).Brief != s.Brief {
			t.Fatal(c.Diagnostics)
		}
		if _, e = os.Stat(filepath.Join(target, "import")); !os.IsNotExist(e) {
			t.Fatal("mutation")
		}
		for range 2 {
			_, e = a.StarterTask(p.ID, s.ID)
			mustOK(t, e)
		}
		if len(a.Load().Find(p.ID).Tasks) != 1 {
			t.Fatal("tasks")
		}
		if !meta {
			d, e := a.StarterDraft(t.Context(), a.Load().Find(p.ID), s.ID)
			mustOK(t, e)
			if d.Text != s.Brief {
				t.Fatal("prompt")
			}
		}
	}
}
func approveCopy(context.Context, command.Review) bool { return true }

type briefAgent struct{ received string }

func (b *briefAgent) Command(ctx context.Context, dir, mode, prompt string) (*exec.Cmd, error) {
	b.received = prompt
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^$")
	cmd.Dir = dir
	return cmd, nil
}
func TestStarterAgent(t *testing.T) {
	a, p, s, src, _ := compose(t, false)
	ctx := t.Context()
	mustOK(t, a.SaveStarter(ctx, p, s))
	_, e := a.StarterTask(p.ID, s.ID)
	mustOK(t, e)
	q := a.Scan(ctx, p.ID).Find(p.ID)
	d, e := a.StarterDraft(ctx, q, s.ID)
	mustOK(t, e)
	d.Mode = "run"
	agent := &briefAgent{}
	run, cmd, e := a.BeginRun(ctx, q, d, agent)
	mustOK(t, e)
	if agent.received != s.Brief {
		t.Fatal("wrong brief")
	}
	mustOK(t, cmd.Run())
	_, e = a.FinishRun(ctx, *q.Repo(s.Repo), run, cmd, nil, false)
	mustOK(t, e)
	if a.Load().Find(p.ID).Uses[0].Applied != "" {
		t.Fatal("agent adoption")
	}
	commit(t, src, "advance")
	agent.received = ""
	if _, _, e = a.BeginRun(ctx, q, d, agent); e == nil || agent.received != "" {
		t.Fatal("stale handoff")
	}
}
func TestTransferDrift(t *testing.T) {
	a, p, s, src, target := compose(t, false)
	ctx := t.Context()
	mustOK(t, a.SaveStarter(ctx, p, s))
	plan, e := a.Commands.Plan(ctx, command.Request{Project: p.ID, Name: "transfer", Transfer: &command.Transfer{Starter: s.ID}})
	mustOK(t, e)
	attempt := func(fn func()) {
		r := a.Commands.Execute(ctx, plan, func(_ context.Context, v command.Review) bool {
			if v.Stage == "local" {
				fn()
			}
			return true
		}, nil)
		if r.State != "blocked" || r.ID != "" {
			t.Fatal(r.State, r.Code)
		}
	}
	attempt(a.Commands.Revoke)
	if runtime.GOOS != "windows" {
		out := t.TempDir()
		attempt(func() { mustOK(t, os.Symlink(out, filepath.Join(target, "import"))) })
		entries, e := os.ReadDir(out)
		mustOK(t, e)
		if len(entries) != 0 {
			t.Fatal("escape")
		}
		mustOK(t, os.Remove(filepath.Join(target, "import")))
	}
	file := filepath.Join(target, "import", "package.json")
	attempt(func() { mustOK(t, os.MkdirAll(filepath.Dir(file), 0700)); put(t, file, "local") })
	b, e := os.ReadFile(file)
	mustOK(t, e)
	if string(b) != "local" {
		t.Fatal("lost edit")
	}
	mustOK(t, os.Remove(file))
	other := repo(t, "replacement")
	commit(t, other, "replacement")
	remap := func(path string) { q := a.Load().Find(p.ID); q.Repos[0].Path = path; mustOK(t, a.Save(q)) }
	attempt(func() { remap(other) })
	remap(target)
	attempt(func() { commit(t, src, "new") })
}
func TestTransferPolicy(t *testing.T) {
	a, src, target := linked(t)
	ctx := t.Context()
	for _, name := range []string{"ui/.env", "ui/private.pem", "ui/hooks/pre-commit", "ui/large"} {
		path := filepath.Join(src, name)
		mustOK(t, os.MkdirAll(filepath.Dir(path), 0700))
		put(t, path, "SENSITIVE_FIXTURE")
		if name == "ui/large" {
			mustOK(t, os.Truncate(path, 8<<20+1))
		}
	}
	commit(t, src, "unsafe")
	l := uiLink()
	l.Choice = "pending"
	link := saveLink(t, a, l)
	q := command.Request{Project: "consumer", Name: "transfer", Transfer: &command.Transfer{Link: link.ID}}
	plan, e := a.Commands.Plan(ctx, q)
	mustOK(t, e)
	if len(plan.Blockers) != 4 || strings.Contains(strings.Join(plan.Lines(), "\n"), "SENSITIVE_FIXTURE") {
		t.Fatal(plan.Blockers)
	}
	if run := a.Commands.Execute(ctx, plan, approveCopy, nil); run.State != "blocked" {
		t.Fatal(run.State)
	}
	if git(t, target, "status", "--porcelain") != "" {
		t.Fatal("unexpected writes")
	}
}
func TestTransferLifecycle(t *testing.T) {
	a, p, s, src, target := compose(t, false)
	ctx := t.Context()
	mustOK(t, a.SaveStarter(ctx, p, s))
	q := command.Request{Project: p.ID, Name: "transfer", Transfer: &command.Transfer{Starter: s.ID}}
	head := git(t, target, "rev-parse", "HEAD")
	status := git(t, target, "status", "--porcelain")
	plan, e := a.Commands.Plan(ctx, q)
	mustOK(t, e)
	if git(t, target, "status", "--porcelain") != status || git(t, src, "status", "--porcelain") != "" {
		t.Fatal("preview mutated checkout")
	}
	file := filepath.Join(target, "import", "ui", "button")
	if _, e = os.Stat(file); !os.IsNotExist(e) {
		t.Fatal(e)
	}
	lock, e := lease.Acquire(target)
	mustOK(t, e)
	run := a.Commands.Execute(ctx, plan, approveCopy, nil)
	lock.Release()
	if run.Code != "ROOT_BUSY" {
		t.Fatal(run.Code, plan.Blockers)
	}
	run = a.Commands.Execute(ctx, plan, approveCopy, nil)
	if run.State != "succeeded" {
		t.Fatal(run.Code, run.Events)
	}
	b, e := os.ReadFile(file)
	mustOK(t, e)
	if string(b) != "one\n" {
		t.Fatal(string(b))
	}
	if git(t, target, "rev-parse", "HEAD") != head || git(t, target, "diff", "--cached", "--name-only") != "" || len(a.Load().Find(p.ID).Events) != 0 {
		t.Fatal("unexpected external effect")
	}
	for name, want := range map[string]string{"import/package.json": "first", "import/auth": "login\n", "notes/architecture.md": "private source text\n"} {
		got, e := os.ReadFile(filepath.Join(target, name))
		mustOK(t, e)
		if string(got) != want {
			t.Fatal(name)
		}
	}
	for i, row := range s.Inputs {
		r, e := a.CompareLink(ctx, p.ID, row.ID, "reviewed")
		mustOK(t, e)
		if r.Applied != "" {
			t.Fatal("automatic adoption")
		}
		if i == 2 {
			continue
		}
		_, e = a.DecideLink(ctx, r, LinkFact{Action: "adopt", Rationale: "verified", Run: run.ID})
		if i == 1 && e == nil {
			t.Fatal("partial adoption")
		}
		if i == 1 {
			_, e = a.DecideLink(ctx, r, LinkFact{Action: "partial", Rationale: "manual merge", Run: run.ID, Included: []string{"auth"}, Outstanding: []string{"package.json"}})
			mustOK(t, e)
			pending, e := a.CompareLink(ctx, p.ID, row.ID, "reviewed")
			mustOK(t, e)
			if pending.Applied != "" || pending.Code != "UPSTREAM_CHANGED" || pending.Run != run.ID {
				t.Fatal("partial closed review")
			}
		}
		if i == 0 {
			mustOK(t, e)
		}
	}
	commit(t, target, "adopt")
	put(t, filepath.Join(src, "ui", "button"), "new")
	tip := commit(t, src, "upstream")
	id := s.Inputs[0].ID
	r, e := a.CompareLink(ctx, p.ID, id, "reviewed")
	mustOK(t, e)
	if r.Count != 1 {
		t.Fatal(r.Count)
	}
	_, e = a.DecideLink(ctx, r, LinkFact{Action: "task"})
	mustOK(t, e)
	a, e = application.New(a.Home)
	mustOK(t, e)
	q.Transfer = &command.Transfer{Link: id}
	plan, e = a.Commands.Plan(ctx, q)
	mustOK(t, e)
	if len(plan.Blockers) == 0 {
		t.Fatal("unapproved replacement")
	}
	q.Transfer.Choices = map[string]Choice{id + ":ui/button": {Action: "replace"}}
	plan, e = a.Commands.Plan(ctx, q)
	mustOK(t, e)
	run = a.Commands.Execute(ctx, plan, func(_ context.Context, v command.Review) bool { return v.Stage != "overwrite" }, nil)
	if run.State != "blocked" {
		t.Fatal("overwrite")
	}
	run = a.Commands.Execute(ctx, plan, approveCopy, nil)
	if run.State != "succeeded" {
		t.Fatal(run.Code, run.Events)
	}
	r, e = a.CompareLink(ctx, p.ID, id, "reviewed")
	mustOK(t, e)
	_, e = a.DecideLink(ctx, r, LinkFact{Action: "adopt", Rationale: "checked", Run: run.ID})
	mustOK(t, e)
	c := a.Scan(ctx, "")
	r = *c.Find(p.ID).Relationship(id)
	if r.Applied != tip || r.Count != 0 || len(c.Find(p.ID).Commands) < 2 || len(c.Find("test").UsedBy) != 2 {
		t.Fatal(r.State, len(c.Find(p.ID).Commands))
	}
}
func TestTransferRecovery(t *testing.T) {
	a, p, s, _, target := compose(t, false)
	ctx := t.Context()
	mustOK(t, a.SaveStarter(ctx, p, s))
	plan, e := a.Commands.Plan(ctx, command.Request{Project: p.ID, Name: "transfer", Transfer: &command.Transfer{Starter: s.ID}})
	mustOK(t, e)
	sub, cancel := context.WithCancel(ctx)
	defer cancel()
	run := a.Commands.Execute(sub, plan, approveCopy, func(v command.Progress) {
		if v.Step == "transfer/0001" && strings.HasPrefix(v.Output, "succeeded") {
			cancel()
		}
	})
	if run.State != "cancelled" {
		t.Fatal(run.State, run.Events)
	}
	// Reproduce the durable prefix left when installation beats result publication.
	for _, ev := range run.Events {
		if ev.Step == "transfer/0001" && ev.State == "intent" {
			for n := ev.Sequence + 1; n <= len(run.Events); n++ {
				mustOK(t, os.Remove(filepath.Join(a.Home, "runs", run.ID, "events", fmt.Sprintf("%08d.md", n))))
			}
			break
		}
	}
	a, e = application.New(a.Home)
	mustOK(t, e)
	file := filepath.Join(target, plan.Copy.Files[0].Destination)
	data, e := os.ReadFile(file)
	mustOK(t, e)
	put(t, file, "unexpected")
	again := a.Commands.Resume(ctx, run.ID, "", approveCopy, nil)
	if again.State != "blocked" {
		t.Fatal(again.State)
	}
	b, _ := os.ReadFile(file)
	if string(b) != "unexpected" {
		t.Fatal("lost edit")
	}
	put(t, file, string(data))
	again = a.Commands.Resume(ctx, run.ID, "", approveCopy, nil)
	if again.State != "succeeded" {
		t.Fatal(again.Code, again.Events)
	}
}
