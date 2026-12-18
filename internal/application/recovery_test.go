package application

import (
	"context"
	"errors"
	. "github.com/procris/ProjectHub/internal/domain"
	"os"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestReleaseRecoveryAfterFactWrite(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	a, e := New(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	check := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	check(a.Init())
	git := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull)
		check(cmd.Run())
	}
	git("init", "-b", "main")
	git("-c", "user.name=test", "-c", "user.email=test@example.invalid", "commit", "--allow-empty", "-m", "base")
	now := time.Now().UTC()
	p := Project{Stage: "active", Repos: []Repo{{ID: "api", Title: "API", Path: dir, Ref: "refs/heads/main", Release: Policy{Enabled: true, Target: "production", Criterion: "deploy"}}}}
	p.Doc = Doc{Schema: 1, ID: "sample", Kind: "project"}
	p.Title = "Demo"
	p.Created = now
	p.Updated = now
	check(a.Save(&p))
	c := a.Delivery
	q := Selection{Project: p.ID, Target: "production", Items: []string{"api/default"}}
	plan, e := c.Preview(ctx, q)
	check(e)
	plan, e = c.Freeze(ctx, q, plan.Fingerprint)
	check(e)
	it := plan.Items[0]
	o, e := c.Start(ctx, plan.ID, it.ID)
	check(e)
	o.Result = "success"
	o.Version = "1"
	o.Source = "ci"
	o.External = "run"
	o.SHA = it.SHA
	o.Occurred = now
	o.Released = now
	o.Evidence = "https://ci.invalid/1"
	o, e = c.Report(o)
	check(e)
	crash := errors.New("simulated crash")
	c.afterFact = func() error { return crash }
	if _, e = c.Confirm(ctx, plan.ID, o.ID, now); e != crash {
		t.Fatal(e)
	}
	a, e = New(a.Home)
	check(e)
	for range 2 {
		check(a.Delivery.Reconcile(plan.ID))
	}
	v, e := a.Delivery.Show(plan.ID)
	check(e)
	if len(v.Events) != 4 || v.Confirmed != 1 || len(a.Load().Find(p.ID).Events) != 1 || len(a.Commands.History(p.ID)) != 0 {
		t.Fatal(v)
	}
	cat := a.Load()
	_, e = a.Record(ctx, cat.Find(p.ID), cat.Machine.Roots, Event{Doc: Doc{ID: "mistake", Kind: "release_void", Schema: 1}, ReleaseID: v.Items[0].Fact, Reason: "wrong observation"})
	check(e)
	v, e = a.Delivery.Show(plan.ID)
	check(e)
	if v.Confirmed != 0 || v.Items[0].State != "review" {
		t.Fatal(v)
	}
}
func TestAlertDedup(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	a, e := New(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	now := time.Date(2026, 1, 1, 23, 0, 0, 0, time.UTC)
	var calls atomic.Int32
	a.Desktop = func(_ context.Context, s string) error {
		if strings.Contains(s, "secret") {
			t.Error(s)
		}
		calls.Add(1)
		return nil
	}
	cat := Catalog{Projects: []*Project{{Reasons: []Reason{{Code: "RELEASE_PENDING", Message: "secret", Facts: map[string]any{"target": "production"}}}}}}
	send := func() {
		if e := a.Notify(t.Context(), cat, now); e != nil {
			t.Error(e)
		}
	}
	send()
	a.Config.Notifications = Alerts{Desktop: true, QuietStart: 22, QuietEnd: 7}
	send()
	now = now.Add(10 * time.Hour)
	a.Config.Notifications.SnoozeUntil = now.Add(time.Hour)
	send()
	if calls.Load() != 0 {
		t.Fatal("quiet")
	}
	now = now.Add(2 * time.Hour)
	var wg sync.WaitGroup
	for range 5 {
		wg.Go(send)
	}
	wg.Wait()
	send()
	if calls.Load() != 1 {
		t.Fatal(calls.Load())
	}
	a.Config.Notifications.RepeatHours = 1
	now = now.Add(2 * time.Hour)
	offline := errors.New("unsupported host")
	a.Desktop = func(context.Context, string) error { return offline }
	if e = a.Notify(t.Context(), cat, now); e != offline || len(cat.Projects[0].Reasons) != 1 {
		t.Fatal("missing fallback", e)
	}
	a.Desktop = func(context.Context, string) error { calls.Add(1); return nil }
	send()
	send()
	if calls.Load() != 2 {
		t.Fatal("repeat policy", calls.Load())
	}
}
func TestUnknownWorker(t *testing.T) {
	a, e := New(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	s := a.Jobs
	pid := os.Getpid()
	j := Job{State: "running", Machine: s.Machine, PID: pid, Heartbeat: s.Now(), Worker: "different-start-time"}
	if s.live(j).State != "unknown" {
		t.Fatal("PID reuse")
	}
	j.Worker = workerIdentity(pid)
	j.Heartbeat = s.Now().Add(-time.Minute)
	if s.live(j).State != "unknown" {
		t.Fatal("expired heartbeat")
	}
	j.PID = -1
	j.Heartbeat = s.Now()
	if s.live(j).State != "unknown" {
		t.Fatal("missing worker")
	}
}
