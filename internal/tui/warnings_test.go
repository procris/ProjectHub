package tui

import (
	tea "charm.land/bubbletea/v2"
	"strings"
	"testing"
	"time"
)

func TestHiddenWarnings(t *testing.T) {
	m := taskModel(t)
	size(m, 80, 24)
	task := m.C.Find(m.project).Tasks[0]
	task.Due = time.Now().UTC().Add(-time.Hour)
	if err := m.app.Save(&task); err != nil {
		t.Fatal(err)
	}
	m.C = m.app.Scan(t.Context(), "")
	press(m, "!")
	if !strings.Contains(view(m), "H Hidden") {
		t.Fatal(view(m))
	}
	_, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyDelete})
	m.Update(cmd())
	m.C = m.app.Scan(t.Context(), "")
	if m.checkReminders(time.Now()) != nil || len(reasons(m.C)) != 0 || len(m.C.Find(m.project).HiddenReasons) != 1 {
		t.Fatal(m.C.Diagnostics, reasons(m.C), view(m))
	}
	press(m, "!", "h")
	if !strings.Contains(view(m), "R Restore") || !strings.Contains(view(m), task.Title) {
		t.Fatal(view(m))
	}
	m.Update(press(m, "r")())
	m.C = m.app.Scan(t.Context(), "")
	if len(reasons(m.C)) != 1 || len(m.C.Warnings.Hidden) != 0 {
		t.Fatal(m.C.Diagnostics, reasons(m.C), view(m))
	}
}
