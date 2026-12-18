package cli

import (
	"context"
	"encoding/json"
	"github.com/procris/ProjectHub/internal/application"
	. "github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/storage/markdown"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

func linked(t *testing.T) (application.App, string, string) {
	t.Helper()
	source, target := repo(t, "source"), repo(t, "target")
	mustOK(t, os.Mkdir(filepath.Join(source, "ui"), 0700))
	put(t, filepath.Join(source, "ui", "button"), "one\n")
	put(t, filepath.Join(source, "auth"), "one")
	commit(t, source, "base")
	commit(t, target, "local")
	a := fixture(t, source)
	p := a.Load().Find("test")
	p.Repos[0].Release.Enabled = false
	mustOK(t, a.Save(p))
	p.Doc = markdown.Fresh("project")
	p.ID = "consumer"
	p.Title = "Site"
	p.Repos[0].Path = target
	mustOK(t, a.Save(p))
	return a, source, target
}
func uiLink() Link {
	return Link{Consumer: "consumer", Source: "test", Repo: "web", DestinationRepo: "web", Destination: "import", Type: "design_system", Mode: "track", Watch: Watch{Kind: "branch", Ref: "refs/heads/main"}, Include: []string{"ui/**"}, Exclude: []string{"ui/examples/**"}, Choice: "reviewed"}
}
func saveLink(t *testing.T, a application.App, l Link) Link {
	t.Helper()
	l, head, e := a.PreviewLink(t.Context(), l, false)
	mustOK(t, e)
	mustOK(t, a.SaveLink(l, head))
	return l
}
func getLink(t *testing.T, a application.App, id string) Relationship {
	t.Helper()
	r, e := a.CompareLink(t.Context(), "consumer", id, "reviewed")
	mustOK(t, e)
	return r
}
func TestScopedRelationships(t *testing.T) {
	a, src, _ := linked(t)
	ctx := t.Context()
	l := saveLink(t, a, uiLink())
	if len(a.Scan(ctx, "consumer").Find("consumer").Reasons) != 0 {
		t.Fatal("baseline")
	}
	put(t, filepath.Join(src, "README.md"), "unrelated")
	git(t, src, "add", "README.md")
	git(t, src, "commit", "-m", "README only")
	if r := getLink(t, a, l.ID); r.Count != 0 || r.Reviewed != l.Initial {
		t.Fatal(r)
	}
	put(t, filepath.Join(src, "ui", "button"), "two")
	put(t, filepath.Join(src, "README.md"), "changed with UI")
	tip := commit(t, src, "button")
	full, only := a.Scan(ctx, ""), a.Scan(ctx, "consumer")
	if len(only.Projects) != 1 || len(full.Find("test").Reasons) != 0 || len(only.Projects[0].Reasons) != 1 || full.Find("consumer").Uses[0].Observation != only.Projects[0].Uses[0].Observation {
		t.Fatal(only.Diagnostics, only.Projects[0].Reasons)
	}
	r := getLink(t, a, l.ID)
	if r.Count != 1 || r.Observed != tip || r.Applied != "" {
		t.Fatal(r)
	}
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			_, e := a.DecideLink(ctx, r, LinkFact{Action: "task"})
			if e != nil {
				t.Error(e)
			}
		})
		wg.Go(func() { a.Scan(ctx, "consumer") })
	}
	wg.Wait()
	a, _ = application.New(a.Home)
	p := a.Load().Find("consumer")
	if len(p.Tasks) != 1 {
		t.Fatal(p.Tasks)
	}
	task := p.Tasks[0]
	task.Status = "done"
	task.Updated = time.Now().UTC()
	mustOK(t, a.Save(&task))
	r = getLink(t, a, l.ID)
	if r.TaskStatus != "done" || r.Code != "UPSTREAM_CHANGED" {
		t.Fatal(r)
	}
	if _, e := a.DecideLink(ctx, r, LinkFact{Action: "skip"}); e == nil {
		t.Fatal("blank skip")
	}
	put(t, filepath.Join(src, "ui", "button"), "three")
	third := commit(t, src, "third")
	f := LinkFact{Doc: markdown.Fresh("link_event"), Action: "skip", Rationale: "local override"}
	_, e := a.DecideLink(ctx, r, f)
	mustOK(t, e)
	_, e = a.DecideLink(ctx, r, f)
	mustOK(t, e)
	f.Rationale = "changed"
	if _, e = a.DecideLink(ctx, r, f); e == nil {
		t.Fatal("operation conflict")
	}
	if _, e = a.DecideLink(ctx, r, LinkFact{Action: "adopt", Rationale: "stale"}); e == nil {
		t.Fatal("stale")
	}
	r = getLink(t, a, l.ID)
	if r.Reviewed != tip || r.Observed != third || r.Count != 1 {
		t.Fatal(r)
	}
	_, e = a.DecideLink(ctx, r, LinkFact{Action: "snooze", Until: time.Now().Add(time.Hour)})
	mustOK(t, e)
	commit(t, src, "unrelated")
	if getLink(t, a, l.ID).State != "deferred" {
		t.Fatal("snooze lost")
	}
	git(t, src, "mv", "ui/button", "elsewhere")
	commit(t, src, "move")
	r = getLink(t, a, l.ID)
	if r.State != "changed" || r.Count != 1 || r.Changes[0].Kind != "deleted" {
		t.Fatal(r)
	}
}
func TestIndependentCursors(t *testing.T) {
	a, src, _ := linked(t)
	ctx := t.Context()
	l := uiLink()
	l.Choice = "applied"
	l.Body = "already used"
	l.Type = "stack"
	first := saveLink(t, a, l)
	l.Type = "authentication"
	l.Include = []string{"auth"}
	second := saveLink(t, a, l)
	put(t, filepath.Join(src, "ui", "button"), "two")
	put(t, filepath.Join(src, "auth"), "two")
	tip := commit(t, src, "both")
	c := a.Scan(ctx, "")
	if c.Comparisons != 1 || len(c.Find("test").UsedBy) != 2 || len(c.Find("consumer").Reasons) != 2 {
		t.Fatal(c.Comparisons, c.Diagnostics)
	}
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	calls := 0
	a.Config.Notifications.Desktop = true
	a.Desktop = func(context.Context, string) error { calls++; return nil }
	mustOK(t, a.Notify(ctx, c, time.Now()))
	mustOK(t, a.Notify(ctx, c, time.Now()))
	if calls != 2 {
		t.Fatal(calls)
	}
	_, e := a.DecideLink(ctx, *c.Find("consumer").Relationship(first.ID), LinkFact{Action: "skip", Rationale: "local stack"})
	mustOK(t, e)
	_, e = a.DecideLink(ctx, *c.Find("consumer").Relationship(second.ID), LinkFact{Action: "adopt", Rationale: "verified"})
	mustOK(t, e)
	r, e := a.CompareLink(ctx, "consumer", first.ID, "applied")
	mustOK(t, e)
	if r.Reviewed != tip || r.Applied != first.Initial || r.Count != 1 || getLink(t, a, second.ID).Applied != tip {
		t.Fatal(r)
	}
	p := a.Load().Find("test")
	p.Title = "Renamed"
	p.Repos[0].Path = "root://code"
	mustOK(t, a.Save(p))
	m := a.Load().Machine
	m.Roots["code"] = src
	mustOK(t, a.Save(&m))
	if c = a.Scan(ctx, ""); len(c.Find("test").UsedBy) != 2 || len(c.Find("consumer").Reasons) != 0 {
		t.Fatal(c.Diagnostics)
	}
}
func TestResourceAndSnapshot(t *testing.T) {
	a, src, _ := linked(t)
	p := a.Load().Find("test")
	file := filepath.Join(src, "auth")
	p.Resources = []Resource{{ID: "note", Title: "Note", Type: "file", Path: file}, {ID: "site", Title: "URL", Type: "url", URL: "https://example.invalid"}, {ID: "dir", Title: "Directory", Type: "directory", Path: src}}
	mustOK(t, a.Save(p))
	l := uiLink()
	l.Repo = ""
	l.Resource = "note"
	l.Watch = Watch{Kind: "resource"}
	l.Include = nil
	note := saveLink(t, a, l)
	info, e := os.Stat(file)
	mustOK(t, e)
	put(t, file, "two")
	mustOK(t, os.Chtimes(file, info.ModTime(), info.ModTime()))
	if r := getLink(t, a, note.ID); r.Count != 1 || r.Changes[0].Kind != "digest" {
		t.Fatal(r)
	}
	for _, id := range []string{"site", "dir"} {
		l.Resource = id
		if _, _, e := a.PreviewLink(t.Context(), l, false); e == nil {
			t.Fatal(id)
		}
	}
	if runtime.GOOS != "windows" {
		mustOK(t, os.Remove(file))
		mustOK(t, os.Symlink(filepath.Join(src, "ui", "button"), file))
		if getLink(t, a, note.ID).Complete {
			t.Fatal("symlink")
		}
	}
	l = uiLink()
	l.Mode = "snapshot"
	pin := saveLink(t, a, l)
	put(t, filepath.Join(src, "ui", "button"), "changed")
	commit(t, src, "next")
	if getLink(t, a, pin.ID).Observed != pin.Initial {
		t.Fatal("pin moved")
	}
	r, e := a.CompareLink(t.Context(), "consumer", pin.ID, "current")
	mustOK(t, e)
	if r.Count != 1 {
		t.Fatal(r)
	}
}
func TestRelationshipCLI(t *testing.T) {
	a, _, _ := linked(t)
	l := uiLink()
	l.Choice = "pending"
	link := saveLink(t, a, l)
	if !strings.Contains(run(t, a, 0, "--help"), "ProjectHub v0.5.0") {
		t.Fatal("version")
	}
	if !strings.Contains(run(t, a, 0, "relationship", "list", "--project", "consumer"), link.ID) {
		t.Fatal("default direction")
	}
	out := run(t, a, 0, "relationship", "diff", "--project", "consumer", "--link", link.ID, "--since", "applied", "--json")
	if !strings.Contains(out, `"basis":"applied"`) {
		t.Fatal("basis")
	}
	if out = run(t, a, 2, "relationship", "show", "--project", "consumer", "--link", link.ID, "--since", "applied"); out != "" {
		t.Fatal("stdout on error")
	}
	for _, op := range []string{"show", "diff"} {
		out := run(t, a, 0, "relationship", op, "--project", "consumer", "--link", link.ID, "--json")
		var row map[string]any
		mustOK(t, json.Unmarshal([]byte(out), &row))
		if row["link_id"] != link.ID || row["matched_count"] != float64(1) || row["applied_revision"] != nil {
			t.Fatal(row)
		}
	}
	if !strings.Contains(run(t, a, 0, "relationship", "list", "--project", "test", "--direction", "incoming", "--json"), link.ID) {
		t.Fatal("reverse")
	}
	run(t, a, 2, "relationship", "list", "--project", "test", "--direction", "invalid")
	run(t, a, 2, "relationship", "diff", "--project", "consumer", "--link", "missing")
	if !strings.Contains(run(t, a, 1, "check", "--project", "consumer", "--json"), "UPSTREAM_CHANGED") {
		t.Fatal("missing reason")
	}
}
