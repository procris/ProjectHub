package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/procris/ProjectHub/internal/application"
	. "github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/gitcli"
	"github.com/procris/ProjectHub/internal/storage/markdown"
	"go.yaml.in/yaml/v3"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestLinkScale(t *testing.T) {
	a, src, _ := linked(t)
	bases := []string{}
	for i := range 5 {
		bases = append(bases, commit(t, src, fmt.Sprint(i)))
	}
	put(t, filepath.Join(src, "ui", "button"), "new")
	commit(t, src, "tip")
	dir := filepath.Join(a.Home, "projects", "consumer", "links")
	mustOK(t, os.MkdirAll(dir, 0700))
	for i := range 100 {
		l := uiLink()
		l.Doc = markdown.Fresh("relationship")
		l.Generation = 1
		l.Created = time.Now().UTC()
		l.Updated = l.Created
		l.Active = true
		l.Initial = bases[i%5]
		l.Destination = fmt.Sprintf("lib/%d", i)
		b, e := yaml.Marshal(l)
		mustOK(t, e)
		put(t, filepath.Join(dir, l.ID+".md"), "---\n"+string(b)+"---\n")
	}
	var calls atomic.Int64
	ctx := gitcli.WithCounter(t.Context(), func() { calls.Add(1) })
	start := time.Now()
	c := a.Scan(ctx, "consumer")
	t.Logf("100 links: %s, %d git invocations, %d pairs", time.Since(start), calls.Load(), c.Comparisons)
	if c.Comparisons != 5 || len(c.Find("consumer").Reasons) != 100 || len(c.Diagnostics) != 0 {
		t.Fatal(len(c.Diagnostics))
	}
}
func TestLinkLegacyRead(t *testing.T) {
	src := repo(t, "legacy")
	tip := commit(t, src, "baseline")
	a := fixture(t, src)
	run(t, a, 0, recordArgs("web", "1", tip, 1)...)
	snapshot := func() string {
		files := map[string]string{}
		mustOK(t, filepath.WalkDir(a.Home, func(path string, d fs.DirEntry, e error) error {
			if e != nil {
				return e
			}
			if d.IsDir() {
				files[path] = ""
				return nil
			}
			b, e := os.ReadFile(path)
			files[path] = string(b)
			return e
		}))
		return Seal(files)
	}
	before := snapshot()
	c := a.Scan(t.Context(), "")
	p := c.Find("test")
	if len(c.Diagnostics) > 0 || len(c.Projects) != 1 || len(p.Events) != 1 || len(p.Uses)+len(p.UsedBy) > 0 || snapshot() != before {
		t.Fatal(c.Diagnostics)
	}
}
func TestLinkUnavailable(t *testing.T) {
	a, src, _ := linked(t)
	l := saveLink(t, a, uiLink())
	commit(t, src, "advance")
	ctx, cancel := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
	defer cancel()
	r, e := a.CompareLink(ctx, "consumer", l.ID, "reviewed")
	mustOK(t, e)
	if r.Problem != "INSPECTION_TIMEOUT" || !r.Stale {
		t.Fatal(r.Problem)
	}
	shallow := filepath.Join(t.TempDir(), "shallow")
	git(t, src, "clone", "--depth=1", "--no-local", src, shallow)
	p := a.Load().Find("test")
	p.Repos[0].Path = shallow
	mustOK(t, a.Save(p))
	if r = getLink(t, a, l.ID); r.Problem != "SHALLOW_HISTORY" || !r.Stale {
		t.Fatal(r.Problem)
	}
	unrelated := repo(t, "replacement")
	commit(t, unrelated, "replacement")
	p = a.Load().Find("test")
	p.Repos[0].Path = unrelated
	mustOK(t, a.Save(p))
	if r = getLink(t, a, l.ID); r.Problem != "BASE_UNAVAILABLE" || !r.Stale {
		t.Fatal(r.Problem)
	}
	run(t, a, 2, "check", "--project", "consumer", "--json")
	_, e = a.DecideLink(t.Context(), r, LinkFact{Action: "rebaseline", Rationale: "replacement verified"})
	mustOK(t, e)
	if getLink(t, a, l.ID).Code != "" {
		t.Fatal("rebaseline")
	}
}
func TestLinkModes(t *testing.T) {
	a, src, _ := linked(t)
	ctx := t.Context()
	for _, mode := range []string{"track", "snapshot", "reference"} {
		l := uiLink()
		l.Mode = mode
		l.Type = "custom"
		l.Custom = "role"
		l.Forward = "uses"
		l.Reverse = "used by"
		l.Body = "prose\n"
		saved := saveLink(t, a, l)
		for _, active := range []bool{false, true} {
			r := getLink(t, a, saved.ID)
			edit := r.Link
			edit.Active = active
			edit.Forward = "renamed"
			next, h, e := a.PreviewLink(ctx, edit, false)
			mustOK(t, e)
			mustOK(t, a.SaveLink(next, h))
			if row := getLink(t, a, saved.ID); row.Active != active || row.Body != l.Body || row.Generation != 1 {
				t.Fatal(mode)
			}
		}
	}
	old := *a.Load().Find("consumer").Uses[0]
	clone := old.Link
	clone.Consumer = "test"
	clone.Source = "consumer"
	clone.Hash = ""
	if a.SaveLink(clone, "") == nil {
		t.Fatal("duplicate id")
	}
	put(t, filepath.Join(src, "ui", "button"), "two")
	commit(t, src, "second")
	for _, r := range a.Load().Find("consumer").Uses {
		if r.Mode == "track" {
			before := getLink(t, a, r.ID)
			edit := r.Link
			edit.Include = []string{"auth"}
			edit.Initial = ""
			next, h, e := a.PreviewLink(ctx, edit, false)
			mustOK(t, e)
			mustOK(t, a.SaveLink(next, h))
			if _, e = a.DecideLink(ctx, before, LinkFact{Action: "skip", Rationale: "stale"}); e == nil {
				t.Fatal("generation")
			}
		}
	}
}
func TestLinkQuietRestart(t *testing.T) {
	a, src, _ := linked(t)
	l := uiLink()
	l.Choice = "pending"
	link := saveLink(t, a, l)
	ctx := t.Context()
	now := time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)
	a.Commands.Now = func() time.Time { return now }
	_, e := a.DecideLink(ctx, getLink(t, a, link.ID), LinkFact{Action: "snooze", Until: now.Add(4 * time.Hour)})
	mustOK(t, e)
	a, e = application.New(a.Home)
	mustOK(t, e)
	a.Commands.Now = func() time.Time { return now }
	commit(t, src, "irrelevant")
	if getLink(t, a, link.ID).State != "deferred" {
		t.Fatal("lost snooze")
	}
	put(t, filepath.Join(src, "ui", "button"), "new")
	commit(t, src, "new")
	c := a.Scan(ctx, "consumer")
	if len(c.Find("consumer").Reasons) != 1 {
		t.Fatal("wake")
	}
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	calls := 0
	a.Desktop = func(context.Context, string) error { calls++; return nil }
	a.Config.Notifications = Alerts{Desktop: true, QuietStart: 9, QuietEnd: 11, RepeatHours: 2}
	for i, want := range []int{0, 1, 1, 2} {
		mustOK(t, a.Notify(ctx, c, now.Add(time.Duration(i)*time.Hour)))
		if calls != want {
			t.Fatal(i, calls)
		}
	}
}
func TestLinkGraph(t *testing.T) {
	a, src, _ := linked(t)
	l := saveLink(t, a, uiLink())
	inverse := uiLink()
	inverse.Source = "consumer"
	inverse.Consumer = "test"
	saveLink(t, a, inverse)
	p := a.Load().Find("consumer")
	p.Doc = markdown.Fresh("project")
	p.ID = "third"
	mustOK(t, a.Save(p))
	inverse.Consumer = p.ID
	saveLink(t, a, inverse)
	put(t, filepath.Join(src, "ui", "button"), "new")
	commit(t, src, "new")
	c := a.Scan(t.Context(), "")
	if len(c.Find("consumer").Reasons) != 1 || len(c.Find("test").Reasons)+len(c.Find(p.ID).Reasons) != 0 {
		t.Fatal(c.Diagnostics)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	r, e := a.CompareLink(ctx, "consumer", l.ID, "reviewed")
	mustOK(t, e)
	if r.Complete || r.Problem != "INSPECTION_CANCELLED" {
		t.Fatal(r.Problem)
	}
	p = c.Find("test")
	p.Stage = "archived"
	mustOK(t, a.Save(p))
	if getLink(t, a, l.ID).Problem != "ARCHIVED_SOURCE" {
		t.Fatal("archive")
	}
}
func TestLinkNetEvidence(t *testing.T) {
	a, src, _ := linked(t)
	l := saveLink(t, a, uiLink())
	button := filepath.Join(src, "ui", "button")
	get := func() Relationship { return getLink(t, a, l.ID) }
	put(t, button, "dirty")
	put(t, filepath.Join(src, "ui", "extra"), "extra")
	if r := get(); r.Count != 0 || len(r.Dirty) != 2 {
		t.Fatal(r.Dirty)
	}
	git(t, src, "switch", "-c", "dev")
	if r := get(); r.Count != 0 || len(r.Dirty) != 0 {
		t.Fatal(r.Dirty)
	}
	mustOK(t, os.Remove(filepath.Join(src, "ui", "extra")))
	git(t, src, "switch", "main")
	commit(t, src, "dirty")
	put(t, button, "one\n")
	commit(t, src, "undo")
	if get().Count != 0 {
		t.Fatal("revert")
	}
	for _, name := range []string{"examples/demo", "deep/雪 odd name"} {
		path := filepath.Join(src, "ui", name)
		mustOK(t, os.MkdirAll(filepath.Dir(path), 0700))
		put(t, path, "data")
	}
	mustOK(t, os.Remove(button))
	tip := commit(t, src, "deleted")
	r := get()
	if r.Count != 2 || r.Changes[0].Kind != "deleted" || r.Changes[1].Path != "ui/deep/雪 odd name" {
		t.Fatal(r.Changes)
	}
	_, e := a.DecideLink(t.Context(), r, LinkFact{Action: "skip", Rationale: "not used"})
	mustOK(t, e)
	git(t, src, "switch", "-c", "fork", l.Initial)
	put(t, button, "fork")
	fork := commit(t, src, "fork")
	git(t, src, "branch", "-f", "main", fork)
	if r = get(); r.State != "diverged" {
		t.Fatal(r.State, r.Problem)
	}
	git(t, src, "branch", "-f", "main", l.Initial)
	if r = get(); r.State != "rewind" {
		t.Fatal(r.State)
	}
	git(t, src, "branch", "-f", "main", tip)
	git(t, src, "branch", "-D", "main")
	if get().Problem != "MISSING_REF" {
		t.Fatal("missing ref")
	}
}
func TestLinkReleaseEvidence(t *testing.T) {
	a, src, _ := linked(t)
	p := a.Load().Find("test")
	p.Repos[0].Release.Enabled = true
	mustOK(t, a.Save(p))
	l := uiLink()
	l.Watch = Watch{Kind: "release", Component: "default", Target: "production", Criterion: "deploy"}
	l.Choice = "pending"
	link := saveLink(t, a, l)
	get := func() Relationship { return getLink(t, a, link.ID) }
	if get().Code != "UPSTREAM_WAITING" {
		t.Fatal(get().Problem)
	}
	first := git(t, src, "rev-parse", "HEAD")
	at := time.Now().UTC().Add(-time.Hour)
	fact := func(target, sha, rollback string) Event {
		at = at.Add(time.Minute)
		v := Event{Doc: markdown.Fresh("release"), Project: "test", Repo: "web", Target: target, Criterion: "deploy", Version: "v1", SHA: sha, Recorded: at, Released: at, Source: "manual", Rollback: rollback}
		_, e := a.Append(v, a.Load().Find("test").Hash)
		mustOK(t, e)
		return v
	}
	fact("staging", first, "")
	if get().Observed != "" {
		t.Fatal("staging")
	}
	prod := fact("production", first, "")
	adopt := func() {
		_, e := a.DecideLink(t.Context(), get(), LinkFact{Action: "adopt", Rationale: "local evidence"})
		mustOK(t, e)
	}
	adopt()
	put(t, filepath.Join(src, "ui", "button"), "new")
	next := commit(t, src, "next")
	args := []string{"release", "plan", "--project", "test", "--target", "production", "--item", "web/default", "--json"}
	var plan Campaign
	mustOK(t, json.Unmarshal([]byte(run(t, a, 0, args...)), &plan))
	mustOK(t, json.Unmarshal([]byte(approvedCLI(t, a, append(args, "--save", "--fingerprint", plan.Fingerprint)...)), &plan))
	for i, outcome := range []string{"failed", "success"} {
		o, e := a.Delivery.Start(t.Context(), plan.ID, plan.Items[0].ID)
		mustOK(t, e)
		if get().Observed != first {
			t.Fatal("attempt changed watch")
		}
		o.Source = "fixture"
		o.External = fmt.Sprintf("event%d", i)
		o.Result = outcome
		o.Occurred = time.Now().UTC()
		o.Released = o.Occurred
		o.SHA = next
		o.Version = "v2"
		o.Evidence = "https://ci.invalid/build"
		_, e = a.Delivery.Report(o)
		mustOK(t, e)
		if outcome == "failed" {
			mustOK(t, a.Delivery.Decide(t.Context(), plan.ID, o.Item, "reconciled", "no external effect", ""))
		}
		if get().Observed != first {
			t.Fatal("report changed watch")
		}
	}
	if get().Observed != first {
		t.Fatal("unconfirmed")
	}
	second := fact("production", next, "")
	adopt()
	rollback := fact("production", first, second.ID)
	if r := get(); r.State != "rewind" || r.Release != rollback.ID {
		t.Fatal(r.State, r.Release)
	}
	adopt()
	for _, v := range []Event{rollback, second, prod} {
		void := Event{Doc: markdown.Fresh("release_void"), Project: "test", ReleaseID: v.ID, Reason: "correction", Recorded: time.Now().UTC()}
		_, e := a.Append(void, a.Load().Find("test").Hash)
		mustOK(t, e)
		if r := get(); r.Code != "UPSTREAM_RELEASE_INVALIDATED" || r.AppliedRelease != rollback.ID {
			t.Fatal(r.State, r.Code, r.Problem)
		}
	}
	if r := get(); r.Complete || r.Observed != "" || !strings.Contains(r.Problem, "FIRST_RELEASE") {
		t.Fatal(r.Problem)
	}
}
