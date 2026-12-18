package tui

import (
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/procris/ProjectHub/internal/application"
	"github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/i18n"
	"github.com/procris/ProjectHub/internal/storage/markdown"
)

func formsModel(t *testing.T, c domain.Catalog) *Model {
	t.Helper()
	a, err := application.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	m := New(c)
	m.app = a
	m.clipboard = func(string) error { t.Error("unexpected clipboard write"); return nil }
	size(m, 120, 36)
	return m
}

// Use rendered cell positions so stale or shifted hitboxes fail the test.
func formsClick(t *testing.T, m *Model, anchor, target string) {
	t.Helper()
	for y, line := range strings.Split(view(m), "\n") {
		before, rest, ok := strings.Cut(line, anchor)
		if !ok {
			continue
		}
		prefix, _, ok := strings.Cut(anchor+rest, target)
		if !ok {
			t.Fatalf("%q missing from %q", target, line)
		}
		x := width(before+prefix) + width(target)/2
		page, block, modal := m.page, m.block, m.modal
		m.Update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
		if m.page != page || m.block != block || m.modal != modal {
			t.Fatalf("%q activated before release", target)
		}
		m.Update(tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft})
		return
	}
	t.Fatalf("missing %q:\n%s", anchor, view(m))
}

func TestG01OverviewActions(t *testing.T) {
	for _, tc := range []struct {
		block  int
		action string
	}{
		{1, "[N] Add"}, {2, "[N] Add"}, {3, "[N] New"}, {4, "[7] History"}, {5, "[N] Add"},
	} {
		header := f("[Alt+%d]", tc.block)
		t.Run(header, func(t *testing.T) {
			m := formsModel(t, testCatalog(1))
			press(m, "enter")
			if tc.block == 5 {
				press(m, "g5")
			} else if tc.block == 1 {
				press(m, "g2")
			}
			formsClick(t, m, header, tc.action)
			if tc.block == 4 {
				if m.page != "7" || m.modal != nil {
					t.Fatal(view(m))
				}
				return
			}
			if m.block != tc.block || m.modal == nil || m.modal.kind != "form" {
				t.Fatal(view(m))
			}
			title := m.modal.title
			press(m, "esc", "n")
			kind, _, _ := strings.Cut(title, " · ")
			if m.modal == nil || m.modal.kind != "form" || !strings.HasPrefix(m.modal.title, kind+" · ") || m.modal.title == title {
				t.Fatalf("N did not reopen %q", title)
			}
		})
	}
}

func TestG01AddTwiceAndReload(t *testing.T) {
	m := formsModel(t, domain.Catalog{})
	if err := m.app.Init(); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	p := domain.Project{Meta: domain.Meta{Doc: markdown.Fresh("project"), Title: "Fixture", Created: now, Updated: now}, Stage: "active"}
	if err := m.app.Save(&p); err != nil {
		t.Fatal(err)
	}
	m.C = m.app.Scan(t.Context(), "")
	press(m, "enter")
	for _, block := range []int{1, 2, 3, 5} {
		press(m, "g", f("%d", block))
		for i := 1; i <= 2; i++ {
			formsClick(t, m, f("[Alt+%d]", block), "[N]")
			d := m.modal
			d.fields[0].input.SetValue(f("entry-%d", i))
			switch block {
			case 1:
				d.fields[1].input.SetValue(t.TempDir())
			case 2:
				d.fields[1].input.SetValue("directory")
				d.fields[2].input.SetValue(t.TempDir())
			case 5:
				d.fields[1].input.SetValue("localhost")
				d.fields[3].input.SetValue("test")
			}
			cmd := press(m, "ctrl+s")
			if cmd == nil {
				t.Fatal(block, d.err)
			}
			m.Update(cmd())
			if m.modal != nil {
				t.Fatal(block, m.modal.err)
			}
			m.C = m.app.Scan(t.Context(), "")
			m.busy = false
			if got := len(overviewBlocks[block-1].ids(m.C.Find(p.ID))); got != i {
				t.Fatal(block, got, m.C.Diagnostics)
			}
		}
	}
}

func TestG02OverviewShortcuts(t *testing.T) {
	m := formsModel(t, testCatalog(1))
	press(m, "enter")
	for i := 1; i <= 5; i++ {
		m.Update(tea.KeyPressMsg{Mod: tea.ModAlt, Code: rune('0' + i)})
		if m.block != i || m.page != "1" {
			t.Fatal(m.position)
		}
		press(m, "tab")
		if m.block != i%5+1 {
			t.Fatal(m.position)
		}
		m.Update(tea.KeyPressMsg{Mod: tea.ModShift, Code: tea.KeyTab})
		if m.block != i {
			t.Fatal(m.position)
		}
	}
	press(m, "g", "esc", "2")
	if m.page != "2" {
		t.Fatal(m.position)
	}
	press(m, "1", "g3", "n", "g52")
	m.Update(tea.KeyPressMsg{Mod: tea.ModAlt, Code: '1'})
	if m.page != "1" || m.block != 3 || m.modal == nil || m.modal.values()[0] != "g52" {
		t.Fatal(view(m))
	}
}

