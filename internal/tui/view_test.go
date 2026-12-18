package tui

import (
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func key(m *Model, s string) tea.Cmd {
	code := []rune(s)[0]
	if s == "enter" {
		code = tea.KeyEnter
	}
	_, cmd := m.Update(tea.KeyPressMsg{Code: code})
	return cmd
}
func TestFrames(t *testing.T) {
	for _, c := range []struct {
		name, page string
		w, h       int
	}{{"D01", "", 120, 36}, {"D01s", "", 80, 24}, {"P01", "1", 120, 36}, {"R01", "2", 120, 36}, {"T01", "3", 120, 36}, {"H01", "7", 120, 36}} {
		t.Run(c.name, func(t *testing.T) {
			m := New(Demo())
			m.Update(tea.WindowSizeMsg{Width: c.w, Height: c.h})
			if c.page != "" {
				key(m, "enter")
				key(m, c.page)
			}
			raw := m.View().Content
			actual := ansi.Strip(raw)
			if dir := os.Getenv("PHUB_SNAPSHOTS"); dir != "" {
				if err := os.MkdirAll(dir, 0700); err != nil {
					t.Fatal(err)
				}
				target, err := os.Stat(dir)
				if err != nil {
					t.Fatal(err)
				}
				golden, err := os.Stat("testdata")
				if err != nil {
					t.Fatal(err)
				}
				if os.SameFile(target, golden) {
					t.Fatal("Укажите другой каталог для фактических кадров")
				}
				for ext, s := range map[string]string{"txt": actual, "ansi": raw} {
					if err := os.WriteFile(filepath.Join(dir, c.name+"."+ext), []byte(s), 0600); err != nil {
						t.Fatal(err)
					}
				}
			}
			data, err := os.ReadFile("testdata/" + c.name + ".txt")
			if err != nil {
				t.Fatal(err)
			}
			want := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
			got := strings.Split(actual, "\n")
			if len(want) != len(got) {
				t.Fatalf("height %d vs %d", len(want), len(got))
			}
			for i, s := range want {
				a, b := strings.TrimRight(s, " "), strings.TrimRight(got[i], " ")
				if a != b {
					j := 0
					for j < min(len(a), len(b)) && a[j] == b[j] {
						j++
					}
					t.Errorf("%d:%d expected %q actual %q", i+1, width(a[:j])+1, a, b)
				}
			}
		})
	}
}

// These sections have no reference in §3.9. Pin their text and geometry
// independently of the full-screen fixtures.
func TestDialogAndEmptySnapshots(t *testing.T) {
	m := New(Demo())
	size(m, 80, 24)
	m.C.Projects = nil
	lines := strings.Split(view(m), "\n")
	if got := strings.TrimRight(lines[8], " "); got != "  N Создать проект · S Настроить корни" {
		t.Fatal(got)
	}
	m.confirm("Подтверждение", "Проверить запись?", func() tea.Cmd { t.Fatal("неожиданное подтверждение"); return nil })
	lines = strings.Split(view(m), "\n")
	want := []string{
		"    ┌─ Подтверждение " + strings.Repeat("─", 54) + "┐",
		"    │ Проверить запись?" + strings.Repeat(" ", 52) + "│",
		"    │ " + strings.Repeat("─", 68) + " │",
		"    │ ▶ Вернуться        Подтвердить    Tab · Enter · Esc" + strings.Repeat(" ", 18) + "│",
		"    └" + strings.Repeat("─", 70) + "┘",
	}
	for i, line := range want {
		if got := strings.TrimRight(lines[8+i], " "); got != line {
			t.Errorf("%d: expected %q actual %q", 9+i, line, got)
		}
	}
	press(m, "enter")
	if m.modal != nil {
		t.Fatal("не закрыто")
	}
}
