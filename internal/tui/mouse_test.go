package tui

import (
	"errors"
	"image"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/procris/ProjectHub/internal/i18n"
)

func mousePoint(t *testing.T, m *Model, text string) image.Point {
	t.Helper()
	for y, line := range strings.Split(view(m), "\n") {
		if before, _, ok := strings.Cut(line, text); ok {
			return image.Pt(width(before), y)
		}
	}
	t.Fatalf("missing rendered %q", text)
	return image.Point{}
}

func mouseGesture(m *Model, a, b image.Point) {
	m.View()
	m.Update(tea.MouseClickMsg{X: a.X, Y: a.Y, Button: tea.MouseLeft})
	m.Update(tea.MouseMotionMsg{X: b.X, Y: b.Y, Button: tea.MouseLeft})
	m.Update(tea.MouseReleaseMsg{X: b.X, Y: b.Y, Button: tea.MouseLeft})
}

func TestMouseG10(t *testing.T) {
	m := New(testCatalog(2))
	size(m, 120, 36)
	var writes []string
	m.clipboard = func(s string) error { writes = append(writes, s); return nil }
	a := mousePoint(t, m, "project-1")
	mouseGesture(m, a, a.Add(image.Pt(8, 0)))
	if m.project != "" || len(writes) != 1 || writes[0] != "project-1" || !strings.Contains(m.View().Content, "\x1b[7m") {
		t.Fatal(m.project, writes)
	}
	m.Update(tea.MouseClickMsg{X: a.X, Y: a.Y, Button: tea.MouseLeft})
	if m.project != "" {
		t.Fatal("activated on press")
	}
	release := tea.MouseReleaseMsg{X: a.X, Y: a.Y, Button: tea.MouseLeft}
	m.Update(release)
	m.Update(release)
	if m.project != "project-1" || len(writes) != 1 {
		t.Fatal(m.project, writes)
	}
}

func TestMouseG11(t *testing.T) {
	m := New(testCatalog(1))
	size(m, 120, 36)
	var got string
	m.clipboard = func(s string) error { got = s; return nil }
	const text = "界Привет  мир\n  е\u0301ж界"
	for _, editor := range []bool{false, true} {
		if editor {
			m.form("Editor", []string{"*Body"}, []string{text}, nil)
		} else {
			m.details("Details", text)
		}
		a := mousePoint(t, m, "界Привет").Add(image.Pt(1, 0))
		b := mousePoint(t, m, "е\u0301ж界").Add(image.Pt(2, 0))
		for range 2 {
			got = ""
			mouseGesture(m, a, b)
			if got != text {
				t.Fatalf("editor=%v %v -> %v: %q", editor, a, b, got)
			}
			a, b = b, a
		}
		got = ""
		mouseGesture(m, image.Pt(3, 1), b)
		if got != "" {
			t.Fatal("underlay", got)
		}
	}
}

func TestMouseG12(t *testing.T) {
	m := New(testCatalog(2))
	size(m, 80, 24)
	m.details("Details", "original")
	a := mousePoint(t, m, "original")
	b := a.Add(image.Pt(7, 0))
	var writes []string
	m.clipboard = func(s string) error {
		writes = append(writes, s)
		if len(writes) == 1 {
			return errors.New("private error")
		}
		return nil
	}
	m.app.Config.ManualCopy = true
	mouseGesture(m, a, b)
	if len(writes) != 0 {
		t.Fatal(writes)
	}
	m.modal.lines[0] = "changed!"
	m.View()
	press(m, "ctrl+y")
	if !strings.Contains(view(m), i18n.T("Copy failed · Ctrl+Y Retry · Ctrl+N Native selection · Esc Clear")) || strings.Contains(view(m), "private error") {
		t.Fatal(view(m))
	}
	press(m, "ctrl+n")
	if m.View().MouseMode != tea.MouseModeNone {
		t.Fatal("native")
	}
	press(m, "ctrl+n", "ctrl+y")
	if m.View().MouseMode != tea.MouseModeCellMotion || strings.Join(writes, ",") != "original,original" {
		t.Fatal(writes)
	}
	press(m, "esc")
	if m.modal == nil {
		t.Fatal("Esc closed dialog")
	}
	m.app.Config.ManualCopy = false
	for _, msg := range []tea.Msg{tea.WindowSizeMsg{Width: 90, Height: 26}, tea.MouseWheelMsg{Button: tea.MouseWheelDown}, tea.KeyPressMsg{Code: tea.KeyEsc}} {
		m.View()
		m.Update(tea.MouseClickMsg{X: a.X, Y: a.Y, Button: tea.MouseLeft})
		m.Update(tea.MouseMotionMsg{X: b.X, Y: b.Y, Button: tea.MouseLeft})
		m.Update(msg)
		m.Update(tea.MouseReleaseMsg{X: b.X, Y: b.Y, Button: tea.MouseLeft})
		press(m, "ctrl+y")
		if len(writes) != 2 {
			t.Fatal(writes)
		}
	}
	m.copyText("abc123")
	m.modal = nil
	m.View()
	press(m, "ctrl+y")
	if len(writes) != 3 || writes[2] != "abc123" {
		t.Fatal(writes)
	}
}
