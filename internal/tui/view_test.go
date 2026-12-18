package tui

import (
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFrames(t *testing.T) {
	for _, c := range []struct {
		name, page string
		w, h       int
	}{{"D01", "", 120, 36}, {"D01s", "", 80, 24}, {"P01", "1", 120, 36}, {"R01", "2", 120, 36}, {"T01", "3", 120, 36}, {"H01", "7", 120, 36}} {
		t.Run(c.name, func(t *testing.T) {
			m := New(withPendingRepo(testCatalog(6)))
			m.Update(tea.WindowSizeMsg{Width: c.w, Height: c.h})
			if c.page != "" {
				press(m, "enter", c.page)
			}
			raw := m.View().Content
			actual := ansi.Strip(raw)
			if dir := os.Getenv("PHUB_SNAPSHOTS"); dir != "" {
				if err := os.MkdirAll(dir, 0700); err != nil {
					t.Fatal(err)
				}
				for ext, s := range map[string]string{"txt": actual, "ansi": raw} {
					if err := os.WriteFile(filepath.Join(dir, c.name+"."+ext), []byte(s), 0600); err != nil {
						t.Fatal(err)
					}
				}
			}
			got := strings.Split(actual, "\n")
			if c.h != len(got) {
				t.Fatalf("height %d vs %d", c.h, len(got))
			}
			for i, line := range got {
				if width(line) != c.w {
					t.Errorf("%d: width %d", i+1, width(line))
				}
			}
			for line, label := range map[string]map[int]string{
				"D01":  {9: "┌─ ▶ 01 ", 21: "┌─ 04 "},
				"D01s": {8: "Проект", 9: "▶ project-0", 16: "Следующий шаг"},
				"P01":  {4: "▸ 1 Обзор", 9: "Требует внимания", 14: "01 Репозитории", 23: "02 Материалы"},
				"R01":  {4: "▸ 2 Релизы", 7: "СОСТОЯНИЕ ВЫПУСКОВ", 16: "▶ r"},
				"T01":  {4: "▸ 3 Задачи", 7: "ЗАДАЧИ", 10: "Нет задач"},
				"H01":  {4: "▸ 7 История", 7: "ИСТОРИЯ ПРОЕКТА", 12: "Событий нет"},
			}[c.name] {
				if !strings.Contains(got[line-1], label) {
					t.Errorf("%d: expected %q in %q", line, label, got[line-1])
				}
			}
			if c.name == "D01" {
				for _, i := range []int{8, 20} {
					for _, col := range []int{2, 42, 81} {
						if []rune(got[i])[col] != '┌' {
							t.Error(got[i])
						}
					}
				}
			}
		})
	}
}

func TestDialogAndEmptySnapshots(t *testing.T) {
	m := New(testCatalog(0))
	size(m, 80, 24)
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
