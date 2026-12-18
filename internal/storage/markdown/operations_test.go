package markdown

import (
	. "github.com/procris/ProjectHub/internal/domain"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestConversionRecovery(t *testing.T) {
	s := legacy(t)
	at := time.Unix(123456, 0).UTC()
	v := Idea{Meta: Meta{Doc: Fresh("idea"), Title: "Capture", Created: at, Updated: at}, State: "active"}
	if err := s.Save(&v); err != nil {
		t.Fatal(err)
	}
	c := s.Load()
	v = c.Inbox[0]
	var dest Destination
	if err := s.locked(func(root *os.Root) error {
		b, err := conversion(root, c, v, "p", "todo", at, &dest)
		if err != nil {
			return err
		}
		if err = b.stage(root); err != nil {
			return err
		}
		return b[0].apply(root)
	}); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if got, err := s.Convert(v, "p", "todo", at); err != nil || got != dest {
			t.Fatal(got, err)
		}
	}
	if len(s.Load().Find("p").Tasks) != 1 {
		t.Fatal("duplicate")
	}
	if err := os.Remove(filepath.Join(s.Home, "projects", "p", "tasks", dest.Task+".md")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Convert(v, "p", "todo", at); err == nil {
		t.Fatal("recreated")
	}
}
func TestRecoverTransition(t *testing.T) {
	s := legacy(t)
	at := time.Unix(123456, 0).UTC()
	for _, name := range []string{"a", "b", "c"} {
		task := Task{Project: "p", Priority: "normal", Status: "todo", Meta: Meta{Doc: Fresh("task"), Title: name, Created: at, Updated: at}}
		if err := s.Save(&task); err != nil {
			t.Fatal(err)
		}
	}
	a := s.Load().Find("p").Filter("todo")
	if err := s.Reorder(a[1], -1); err != nil {
		t.Fatal(err)
	}
	p := s.Load().Find("p")
	if p.Filter("todo")[0].Title != "b" || len(p.Changes) != 0 {
		t.Fatal(p)
	}
	if s.Save(&a[1]) == nil {
		t.Fatal("stale write")
	}
	task := a[0]
	task.Status = "doing"
	ev := Change{Doc: Fresh("transition"), Project: "p", Task: task.ID, From: "todo", To: "doing", Actor: "test", Recorded: at}
	err := s.locked(func(root *os.Root) error {
		var b batch
		if err := b.prepare(root, "projects/p/tasks/"+task.ID+".md", task.Doc, &task); err != nil {
			return err
		}
		if err := b.prepare(root, "projects/p/events/"+ev.ID+".md", ev.Doc, &ev); err != nil {
			return err
		}
		if err := b.stage(root); err != nil {
			return err
		}
		return b[0].apply(root)
	})
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := s.Recover(); err != nil {
			t.Fatal(err)
		}
	}
	p = s.Load().Find("p")
	if len(p.Changes) != 1 || p.Changes[0].ID != ev.ID || len(p.Filter("doing")) != 1 {
		t.Fatal(p)
	}
}
func TestPendingExternalConflict(t *testing.T) {
	s := legacy(t)
	at := time.Unix(123456, 0).UTC()
	v := Idea{Meta: Meta{Doc: Fresh("idea"), Title: "Capture", Created: at, Updated: at}, State: "active"}
	if err := s.Save(&v); err != nil {
		t.Fatal(err)
	}
	c := s.Load()
	var dest Destination
	if err := s.locked(func(root *os.Root) error {
		b, err := conversion(root, c, c.Inbox[0], "p", "todo", at, &dest)
		if err != nil {
			return err
		}
		if err = b.stage(root); err != nil {
			return err
		}
		return b[0].apply(root)
	}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(s.Home, "inbox", v.ID+".md")
	if err := os.WriteFile(path, []byte("external edit"), 0600); err != nil {
		t.Fatal(err)
	}
	if s.Recover() == nil {
		t.Fatal("missing recovery diagnostic")
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != "external edit" {
		t.Fatal("external edit lost")
	}
}
