package tui

import (
	tea "charm.land/bubbletea/v2"
	"strings"
	"testing"
)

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
