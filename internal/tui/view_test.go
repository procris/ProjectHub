package tui

import (
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/procris/ProjectHub/internal/i18n"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWorkflowFrames(t *testing.T) {
	defer i18n.Use(i18n.Current())
	t.Setenv("NO_COLOR", "1")
	m := taskModel(t)
	m.app.Configure()
	long := strings.Repeat("Long translation 界 ", 15)
	packs := append(m.app.Packs, i18n.Pack{Code: "zz", Name: "Long", Messages: map[string]string{"Agent": long, "Tasks": long, "Ideas": long, "Context": long, "Prompt": long, "Agent runs": long, "No tasks": long}})
	for _, pack := range packs {
		i18n.Use(pack)
		for _, dims := range [][2]int{{80, 24}, {120, 36}, {160, 40}} {
			size(m, dims[0], dims[1])
			for _, keys := range [][]string{{"k"}, {"enter"}, {"esc", "a"}, {"p"}, {"esc", "esc", "k", "7"}, {"esc"}} {
				press(m, keys...)
				raw := m.View().Content
				lines := strings.Split(raw, "\n")
				if len(lines) != m.H || strings.Contains(raw, "\x1b") {
					t.Fatal(pack.Code, raw)
				}
				for _, line := range lines {
					if width(line) != m.W {
						t.Fatalf("%s %d: %q", pack.Code, m.W, line)
					}
				}
				if m.modal == nil && (m.page == "4" || m.page == "3" && m.board) {
					if strings.Count(raw, "┌") != strings.Count(raw, "┐") || strings.Count(raw, "└") != strings.Count(raw, "┘") {
						t.Fatal(raw)
					}
					if !strings.Contains(raw, "Esc") {
						t.Fatal(raw)
					}
				}
				if pack.Code == "ru" && m.page == "4" && m.modal == nil && !strings.Contains(raw, "Запрос") {
					t.Fatal(raw)
				}
				if pack.Code == "en" && m.page == "3" && m.board && m.modal == nil {
					if strings.Contains(lines[6], "Done (0)") != (m.W == 160) || strings.Contains(lines[6], "Ideas (0)") != (m.W >= 120) {
						t.Fatal(raw)
					}
				}
			}
		}
	}
}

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
				"D01s": {8: "Project", 9: "▶ project-0", 16: "Next step"},
				"P01":  {4: "▸ 1 Overview", 9: "Needs attention", 14: "01 Repositories", 23: "02 Resources"},
				"R01":  {4: "▸ 2 Releases", 7: "RELEASE STATUS", 16: "▶ r"},
				"T01":  {4: "▸ 3 Tasks", 7: "TASKS", 10: "No tasks"},
				"H01":  {4: "▸ 7 History", 7: "PROJECT HISTORY", 12: "No events"},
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
	if got := strings.TrimRight(lines[8], " "); got != "  N Create project · S Configure roots" {
		t.Fatal(got)
	}
	m.confirm("Подтверждение", "Проверить запись?", func() tea.Cmd { t.Fatal("неожиданное подтверждение"); return nil })
	lines = strings.Split(view(m), "\n")
	want := []string{
		"    ┌─ Подтверждение " + strings.Repeat("─", 54) + "┐",
		"    │ Проверить запись?" + strings.Repeat(" ", 52) + "│",
		"    │ " + strings.Repeat("─", 68) + " │",
		"    │ ▶ Back        Confirm    Tab · Enter · Esc" + strings.Repeat(" ", 27) + "│",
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
