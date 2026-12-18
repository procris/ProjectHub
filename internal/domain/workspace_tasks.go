package domain

import (
	"slices"
	"strings"
	"time"

	"github.com/procris/ProjectHub/internal/i18n"
)

// Keep cleared fields explicit: the Markdown writer preserves omitted YAML keys.
type WorkspaceTask struct {
	Meta             `yaml:",inline"`
	Status, Priority string
	Rank             int64
	Links            []string  `yaml:"linked_project_ids"`
	ArchivedFrom     string    `yaml:"archived_from"`
	Due              time.Time `yaml:"due_at"`
	Remind           time.Time `yaml:"remind_at"`
	Dismissed        time.Time `yaml:"dismissed_at"`
	Snooze           time.Time `yaml:"snooze_until"`
	DueDismissed     time.Time `yaml:"due_dismissed_at"`
	DueSnooze        time.Time `yaml:"due_snooze_until"`
}

type WorkspaceChange struct {
	Doc             `yaml:",inline"`
	Task            string `yaml:"task_id"`
	Actor, From, To string
	Fields          []string
	Recorded        time.Time `yaml:"recorded_at"`
}

func (t WorkspaceTask) valid() bool {
	if strings.TrimSpace(t.Title) == "" || !one(t.Priority, "low normal high") ||
		!(slices.Contains(Columns, t.Status) || t.Status == "archived") ||
		t.Created.IsZero() || t.Updated.Before(t.Created) ||
		t.ArchivedFrom != "" && (t.Status != "archived" || !slices.Contains(Columns, t.ArchivedFrom)) {
		return false
	}
	for _, at := range []time.Time{t.Created, t.Updated, t.Due, t.Remind, t.Dismissed, t.Snooze, t.DueDismissed, t.DueSnooze} {
		if _, off := at.Zone(); off != 0 {
			return false
		}
	}
	for i, id := range t.Links {
		if !ID(id) || slices.Contains(t.Links[:i], id) {
			return false
		}
	}
	return true
}

// Reuse the native task's independent deadline and reminder rules.
func (t WorkspaceTask) schedule() Task {
	return Task{Status: t.Status, Due: t.Due, Remind: t.Remind, Dismissed: t.Dismissed, Snooze: t.Snooze, DueDismissed: t.DueDismissed, DueSnooze: t.DueSnooze}
}

func (t *WorkspaceTask) Acknowledge(deadline bool, until time.Time) {
	s := t.schedule()
	s.Acknowledge(deadline, until.UTC())
	t.DueSnooze, t.DueDismissed = s.DueSnooze, s.DueDismissed
	t.Snooze, t.Dismissed = s.Snooze, s.Dismissed
}

func (t WorkspaceTask) Alert(now time.Time) (Reason, bool) {
	s := t.schedule()
	at, due := s.NextReminder(), s.NextDeadline()
	if at.IsZero() && due.IsZero() {
		return Reason{}, false
	}
	code := "UPCOMING"
	if !at.IsZero() && !at.After(now) || !due.IsZero() && !due.After(now) {
		code = "DUE"
	}
	s.Due, s.Remind = due, at
	msg := s.Schedule(now)
	return Reason{Task: t.ID, Code: code, Severity: "warning", Message: t.Title + " · " + msg, Short: msg, Action: i18n.T("Open task"), Facts: map[string]any{"scheduled": at, "deadline": due}}, true
}
