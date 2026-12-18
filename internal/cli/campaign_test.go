package cli

import (
	"bytes"
	tea "charm.land/bubbletea/v2"
	"encoding/json"
	"fmt"
	"github.com/procris/ProjectHub/internal/application"
	"github.com/procris/ProjectHub/internal/command"
	. "github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/lease"
	"github.com/procris/ProjectHub/internal/tui"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

func mustOK(t *testing.T, e error) {
	t.Helper()
	if e != nil {
		t.Fatal(e)
	}
}
func fakeProgram(t *testing.T, a application.App, name, body, args string) {
	t.Helper()
	dir := filepath.Join(a.Home, "commands")
	mustOK(t, os.MkdirAll(dir, 0700))
	root := a.Load().Find("test").Repos[0].Path
	if name == "verify" {
		root = a.Load().Find("test").Repo("api").Path
	}
	put(t, filepath.Join(root, name), body+"\n")
	if name == "ship" {
		git(t, root, "add", name)
		git(t, root, "commit", "-m", "fixture")
	}
	put(t, filepath.Join(dir, name+".md"), fmt.Sprintf("---\nschema: 1\nkind: command\nid: %s\ntitle: Test\nscope: workspace\nexecutor: process\ncwd: repo\nprogram: sh\nargs: %s\ntimeout_seconds: 30\n---\n", name, args))
}
func approvedCLI(t *testing.T, a application.App, args ...string) string {
	t.Helper()
	var out, diag bytes.Buffer
	code := RunInput(t.Context(), append([]string{"--home", a.Home}, args...), strings.NewReader("yes\nyes\nyes\n"), true, &out, &diag, nil)
	if code != 0 {
		t.Fatal(args, code, diag.String(), out.String())
	}
	return out.String()
}
func TestReleaseCampaignLifecycle(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX test double")
	}
	ctx := t.Context()
	web, api := repo(t, "web"), repo(t, "api")
	w1, a1 := commit(t, web, "W1"), commit(t, api, "A1")
	a := fixture(t, web, api)
	p := a.Load().Find("test")
	p.Repos[0].Components = []Component{{ID: "default", Targets: []Target{{ID: "production", Criterion: "deploy"}, {ID: "staging", Criterion: "deploy"}}}}
	mustOK(t, a.Save(p))
	run(t, a, 0, recordArgs("web", "1", w1, 1)...)
	run(t, a, 0, recordArgs("api", "1", a1, 1)...)
	w2, a2 := commit(t, web, "W2"), commit(t, api, "A2")
	before := fingerprint(t, web) + fingerprint(t, api)
	args := []string{"release", "plan", "--project", "test", "--target", "production", "--item", "web/default", "--item", "api/default", "--json"}
	var plan Campaign
	mustOK(t, json.Unmarshal([]byte(run(t, a, 0, args...)), &plan))
	run(t, a, 1, append(args, "--save", "--fingerprint", plan.Fingerprint)...)
	mustOK(t, json.Unmarshal([]byte(approvedCLI(t, a, append(args, "--save", "--fingerprint", plan.Fingerprint)...)), &plan))
	start := func(i int) Observation {
		var o Observation
		mustOK(t, json.Unmarshal([]byte(run(t, a, 0, "release", "start", "--campaign", plan.ID, "--item", plan.Items[i].ID, "--json")), &o))
		return o
	}
	backend := start(1)
	report := func(o Observation, sha string) Observation {
		var r Observation
		mustOK(t, json.Unmarshal([]byte(run(t, a, 0, "release", "report", "--campaign", plan.ID, "--item", o.Item, "--attempt", o.Attempt, "--result", "success", "--sha", sha, "--version", "2", "--occurred-at", "2025-01-02T10:00:00Z", "--released-at", "2025-01-02T10:00:00Z", "--source", "ci", "--event-id", o.Repo, "--evidence", "https://ci.invalid/run?secret=SENTINEL", "--json")), &r))
		return r
	}
	r := report(backend, a2)
	if report(backend, a2).ID != r.ID || strings.Contains(r.Evidence, "SENTINEL") {
		t.Fatal(r)
	}
	proof := command.Proof{Schema: 1, VerifyRequest: command.VerifyRequest{Stream: r.Stream, Source: r.Source, External: r.External}, Outcome: "success", SHA: a2, Version: "2", Released: r.Released, Evidence: r.Evidence}
	b, _ := json.Marshal(proof)
	fakeProgram(t, a, "verify", "read -r request\nprintf '%s' '"+string(b)+"'", "[verify]")
	approvedCLI(t, a, "release", "verify", "--campaign", plan.ID, "--report", r.ID)
	mustOK(t, os.Remove(filepath.Join(api, "verify")))
	a, _ = application.New(a.Home)
	check := func(n int) {
		t.Helper()
		var v CampaignView
		mustOK(t, json.Unmarshal([]byte(run(t, a, 0, "release", "show", "--campaign", plan.ID, "--json")), &v))
		if v.Confirmed != n || v.Total != 2 {
			t.Fatal(v)
		}
	}
	check(1)
	if !strings.Contains(run(t, a, 0, "release", "resume", "--campaign", plan.ID, "--json"), plan.Items[0].ID) {
		t.Fatal("remaining item missing")
	}
	stage := recordArgs("web", "2", w2, 2)
	for i, s := range stage {
		if s == "production" {
			stage[i] = "staging"
		}
	}
	run(t, a, 0, stage...)
	check(1)
	m := tui.New(a.Scan(ctx, ""))
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 36})
	if !strings.Contains(m.View().Content, "1/2") {
		t.Fatal(m.View().Content)
	}
	if fingerprint(t, web)+fingerprint(t, api) != before {
		t.Fatal("checkout changed")
	}
	w3 := commit(t, web, "W3")
	before = fingerprint(t, web) + fingerprint(t, api)
	r = report(start(0), w2)
	approvedCLI(t, a, "release", "confirm", "--campaign", plan.ID, "--report", r.ID)
	check(2)
	if !strings.Contains(run(t, a, 1, "check", "--json"), w3) {
		t.Fatal("missing W3")
	}
	stage = recordArgs("web", "3", w3, 3)
	for i, s := range stage {
		if s == "production" {
			stage[i] = "staging"
		}
	}
	run(t, a, 0, stage...)
	fact := run(t, a, 0, recordArgs("web", "3", w3, 3)...)
	run(t, a, 0, "check")
	approvedCLI(t, a, "release", "rollback", "--project", "test", "--release", fact, "--sha", w2, "--version", "2", "--released-at", "2025-01-04T10:00:00Z", "--reason", "restore")
	check(2)
	run(t, a, 1, "check")
	if fingerprint(t, web)+fingerprint(t, api) != before {
		t.Fatal("checkout changed")
	}
}
func managed(t *testing.T, body string) (application.App, application.Ticket, string) {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("Linux fake worker")
	}
	ctx := t.Context()
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	dir := repo(t, "task")
	commit(t, dir, "base")
	a := fixture(t, dir)
	fakeProgram(t, a, "ship", body, `[ship,"${release.expected_sha}"]`)
	q := application.Selection{Project: "test", Target: "production", Method: "workspace/ship", Items: []string{"web/default"}}
	plan, e := a.Delivery.Preview(ctx, q)
	mustOK(t, e)
	plan, e = a.Delivery.Freeze(ctx, q, plan.Fingerprint)
	mustOK(t, e)
	ev, e := a.Delivery.Start(ctx, plan.ID, plan.Items[0].ID)
	mustOK(t, e)
	j, _, e := a.Jobs.ForAttempt(ctx, ev)
	mustOK(t, e)
	mustOK(t, a.Jobs.Setup(ctx, j))
	ticket, e := a.Jobs.Review(ctx, j.ID, "")
	mustOK(t, e)
	return a, ticket, dir
}
func TestManagedReleaseWorktree(t *testing.T) {
	a, ticket, dir := managed(t, `test "$(git rev-parse HEAD)" = "$1"`)
	other := fixture(t, ticket.Job.Root)
	ordinary, e := other.Commands.Plan(t.Context(), command.Request{Project: "test", Name: "push git", Message: "example"})
	mustOK(t, e)
	if !strings.Contains(strings.Join(append(ordinary.Blockers, ordinary.Skipped...), ","), "LINKED_WORKTREE") {
		t.Fatal(ordinary.Lines())
	}
	put(t, filepath.Join(dir, "тест файл"), "dirty")
	before := fingerprint(t, dir)
	held, e := lease.Acquire(dir)
	mustOK(t, e)
	if other, e := lease.Acquire(ticket.Job.Root); e == nil {
		other.Release()
		t.Fatal("common directory lease bypass")
	}
	held.Release()
	unbound, e := a.Commands.Plan(t.Context(), command.Request{Project: "test", Name: "workspace/ship", Repos: []string{"web"}})
	mustOK(t, e)
	if len(unbound.Blockers) == 0 {
		t.Fatal("release arguments outside campaign")
	}
	mustOK(t, a.Jobs.Launch(t.Context(), ticket, false))
	j, e := a.Jobs.Get(ticket.Job.ID)
	mustOK(t, e)
	if j.State != "succeeded" || j.Run == "" || fingerprint(t, dir) != before || len(a.Load().Find("test").Events) != 0 {
		t.Fatal(j)
	}
	mustOK(t, a.Jobs.Cleanup(t.Context(), j.ID))
	bin := t.TempDir()
	agent := filepath.Join(bin, "opencode")
	put(t, agent, "#!/bin/sh\ncat >/dev/null\n")
	mustOK(t, os.Chmod(agent, 0700))
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	now := time.Now().UTC()
	task := Task{Meta: Meta{Doc: Doc{ID: "testtask", Schema: 1, Kind: "task"}, Title: "Task", Created: now, Updated: now}, Project: "test", Status: "todo", Priority: "normal"}
	mustOK(t, a.Save(&task))
	p := a.Scan(t.Context(), "test").Find("test")
	draft := application.NewDraft(p, *p.Task(task.ID), a.Home)
	job, _, e := a.Jobs.ForTask(t.Context(), p, draft)
	mustOK(t, e)
	mustOK(t, a.Jobs.Setup(t.Context(), job))
	reviewed, e := a.Jobs.Review(t.Context(), job.ID, draft.Text)
	mustOK(t, e)
	mustOK(t, a.Jobs.Launch(t.Context(), reviewed, false))
	p = a.Load().Find("test")
	if len(p.Runs) != 1 || p.Runs[0].Task != task.ID || p.Runs[0].Status != "success" {
		t.Fatal(p.Runs)
	}
	mustOK(t, a.Jobs.Cleanup(t.Context(), job.ID))
}
func TestPlanBoundaries(t *testing.T) {
	ctx := t.Context()
	dir := repo(t, "web")
	base := commit(t, dir, "base")
	a := fixture(t, dir)
	c := a.Delivery
	q := application.Selection{Project: "test", Target: "production", Items: []string{"web/default"}}
	pending := filepath.Join(a.Home, ".phub-pending")
	put(t, pending, "sentinel")
	if _, e := c.Preview(ctx, q); e == nil {
		t.Fatal("pending recovery")
	}
	b, e := os.ReadFile(pending)
	mustOK(t, e)
	if string(b) != "sentinel" {
		t.Fatal("preview mutated recovery")
	}
	mustOK(t, os.Remove(pending))
	old, e := c.Preview(ctx, q)
	mustOK(t, e)
	sha := commit(t, dir, "new")
	if _, e = c.Freeze(ctx, q, old.Fingerprint); e == nil {
		t.Fatal("stale plan")
	}
	freeze := func() Campaign {
		plan, e := c.Preview(ctx, q)
		mustOK(t, e)
		plan, e = c.Freeze(ctx, q, plan.Fingerprint)
		mustOK(t, e)
		return plan
	}
	plan := freeze()
	item := plan.Items[0].ID
	mustOK(t, c.Decide(ctx, plan.ID, item, "skip", "deferred", ""))
	v, e := c.Show(plan.ID)
	mustOK(t, e)
	if v.Total != 1 || v.Skipped != 1 || v.Confirmed != 0 {
		t.Fatal(v)
	}
	q.Previous = plan.ID
	q.Artifact = "build"
	plan = freeze()
	item = plan.Items[0].ID
	o, e := c.Start(ctx, plan.ID, item)
	mustOK(t, e)
	q.Previous = plan.ID
	second := freeze()
	if _, e = c.Start(ctx, second.ID, second.Items[0].ID); e == nil {
		t.Fatal("duplicate stream reservation")
	}
	mustOK(t, c.Decide(ctx, second.ID, "", "cancel", "duplicate", ""))
	o.Source = "ci"
	o.Result = "success"
	o.Version = "2"
	o.Occurred = time.Now().UTC().Add(-time.Hour)
	o.Released = o.Occurred
	o.Evidence = "https://ci.invalid/run"
	o.SHA = base
	o.External = "wrong"
	o.Artifact = "build"
	wrong, e := c.Report(o)
	mustOK(t, e)
	if _, e = c.Confirm(ctx, plan.ID, wrong.ID, o.Released); e == nil {
		t.Fatal("wrong SHA")
	}
	o.SHA = sha
	o.Artifact = "wrong"
	o.External = "wrongartifact"
	o.Occurred = o.Occurred.Add(time.Minute)
	wrong, e = c.Report(o)
	mustOK(t, e)
	if _, e = c.Confirm(ctx, plan.ID, wrong.ID, o.Released); e == nil {
		t.Fatal("wrong artifact")
	}
	o.Artifact = "build"
	o.External = "actual"
	o.Occurred = o.Occurred.Add(time.Minute)
	correct, e := c.Report(o)
	mustOK(t, e)
	o.External = "late"
	o.Result = "failed"
	o.Occurred = o.Occurred.Add(-time.Hour)
	_, e = c.Report(o)
	mustOK(t, e)
	if _, e = c.Verify(ctx, plan.ID, correct.ID, "workspace/missing", nil); e == nil {
		t.Fatal("unavailable verifier")
	}
	if len(a.Load().Find("test").Events) != 0 {
		t.Fatal("assertion promoted")
	}
	_, e = c.Confirm(ctx, plan.ID, correct.ID, o.Released)
	mustOK(t, e)
	v, e = c.Show(plan.ID)
	mustOK(t, e)
	if v.Confirmed != 1 || v.Items[0].Report != correct.ID {
		t.Fatal(v)
	}
}
func TestComponentEvidence(t *testing.T) {
	dir := repo(t, "shared")
	a := fixture(t, dir)
	p := a.Load().Find("test")
	for _, name := range []string{"api", "web"} {
		mustOK(t, os.Mkdir(filepath.Join(dir, name), 0700))
		p.Repos[0].Components = append(p.Repos[0].Components, Component{ID: name, Include: []string{name + "/**", "common"}, Exclude: []string{"**/*.md"}, Targets: []Target{{ID: "production", Criterion: "deploy"}}})
	}
	mustOK(t, a.Save(p))
	put(t, filepath.Join(dir, "api", "x"), "move")
	put(t, filepath.Join(dir, "api", "obsolete"), "delete")
	base := commit(t, dir, "base")
	for _, name := range []string{"api", "web"} {
		args := append(recordArgs("web", "1", base, 1), "--component", name)
		id := run(t, a, 0, args...)
		if id != run(t, a, 0, args...) {
			t.Fatal("duplicate")
		}
	}
	if len(a.Load().Find("test").Events) != 2 {
		t.Fatal("stream collision")
	}
	put(t, filepath.Join(dir, "api", "notes.md"), "docs")
	git(t, dir, "mv", "api/x", "web/x")
	git(t, dir, "rm", "api/obsolete")
	put(t, filepath.Join(dir, "common"), "\x00binary")
	commit(t, dir, "next")
	put(t, filepath.Join(dir, "web", "draft"), "local")
	git(t, dir, "add", "web/draft")
	check := func(api, web int) {
		t.Helper()
		p := a.Scan(t.Context(), "test").Find("test")
		if len(p.Streams) != 2 || p.Streams[0].Files != api || p.Streams[1].Files != web || p.Streams[0].Staged != 1 {
			t.Fatal(p.Streams)
		}
		if api > 0 {
			binary, rename := false, false
			for _, f := range p.Streams[0].Paths {
				binary = binary || f.Binary && !f.Stats
				rename = rename || f.Old == "api/x" && f.Path == "web/x"
			}
			if !binary || !rename {
				t.Fatal(p.Streams[0].Paths)
			}
		} else if p.Streams[0].State != "equivalent" {
			t.Fatal(p.Streams)
		}
	}
	check(3, 2)
	git(t, dir, "restore", "--staged", "web/draft")
	git(t, dir, "revert", "--no-edit", "HEAD")
	git(t, dir, "add", "web/draft")
	check(0, 0)
}
func TestReleaseAttemptCorrelation(t *testing.T) {
	a, ticket, _ := managed(t, "exit 1")
	j := ticket.Job
	if a.Jobs.Launch(t.Context(), ticket, false) == nil {
		t.Fatal("unexpected success")
	}
	v, e := a.Delivery.Show(j.Campaign)
	mustOK(t, e)
	d := v.Find(j.Item)
	if d.Run == "" || a.Commands.Correlated(j.Project, j.Attempt) != d.Run || a.Jobs.Launch(t.Context(), ticket, false) == nil {
		t.Fatal(d)
	}
	if _, e = a.Delivery.Start(t.Context(), j.Campaign, j.Item); e == nil {
		t.Fatal("replay")
	}
	o := Observation{Campaign: j.Campaign, Item: j.Item, Attempt: j.Attempt, Source: "ci", External: "job", Result: "failed", Occurred: time.Now().UTC()}
	var wg sync.WaitGroup
	for range 3 {
		wg.Go(func() {
			if _, e := a.Delivery.Report(o); e != nil {
				t.Error(e)
			}
		})
	}
	wg.Wait()
	o.Result = "cancelled"
	if _, e = a.Delivery.Report(o); e == nil {
		t.Fatal("changed payload")
	}
	v, e = a.Delivery.Show(j.Campaign)
	mustOK(t, e)
	if len(v.Events) != 3 {
		t.Fatal(v.Events)
	}
}
func TestBackgroundWorkerReattach(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Linux worker")
	}
	exe := filepath.Join(t.TempDir(), "phub")
	if b, e := exec.Command("go", "build", "-o", exe, "../../cmd/phub").CombinedOutput(); e != nil {
		t.Fatal(e, string(b))
	}
	a, ticket, _ := managed(t, "echo output > keep\nsleep 25")
	a.Jobs.Executable = exe
	copied, e := json.Marshal(ticket)
	mustOK(t, e)
	if a.Jobs.Worker(t.Context(), bytes.NewReader(copied)) == nil {
		t.Fatal("ticket without grant executed")
	}
	mustOK(t, a.Jobs.Launch(t.Context(), ticket, true))
	a, _ = application.New(a.Home)
	id := ticket.Job.ID
	wait := func(state string) {
		t.Helper()
		for range 200 {
			j, e := a.Jobs.Get(id)
			mustOK(t, e)
			if j.State == state {
				if state != "running" {
					return
				}
				if _, e = os.Stat(filepath.Join(j.Root, "keep")); e == nil {
					return
				}
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatal(a.Jobs.List(""))
	}
	wait("running")
	if !strings.Contains(run(t, a, 0, "job", "list", "--project", "test", "--json"), id) {
		t.Fatal("job not listed")
	}
	if !strings.Contains(run(t, a, 0, "job", "show", "--job", id, "--json"), "running") {
		t.Fatal("worker missing")
	}
	if a.Jobs.Launch(t.Context(), ticket, true) == nil {
		t.Fatal("relaunch")
	}
	run(t, a, 1, "job", "cancel", "--job", id)
	approvedCLI(t, a, "job", "cancel", "--job", id)
	wait("cancelled")
	if a.Jobs.Cleanup(t.Context(), id) == nil {
		t.Fatal("dirty cleanup")
	}
}
