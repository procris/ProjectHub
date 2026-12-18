package command

import (
	"errors"
	"github.com/procris/ProjectHub/internal/actions"
	"strings"
	"testing"
)

const taskCommand = `---
schema: 1
kind: command
id: review
title: Review
scope: workspace
executor: internal
action: create task
arguments:
  title: "Check ${project.title}"
  priority: high
  status: todo
  body: |
    Review ${project.id}.
    Fixed text.
---
Description only.
`

func TestH20H21TaskReconciliation(t *testing.T) {
	s, _ := setup(t, 0)
	p := s.Store.Load().Find("p")
	p.ID, p.Title, p.Hash = "b", "Project B", ""
	if err := s.Store.Save(p); err != nil {
		t.Fatal(err)
	}
	if err := s.Save("p", "", "review", "workspace", taskCommand, ""); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", t.TempDir())
	q := Request{Project: "b", Name: "workspace/review"}
	x, err := s.InteractivePlan(q, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Store.Load().Find("b").Tasks) != 0 {
		t.Fatal("preview published")
	}
	s.beforeJournal = func(e EventRecord) error {
		if e.Step == "finish" {
			return errors.New("lost acknowledgement")
		}
		return nil
	}
	if _, err = s.ConfirmInteractive(t.Context(), x); err == nil {
		t.Fatal("expected interruption")
	}
	s = New(s.Store)
	id, err := s.ReconcileInteractive(x.ID)
	if err != nil || id != x.ID {
		t.Fatal(id, err)
	}
	if got, err := s.ConfirmInteractive(t.Context(), x); got != id || err != nil {
		t.Fatal(got, err)
	}
	c := s.Store.Load()
	tasks := c.Find("b").Tasks
	if len(c.Find("p").Tasks) != 0 || len(tasks) != 1 || tasks[0].ID != id || tasks[0].Title != "Check Project B" || tasks[0].Priority != "high" || tasks[0].Status != "todo" || strings.TrimSpace(tasks[0].Body) != "Review b.\nFixed text." {
		t.Fatal(tasks)
	}
	y, err := s.InteractivePlan(q, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if other, err := s.ConfirmInteractive(t.Context(), y); err != nil || other == id || len(s.Store.Load().Find("b").Tasks) != 2 {
		t.Fatal(other, err)
	}
}

func TestH22InternalRoutes(t *testing.T) {
	for _, a := range actions.All {
		if !a.Saved {
			continue
		}
		t.Run(a.ID, func(t *testing.T) {
			s, _ := setup(t, 0)
			raw := strings.Split(taskCommand, "action:")[0] + "action: " + a.Phrase + "\n"
			if strings.HasPrefix(a.Phrase, "create ") {
				raw += "arguments:\n  title: Example\n"
			}
			raw += "---\n"
			if err := s.Save("p", "", "review", "workspace", raw, ""); err != nil {
				t.Fatal(err)
			}
			q := Request{Project: "p", Name: "workspace/review"}
			if _, err := s.Plan(t.Context(), q); err == nil {
				t.Fatal("ordinary execution allowed")
			}
			x, err := s.InteractivePlan(q, "", "")
			if err != nil || x.Action != a.Phrase {
				t.Fatal(err)
			}
			forged := x
			forged.Action = "run command"
			if _, err := s.ConfirmInteractive(t.Context(), forged); err == nil {
				t.Fatal("forged approval")
			}
			if _, err := s.ConfirmInteractive(t.Context(), x); err != nil {
				t.Fatal(err)
			}
			if len(s.History("p")) != 1 {
				t.Fatal("journal")
			}
		})
	}
}
