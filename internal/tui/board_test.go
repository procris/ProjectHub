package tui

import (
	tea "charm.land/bubbletea/v2"
	"context"
	"github.com/procris/ProjectHub/internal/application"
	. "github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/storage/markdown"
	"strings"
	"testing"
	"time"
)

func TestReminderClock(t *testing.T) {
	m := taskModel(t)
	at := time.Unix(1800000000, 0).UTC()
	p := m.C.Find(m.project)
	task := &p.Tasks[0]
	task.Due = at.Add(time.Hour)
	task.Remind = at
	if m.checkReminders(at.Add(-time.Minute)) != nil || m.checkReminders(at) == nil || m.checkReminders(at) != nil {
		t.Fatal("notification count")
	}
	task.Snooze = at.Add(10 * time.Minute)
	if err := m.app.Save(task); err != nil {
		t.Fatal(err)
	}
	m = New(m.app.Load())
	if m.checkReminders(at) != nil || m.checkReminders(at.Add(10*time.Minute)) == nil {
		t.Fatal("snooze")
	}
	task = &m.C.Projects[0].Tasks[0]
	task.Dismissed = at
	if m.checkReminders(task.Due) == nil || !strings.Contains(task.Schedule(task.Due.Add(time.Minute)), "Overdue") {
		t.Fatal("deadline")
	}
	task.Status = "done"
	m.checkReminders(at)
	if len(reasons(m.C)) != 0 {
		t.Fatal("completed")
	}
	task.Status = "todo"
	if !task.NextReminder().IsZero() {
		t.Fatal("replayed")
	}
	task.Acknowledge(true, time.Time{})
	if !task.NextDeadline().IsZero() || !strings.Contains(task.Schedule(task.Due.Add(time.Hour)), "Overdue") {
		t.Fatal("deadline dismissal")
	}
	if zone, e := time.LoadLocation("America/New_York"); e == nil {
		for _, s := range []string{"2026-03-08 02:30", "2026-11-01 01:30"} {
			if _, e := ParseLocal(s, zone); e == nil {
				t.Fatal(s)
			}
		}
	}
}
func taskModel(t *testing.T) *Model {
	t.Helper()
	app, err := application.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err = app.Init(); err != nil {
		t.Fatal(err)
	}
	at := time.Unix(123456, 0).UTC()
	p := Project{Meta: Meta{Doc: markdown.Fresh("project"), Title: "Project", Created: at, Updated: at}, Stage: "active"}
	if err = app.Save(&p); err != nil {
		t.Fatal(err)
	}
	task := Task{Meta: Meta{Doc: markdown.Fresh("task"), Title: "Example", Created: at, Updated: at}, Project: p.ID, Status: "todo", Priority: "normal"}
	if err = app.Save(&task); err != nil {
		t.Fatal(err)
	}
	m := New(app.Scan(context.Background(), ""))
	m.app = app
	size(m, 120, 36)
	press(m, "enter", "3")
	return m
}
func TestBoard(t *testing.T) {
	m := taskModel(t)
	press(m, "k")
	if !strings.Contains(view(m), "To do (1)") {
		t.Fatal(view(m))
	}
	_, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyRight, Mod: tea.ModShift})
	save := func(cmd tea.Cmd) {
		t.Helper()
		if cmd == nil {
			t.Fatal(view(m))
		}
		_, scan := m.Update(cmd())
		if scan == nil {
			t.Fatal(view(m))
		}
		m.Update(scan())
	}
	save(cmd)
	size(m, 80, 24)
	if !strings.Contains(view(m), "Example") || m.column != 2 {
		t.Fatal(view(m))
	}
	save(press(m, "m", "down", "enter"))
	press(m, "k")
	save(press(m, "m", "down", "enter"))
	p := m.C.Find(m.project)
	if len(p.Changes) != 3 || len(p.Tasks) != 1 || len(p.Filter("")) != 0 {
		t.Fatal(p)
	}
	press(m, "k", "right")
	if !strings.Contains(view(m), "Done (1)") {
		t.Fatal(view(m))
	}
}
func TestBoardFilterAndExternalEdit(t *testing.T) {
	m := taskModel(t)
	p := m.C.Find(m.project)
	t1 := p.Tasks[0]
	press(m, "k", "f", "down", "down", "enter")
	if m.column != 1 || m.boardFilter != "todo" {
		t.Fatal(view(m))
	}
	t1.Status = "doing"
	t1.Updated = t1.Updated.Add(time.Hour)
	if err := m.app.Save(&t1); err != nil {
		t.Fatal(err)
	}
	cmd := press(m, "m", "down", "enter")
	_, refresh := m.Update(cmd())
	if m.modal == nil || !strings.Contains(m.modal.err, "conflict") || refresh == nil {
		t.Fatal(view(m))
	}
	m.Update(refresh())
	press(m, "esc")
	if len(m.ids()) != 0 || !strings.Contains(m.notice, "filter") {
		t.Fatal(view(m))
	}
	press(m, "f", "home", "enter", "right")
	if !strings.Contains(view(m), "Example") {
		t.Fatal(view(m))
	}
}
func TestDecisionTimeline(t *testing.T) {
	m := taskModel(t)
	p := m.C.Find(m.project)
	d := Decision{Doc: markdown.Fresh("decision"), Title: "Original", Outcome: "A", Project: p.ID, Task: p.Tasks[0].ID, Recorded: p.Created}
	if err := m.app.Save(&d); err != nil {
		t.Fatal(err)
	}
	d.Supersedes = d.ID
	d.Doc = markdown.Fresh("decision")
	d.Title = "Replacement"
	d.Recorded = d.Recorded.Add(time.Minute)
	if err := m.app.Save(&d); err != nil {
		t.Fatal(err)
	}
	d.Doc = markdown.Fresh("decision")
	d.Supersedes = d.ID
	if m.app.Save(&d) == nil {
		t.Fatal("self link")
	}
	m.C = m.app.Load()
	press(m, "7", "right", "right", "right", "right", "enter", "p")
	if m.modal == nil || m.modal.title != "Original" {
		t.Fatal(view(m))
	}
	press(m, "esc", "esc")
	if m.page != "7" || m.source != historyDecisions || m.row != 0 || m.project != p.ID {
		t.Fatal(view(m))
	}
}
