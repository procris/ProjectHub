package tui

import (
	tea "charm.land/bubbletea/v2"
	"github.com/procris/ProjectHub/internal/domain"
	"strings"
	"testing"
)

func TestOverviewContentHeight(t *testing.T) {
	c := testCatalog(1)
	repo := domain.Repo{ID: "api", Title: "API"}
	for i := range 9 {
		repo.Log = append(repo.Log, domain.Commit{Title: f("change-%d", i), SHA: f("%040x", i+1), At: c.Checked})
	}
	c.Projects[0].Repos = []domain.Repo{repo}
	m := New(c)
	size(m, 80, 24)
	press(m, "enter", "g4", "end")
	screen := view(m)
	if m.row != 6 || strings.Count(screen, "change-") != 7 {
		t.Fatal(m.row, screen)
	}
	var headings []int
	for y, line := range strings.Split(screen, "\n") {
		if strings.Contains(line, "[g ") {
			headings = append(headings, y)
		}
	}
	if len(headings) != 5 {
		t.Fatal(screen)
	}
	for i, want := range []int{1, 1, 1, 7} {
		if headings[i+1]-headings[i]-1 != want {
			t.Fatal(screen)
		}
	}
}

func TestOverviewCrowdedScreen(t *testing.T) {
	for focus := 1; focus <= 5; focus++ {
		heights := overviewHeights([5]int{10, 10, 10, 10, 10}, focus, 17)
		total := len(heights)
		for _, h := range heights {
			if h < 1 || h > 7 {
				t.Fatal(heights)
			}
			total += h
		}
		if total != 17 || heights[focus-1] != 7 {
			t.Fatal(focus, heights)
		}
	}
}

func TestOverviewJumps(t *testing.T) {
	for _, c := range []bool{false, true} {
		catalog := testCatalog(1)
		if c {
			catalog = withPendingRepo(catalog)
		}
		m := New(catalog)
		size(m, 120, 36)
		press(m, "enter")
		for i := 1; i <= 5; i++ {
			press(m, "g", f("%d", i))
			if m.block != i || !strings.Contains(view(m), f("[g %d]", i)) {
				t.Fatal(i, view(m))
			}
			press(m, "tab")
			m.Update(tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift})
			if m.block != i {
				t.Fatal(m.block)
			}
			size(m, 80, 24)
			if !strings.Contains(view(m), f("[g %d]", i)) {
				t.Fatal(view(m))
			}
			size(m, 120, 36)
		}
		press(m, "g", "esc")
		m.Update(tea.KeyPressMsg{Mod: tea.ModAlt, Code: '2', Text: "2"})
		if m.block != 5 || m.page != "1" {
			t.Fatal(m.block)
		}
		press(m, "n", "g1")
		if m.modal == nil || m.block != 5 {
			t.Fatal("modal")
		}
		m.modal = nil
		press(m, "3")
		if m.page != "3" {
			t.Fatal(m.page)
		}
	}
}
