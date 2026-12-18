package cli

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/procris/ProjectHub/internal/application"
	. "github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/storage/markdown"
)

func batchFixture(t *testing.T, action string) (application.App, markdown.Store, Batch) {
	t.Helper()
	a := fixture(t, t.TempDir())
	p := a.Load().Find("test")
	p.Doc = markdown.Fresh("project")
	p.ID, p.Title, p.Repos[0].Path = "alpha", "Private project", t.TempDir()
	mustOK(t, a.Save(p))
	b := Batch{Doc: markdown.Fresh("batch"), Action: action, Created: time.Now().UTC(), Title: "Private title", Priority: "normal"}
	b.Body = "Private body"
	b.Source, b.Revision = b.ID, Seal(b.Title)
	c := a.Load()
	for _, id := range []string{"test", "alpha"} {
		target := BatchTarget{Project: id, ProjectHash: c.Find(id).Hash, Repo: "web", Plan: Seal(b.Title)}
		target.Child = b.Child(target).ID
		b.Targets = append(b.Targets, target)
	}
	b.Fingerprint = b.Seal()
	mustOK(t, Validate(b.Doc, &b))
	return a, markdown.Store{Home: a.Home}, b
}

func batchView(t *testing.T, s markdown.Store, id string) BatchView {
	t.Helper()
	v, err := s.Batch(id)
	mustOK(t, err)
	return v
}

func TestBatchDistributionAndReplay(t *testing.T) {
	a, s, b := batchFixture(t, "tasks")
	mustOK(t, s.PublishBatch(b))
	mustOK(t, s.PublishBatch(b))
	changed := b
	changed.Body = "Different body"
	changed.Fingerprint = changed.Seal()
	if s.PublishBatch(changed) == nil {
		t.Fatal("accepted different content under the same batch ID")
	}
	c := a.Load()
	for _, target := range b.Targets {
		tasks := c.Find(target.Project).Tasks
		if len(tasks) != 1 {
			t.Fatalf("%s: got %d tasks", target.Project, len(tasks))
		}
		task := tasks[0]
		if task.ID != target.Child || task.Project != target.Project || task.Batch != b.ID ||
			task.Title != b.Title || task.Body != b.Body || task.Status != "todo" ||
			len(task.Repositories) != 1 || task.Repositories[0] != target.Repo {
			t.Fatalf("incorrect child for %s: %+v", target.Project, task)
		}
	}
	v := batchView(t, s, b.ID)
	if v.Next() != -1 || !maps.Equal(v.Counts, map[string]int{"succeeded": 2}) {
		t.Fatal(v.Items, v.Counts)
	}
}

func TestBatchProjectDrift(t *testing.T) {
	a, s, b := batchFixture(t, "tasks")
	p := a.Load().Find("alpha")
	p.Title = "Changed after review"
	mustOK(t, a.Save(p))
	if s.PublishBatch(b) == nil {
		t.Fatal("accepted stale project hash")
	}
	views, err := s.Batches()
	mustOK(t, err)
	c := a.Load()
	if len(views) != 0 || len(c.Find("test").Tasks) != 0 || len(c.Find("alpha").Tasks) != 0 {
		t.Fatal("partial publication after drift")
	}
}

func TestBatchPendingRecovery(t *testing.T) {
	a, s, b := batchFixture(t, "tasks")
	mustOK(t, s.PublishBatch(b))
	paths := []string{"batches/" + b.ID + "/batch.md"}
	for _, target := range b.Targets {
		paths = append(paths, "projects/"+target.Project+"/tasks/"+target.Child+".md")
	}
	// Recreate an interruption just before the last child was written.
	type mutation struct{ Path, Before, Data string }
	var ops []mutation
	for _, path := range paths {
		data, err := os.ReadFile(filepath.Join(a.Home, path))
		mustOK(t, err)
		ops = append(ops, mutation{Path: path, Data: string(data)})
	}
	last := ops[len(ops)-1]
	child := filepath.Join(a.Home, last.Path)
	mustOK(t, os.Remove(child))
	pending := filepath.Join(a.Home, ".phub-pending")
	data, err := json.Marshal(ops)
	mustOK(t, err)
	mustOK(t, os.WriteFile(pending, data, 0600))
	mustOK(t, s.Recover())
	got, err := os.ReadFile(child)
	mustOK(t, err)
	if string(got) != last.Data {
		t.Fatal("recovered child differs from staged data")
	}
	if _, err := os.Stat(pending); !os.IsNotExist(err) {
		t.Fatalf("pending marker after recovery: %v", err)
	}
	mustOK(t, s.PublishBatch(b))
}

