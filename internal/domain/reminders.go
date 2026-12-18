package domain

import (
	"errors"
	"github.com/procris/ProjectHub/internal/i18n"
	"slices"
	"strings"
	"time"
)

func ParseLocal(input string, zone *time.Location) (time.Time, error) {
	s := strings.TrimSpace(input)
	if s == "" {
		return time.Time{}, nil
	}
	if t, e := time.Parse(time.RFC3339, s); e == nil {
		return t.UTC(), nil
	}
	const layout = "2006-01-02 15:04"
	t, e := time.ParseInLocation(layout, s, zone)
	bad := errors.New(i18n.T("Invalid or ambiguous local time; use RFC3339 with offset"))
	if e != nil || t.Format(layout) != s {
		return time.Time{}, bad
	}
	_, off := t.Zone()
	for _, d := range []time.Duration{-24 * time.Hour, 24 * time.Hour} {
		_, other := t.Add(d).Zone()
		if other != off && t.Add(time.Duration(off-other)*time.Second).Format(layout) == s {
			return time.Time{}, bad
		}
	}
	return t.UTC(), nil
}
func (t Task) NextReminder() time.Time {
	if t.Status == "done" || t.Status == "archived" || t.Remind.IsZero() || t.Dismissed.Equal(t.Remind) {
		return time.Time{}
	}
	if !t.Snooze.IsZero() {
		return t.Snooze
	}
	return t.Remind
}
func (t Task) NextDeadline() time.Time {
	if t.Status == "done" || t.Status == "archived" || t.Due.IsZero() || t.DueDismissed.Equal(t.Due) || t.Due.Equal(t.Remind) {
		return time.Time{}
	}
	if !t.DueSnooze.IsZero() {
		return t.DueSnooze
	}
	return t.Due
}
func (t *Task) Acknowledge(deadline bool, until time.Time) {
	if deadline {
		t.DueSnooze = until
		if until.IsZero() {
			t.DueDismissed = t.Due
		}
	} else {
		t.Snooze = until
		if until.IsZero() {
			t.Dismissed = t.Remind
		}
	}
}
func (t Task) Schedule(now time.Time) string {
	if t.Status == "done" || t.Status == "archived" {
		return ""
	}
	var lines []string
	if !t.Due.IsZero() {
		state := i18n.T("Upcoming")
		if now.After(t.Due) {
			state = i18n.T("Overdue")
		} else if now.Equal(t.Due) {
			state = i18n.T("Due")
		}
		lines = append(lines, state+" "+t.Due.Local().Format(time.RFC3339))
		if !t.DueSnooze.IsZero() && !t.NextDeadline().IsZero() {
			lines = append(lines, i18n.T("Reminder")+" "+t.DueSnooze.Local().Format(time.RFC3339))
		}
	}
	if at := t.NextReminder(); !at.IsZero() {
		state := i18n.T("Reminder")
		if !at.After(now) {
			state = i18n.T("Due")
		}
		if !at.Equal(t.Due) {
			lines = append(lines, state+" "+at.Local().Format(time.RFC3339))
		}
	}
	return strings.Join(lines, " · ")
}
func (p *Project) Reminders(now time.Time) {
	p.Reasons = slices.DeleteFunc(p.Reasons, func(r Reason) bool { return r.Task != "" })
	for _, t := range p.Tasks {
		msg := t.Schedule(now)
		if msg == "" {
			continue
		}
		at := t.NextReminder()
		code := "UPCOMING"
		if !at.IsZero() && !at.After(now) || !t.Due.IsZero() && !t.Due.After(now) {
			code = "DUE"
		}
		p.Reasons = append(p.Reasons, Reason{Code: code, Severity: "warning", Task: t.ID, Project: p.ID, Message: t.Title + " · " + msg, Short: msg, Action: i18n.T("Open task"), Facts: map[string]any{"scheduled": at, "deadline": t.Due}})
	}
}
