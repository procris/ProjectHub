package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/procris/ProjectHub/internal/application"
	. "github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/storage/markdown"
)

func TestResumeReopensFromDisk(t *testing.T) {
	app, err := application.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err = app.Init(); err != nil {
		t.Fatal(err)
	}
	p := &Project{Stage: "active", Next: "first"}
	p.Doc = markdown.Fresh("project")
	p.Title = "Resume fixture"
	p.Created = time.Now().UTC()
	p.Updated = p.Created
	if err = app.Save(p); err != nil {
		t.Fatal(err)
	}
	m := New(app.Load())
	m.W, m.H = 120, 36
	m.app = app
	m.query = "fixture"
	for _, text := range []string{"first", "second"} {
		if text == "second" {
			current := app.Load().Find(p.ID)
			current.Next = text
			if err = app.Save(current); err != nil {
				t.Fatal(err)
			}
		}
		cmd := m.input("u", nil)
		if cmd == nil {
			t.Fatal("missing catalog shortcut")
		}
		m.Update(cmd())
		if m.modal == nil || !strings.Contains(strings.Join(m.modal.lines, " "), text) {
			t.Fatalf("expected %s: %+v", text, m.modal)
		}
		m.input("esc", nil)
		if m.query != "fixture" || m.modal != nil || m.project != "" {
			t.Fatal("catalog not restored")
		}
	}
}

func TestResumeLinks(t *testing.T) {
	now := time.Date(2026, 1, 20, 12, 0, 0, 0, time.UTC)
	p := &Project{Stage: "active", Next: "manual next",
		Tasks:     []Task{{Meta: Meta{Doc: Doc{ID: "task-id"}, Title: "task title"}, Status: "doing"}},
		Decisions: []Decision{{Doc: Doc{ID: "decision-id"}, Title: "decision title", Outcome: "decision outcome", Recorded: now}},
		Commands:  []CommandSummary{{ID: "command-id", State: "uncertain"}},
		Campaigns: []CampaignView{{Plan: Campaign{Doc: Doc{ID: "plan-id"}}, Total: 2, Confirmed: 1, Items: []Delivery{{ReleaseItem: ReleaseItem{ID: "item-id"}, State: "review"}}}},
		Uses:      []*Relationship{{Link: Link{Doc: Doc{ID: "link-id"}, Active: true, Mode: "track", Consumer: "project", Source: "upstream"}, Code: "UPSTREAM_CHANGED"}},
	}
	p.ID = "project"
	p.Title = "Test"
	m := New(Catalog{Projects: []*Project{p}, Checked: now})
	m.W, m.H = 120, 36
	m.project, m.page, m.query, m.selected = p.ID, "1", "Test", "task-id"
	m.block = 3
	app, err := application.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	m.app.Commands = app.Commands
	m.input("u", nil)
	summary := m.modal
	if summary == nil {
		t.Fatal("Overview shortcut")
	}
	for _, link := range []struct{ id, detail string }{
		{"manual next", "manual next"}, {"task-id", "task-id"}, {"decision-id", "decision outcome"}, {"plan-id/item-id", "item-id"}, {"link-id", "link-id"}, {"command-id", "command-id"},
	} {
		found := false
		for i, line := range summary.lines {
			if !strings.Contains(line, link.id) {
				continue
			}
			found = true
			summary.idx = i
			m.input("enter", nil)
			if m.modal == nil || m.modal == summary || !strings.Contains(strings.Join(m.modal.lines, " "), link.detail) {
				t.Fatalf("wrong detail for %s: %+v", line, m.modal)
			}
			m.input("esc", nil)
			if m.modal != summary || summary.idx != i {
				t.Fatal("summary selection lost")
			}
			break
		}
		if !found {
			t.Fatalf("missing link %s: %v", link.id, summary.lines)
		}
	}
	m.input("esc", nil)
	if m.modal != nil || m.page != "1" || m.selected != "task-id" || m.query != "Test" || p.Tasks[0].Status != "doing" {
		t.Fatal("origin changed")
	}
}

func TestResumeFullList(t *testing.T) {
	p := &Project{Stage: "active"}
	p.ID = "project"
	for _, id := range []string{"d", "c", "b", "a"} {
		p.Tasks = append(p.Tasks, Task{Meta: Meta{Doc: Doc{ID: id}, Title: "task-" + id}, Status: "review"})
	}
	m := New(Catalog{Projects: []*Project{p}})
	m.resumeMenu(application.BuildResume(p, time.Now(), false))
	summary := m.modal
	for i, line := range summary.lines {
		if strings.Contains(line, "(4)") {
			summary.choose(i)
			if len(m.modal.lines) != 4 || !strings.Contains(m.modal.lines[3], "task-d") {
				t.Fatal(m.modal.lines)
			}
			m.input("esc", nil)
			if m.modal != summary {
				t.Fatal("lost summary")
			}
			return
		}
	}
	t.Fatal(summary.lines)
}