func TestBatchConcurrentAdvanceCAS(t *testing.T) {
	_, s, b := batchFixture(t, "agent")
	mustOK(t, s.PublishBatch(b))
	v := batchView(t, s, b.ID)
	start, results := make(chan struct{}), make(chan error, 2)
	for _, runID := range []string{"run-a", "run-b"} {
		go func() {
			<-start
			results <- s.AdvanceBatch(v, "running", runID, "")
		}()
	}
	close(start)
	first, second := <-results, <-results
	if (first == nil) == (second == nil) {
		t.Fatalf("want one winner, got %v and %v", first, second)
	}
	current := batchView(t, s, b.ID)
	if len(current.Events) != 1 || current.Items[0].State != "running" || current.Items[1].State != "ready" {
		t.Fatal(current.Items)
	}
	if s.AdvanceBatch(v, "succeeded", current.Items[0].Run, "") == nil {
		t.Fatal("stale cursor completed the winning run")
	}
}

func TestBatchCursorOrderAndJSONPrivacy(t *testing.T) {
	a, s, b := batchFixture(t, "agent")
	mustOK(t, s.PublishBatch(b))
	v := batchView(t, s, b.ID)
	if v.Next() != 0 || v.Cursor() != b.Fingerprint {
		t.Fatal("wrong initial cursor")
	}
	advance := func(state, reason string, next int) {
		t.Helper()
		prev := v.Cursor()
		mustOK(t, s.AdvanceBatch(v, state, "run-a", reason))
		v = batchView(t, s, b.ID)
		e := v.Events[len(v.Events)-1]
		if e.Previous != prev || e.Project != "test" || e.Sequence != len(v.Events) || v.Next() != next {
			t.Fatal(e, v.Items)
		}
	}
	advance("running", "", 0)
	advance("failed", "Private history", 0)
	advance("running", "", 0)
	advance("succeeded", "", 1)
	if v.Items[0].Attempt != 2 || s.AdvanceBatch(v, "skipped", "", "") == nil {
		t.Fatal("incorrect retry count or accepted skip without reason")
	}
	mustOK(t, s.AdvanceBatch(v, "skipped", "", "deferred"))
	show := run(t, a, 0, "batch", "show", b.ID, "--json")
	list := run(t, a, 0, "batch", "list", "--json")
	for _, private := range []string{"Private", a.Home, b.Fingerprint, b.Revision, b.Targets[0].ProjectHash} {
		if strings.Contains(show, private) || strings.Contains(list, private) {
			t.Fatal("private batch data in JSON")
		}
	}
	var result struct {
		Schema  int         `json:"schema"`
		Batches []BatchView `json:"batches"`
	}
	mustOK(t, json.Unmarshal([]byte(list), &result))
	if result.Schema != 1 || len(result.Batches) != 1 {
		t.Fatal("invalid batch list")
	}
	var shown BatchView
	mustOK(t, json.Unmarshal([]byte(show), &shown))
	for _, got := range []BatchView{shown, result.Batches[0]} {
		if got.Schema != 1 || got.ID != b.ID || len(got.Items) != 2 || got.Next() != -1 ||
			!maps.Equal(got.Counts, map[string]int{"succeeded": 1, "skipped": 1}) {
			t.Fatal(got.ID, got.Items, got.Counts)
		}
		for i, item := range got.Items {
			if item.Project != b.Targets[i].Project || item.Child != b.Targets[i].Child || item.Status != "todo" {
				t.Fatal(item)
			}
		}
	}
}
