package markdown

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	. "github.com/procris/ProjectHub/internal/domain"
)

func TestWorkspaceTaskLifecycle(t *testing.T) {
	s := Store{Home: filepath.Join(t.TempDir(), "fresh"), Machine: "test"}
	now := time.Now().UTC()
	v := WorkspaceTask{Meta: Meta{Doc: Fresh("workspace_task"), Title: "Upgrade"}, Status: "todo", Priority: "normal", Due: now.Add(-time.Hour), Remind: now.Add(-2 * time.Hour)}
	save := func() {
		t.Helper()
		if err := s.SaveWorkspaceTask(&v); err != nil {
			t.Fatal(err)
		}
	}
	save()
	s = Store{Home: s.Home, Machine: "restart"}
	reload := func() {
		t.Helper()
		all, err := s.WorkspaceTasks()
		if err != nil || len(all) != 1 || all[0].ID != v.ID || all[0].Hash != v.Hash {
			t.Fatalf("restart: %+v %v", all, err)
		}
		v = all[0]
	}
	reload()
	if c := s.Load(); c.Missing || len(c.Projects)+len(c.Inbox)+len(c.Diagnostics) != 0 {
		t.Fatal(c.Diagnostics)
	}
	stale := v
	v.Body = "## Acceptance Criteria\n- [x] Build\n"
	save()
	if s.SaveWorkspaceTask(&stale) == nil {
		t.Fatal("stale edit accepted")
	}
	v.Status = "doing"
	save()
	v.Acknowledge(false, now.Add(time.Hour))
	save()
	if a := s.WorkspaceAlerts(); len(a) != 1 || a[0].Task != v.ID || a[0].Project != "" || a[0].Code != "DUE" {
		t.Fatal(a)
	}
	v.Acknowledge(true, time.Time{})
	save()
	if a := s.WorkspaceAlerts(); len(a) != 1 || a[0].Code != "UPCOMING" {
		t.Fatal(a)
	}
	v.Status = "done"
	save()
	if len(s.WorkspaceAlerts()) != 0 {
		t.Fatal("completed alert")
	}
	v.Status = "todo"
	save()
	reload()
	if v.Body != "## Acceptance Criteria\n- [x] Build\n" || v.Snooze.IsZero() || !v.DueDismissed.Equal(v.Due) {
		t.Fatal(v)
	}
	v.Due, v.Remind = time.Time{}, time.Time{}
	save()
	reload()
	if !v.DueDismissed.IsZero() || !v.Snooze.IsZero() || len(s.WorkspaceAlerts()) != 0 {
		t.Fatal("cleared schedule restored")
	}
	h, err := s.WorkspaceHistory(v.ID)
	if err != nil || len(h) != 8 || h[1].From != "done" || h[1].To != "todo" || h[7].Actor != "test" {
		t.Fatalf("history: %+v %v", h, err)
	}
	for _, path := range []string{workspaceTaskPath(v.ID), workspaceChangePath(h[0])} {
		data, err := os.ReadFile(filepath.Join(s.Home, path))
		op := mutation{Path: path, Data: string(data)}
		if err != nil || !op.valid() {
			t.Fatalf("recovery rejected %s: %v", path, err)
		}
		op.Path = "inbox/" + v.ID + ".md"
		if op.valid() {
			t.Fatal("wrong recovery path")
		}
	}
}

func TestWorkspaceTaskLinksAndInbox(t *testing.T) {
	s := Store{Home: t.TempDir(), Machine: "test"}
	if err := s.Init(); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	p := Project{Meta: Meta{Doc: Fresh("project"), Title: "Library", Created: now, Updated: now}, Stage: "active"}
	idea := Idea{Meta: Meta{Doc: Fresh("idea"), Title: "Upgrade", Created: now, Updated: now}, State: "active"}
	for _, doc := range []any{&p, &idea} {
		if err := s.Save(doc); err != nil {
			t.Fatal(err)
		}
	}
	v := WorkspaceTask{Meta: Meta{Doc: Fresh("workspace_task"), Title: idea.Title}, Links: []string{p.ID}, Status: "review", Priority: "high"}
	if err := s.SaveWorkspaceTask(&v); err != nil {
		t.Fatal(err)
	}
	p = *s.Load().Find(p.ID)
	p.Stage = "archived"
	if err := s.Save(&p); err != nil {
		t.Fatal(err)
	}
	v.Status = "archived"
	if err := s.SaveWorkspaceTask(&v); err != nil {
		t.Fatal(err)
	}
	c := s.Load()
	if len(c.Inbox) != 1 || c.Inbox[0].State != "active" || len(c.Find(p.ID).Tasks) != 0 {
		t.Fatal("link changed ownership")
	}
	all, err := s.WorkspaceTasks()
	if err != nil || len(all) != 1 || !slices.Equal(all[0].Links, []string{p.ID}) || all[0].ArchivedFrom != "review" {
		t.Fatal(all, err)
	}
	if err := os.Remove(filepath.Join(s.Home, "projects", p.ID, "project.md")); err != nil {
		t.Fatal(err)
	}
	v.Status = v.ArchivedFrom
	if err := s.SaveWorkspaceTask(&v); err != nil {
		t.Fatal(err)
	}
	if len(v.Links) != 1 || v.Status != "review" {
		t.Fatal(v)
	}
	v.Links = nil
	if err := s.SaveWorkspaceTask(&v); err != nil {
		t.Fatal(err)
	}
	all, err = s.WorkspaceTasks()
	if err != nil || len(all) != 1 || len(all[0].Links) != 0 {
		t.Fatal(all, err)
	}
}