func TestG03OverviewResizeAndRemoval(t *testing.T) {
	c := withPendingRepo(testCatalog(1))
	m := formsModel(t, c)
	press(m, "enter")
	for _, attention := range []bool{true, false} {
		if !attention {
			c = testCatalog(1)
			c.Projects[0].Repos = []domain.Repo{{ID: "a", Title: "A"}, {ID: "b", Title: "B"}, {ID: "c", Title: "C"}}
			m.Update(snapshot{m.generation, c})
		}
		for _, wh := range [][2]int{{80, 24}, {120, 36}} {
			size(m, wh[0], wh[1])
			for i := 1; i <= 5; i++ {
				press(m, f("g%d", i))
				if m.block != i {
					t.Fatal(m.position)
				}
				header := f("[Alt+%d]", i)
				formsClick(t, m, header, header)
				if m.block != i || m.page != "1" || m.modal != nil {
					t.Fatal(view(m))
				}
			}
			press(m, "tab")
			if (m.block == 0) != attention {
				t.Fatal(m.position)
			}
		}
	}
	press(m, "g1", "down", "g2")
	size(m, 80, 24)
	press(m, "g1")
	if m.row != 1 || m.ids()[m.row] != "b" {
		t.Fatal(m.position)
	}
	formsClick(t, m, "[Alt+1]", "[N] Add")
	if m.modal == nil || m.modal.kind != "form" {
		t.Fatal(view(m))
	}
	press(m, "esc")
	next := testCatalog(1)
	next.Projects[0].Repos = []domain.Repo{{ID: "a", Title: "A"}}
	m.Update(snapshot{m.generation, next})
	if m.block != 1 || m.row != 0 || !slices.Equal(m.ids(), []string{"a"}) {
		t.Fatal(m.position)
	}
}

func TestG13ChoiceControls(t *testing.T) {
	m := formsModel(t, testCatalog(1))
	for _, tc := range []struct{ field, initial, next string }{
		{"Stage", "idea", "research"},
		{"Status: idea todo doing review done archived", "todo", "doing"},
		{"Priority: low normal high", "normal", "high"},
		{"Type: file directory obsidian url", "file", "directory"},
		{"Desktop (true/false)", "false", "true"},
		{"Mute in-app alerts (true/false)", "true", "false"},
		{"replace / remap / omit / manual / keep", "replace", "remap"},
	} {
		m.form("Choice", []string{tc.field}, []string{tc.initial}, nil)
		press(m, "right")
		if got := m.modal.values()[0]; got != tc.next {
			t.Errorf("%s: got %q, want %q", tc.field, got, tc.next)
		}
	}
	m.form("Choice", []string{"Stage"}, []string{"idea"}, nil)
	parent := m.modal
	parent.fields[0].options[1].disabled = "Unavailable here"
	formsClick(t, m, "Stage:", "Stage:")
	if !m.modal.picker {
		t.Fatal(view(m))
	}
	formsClick(t, m, "Unavailable here", "Unavailable here")
	if !m.modal.picker || m.modal.err != "Unavailable here" || parent.dirty() {
		t.Fatal(view(m))
	}
	press(m, "end", "home", "down", "enter")
	if m.modal == parent || parent.dirty() {
		t.Fatal("disabled option committed")
	}
	formsClick(t, m, "│   "+choiceLabel("active"), choiceLabel("active"))
	if m.modal != parent || parent.values()[0] != "active" {
		t.Fatal(view(m))
	}
}

func TestG14LocalizedChoiceRoundTrip(t *testing.T) {
	m := formsModel(t, testCatalog(1))
	old := i18n.Current()
	t.Cleanup(func() { i18n.Use(old) })
	packs, _ := i18n.Load(m.app.Home)
	if err := i18n.Select(packs, "ru"); err != nil {
		t.Fatal(err)
	}
	var saved []string
	m.form("Проект", []string{"Имя", i18n.T("Stage"), i18n.T("Stage")}, []string{"", "idea", "legacy-stage"}, func(v []string) tea.Cmd { saved = v; return nil })
	parent := m.modal
	caption := choiceLabel("active")
	if caption == "active" || !strings.Contains(view(m), "⚠ legacy-stage") {
		t.Fatal(view(m))
	}
	press(m, "тест", "tab", "enter", caption)
	if !m.modal.picker || !slices.Equal(m.modal.lines, []string{caption}) {
		t.Fatal(view(m))
	}
	press(m, "esc")
	if m.modal != parent || parent.idx != 1 || !slices.Equal(parent.values(), []string{"тест", "idea", "legacy-stage"}) {
		t.Fatal(view(m))
	}
	press(m, " ", caption, "enter", "tab", "enter", "down", "esc", "ctrl+s")
	if !slices.Equal(saved, []string{"тест", "active", "legacy-stage"}) {
		t.Fatal(saved)
	}
}

func TestG23BacklogIntroAndCancel(t *testing.T) {
	m := formsModel(t, testCatalog(1))
	src, dst := t.TempDir(), t.TempDir()
	press(m, "X")
	actions := m.modal
	if actions == nil {
		t.Fatal(view(m))
	}
	i := slices.Index(actions.lines, "Import tasks from Backlog.md…")
	if i < 0 {
		t.Fatal(actions.lines)
	}
	for range i {
		press(m, "down")
	}
	press(m, "enter")
	intro := m.modal
	body := view(m)
	if intro == nil || len(intro.fields) != 0 || !strings.Contains(body, "Import a local task collection") || !strings.Contains(body, "tasks/") || strings.Contains(body, "Source backlog directory") {
		t.Fatal(body)
	}
	press(m, "down", "enter")
	if !strings.Contains(view(m), "phub --home") {
		t.Fatal(view(m))
	}
	press(m, "esc", "end", "enter")
	if m.modal == nil || m.modal.kind != "form" || !strings.Contains(view(m), "Source backlog directory") {
		t.Fatal(view(m))
	}
	press(m, src, "tab", dst, "esc", "tab", "enter")
	if m.modal != intro {
		t.Fatal(view(m))
	}
	press(m, "esc")
	if m.modal != actions {
		t.Fatal(view(m))
	}
	for _, dir := range []string{m.app.Home, src, dst} {
		if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
			t.Fatalf("%s after Cancel: %v, %v", dir, entries, err)
		}
	}
}
