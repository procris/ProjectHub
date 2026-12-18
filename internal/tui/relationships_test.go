package tui

import (
	tea "charm.land/bubbletea/v2"
	. "github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/i18n"
	"github.com/procris/ProjectHub/internal/storage/markdown"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRelationshipNavigation(t *testing.T) {
	m := taskModel(t)
	owner := m.project
	p := m.C.Find(owner)
	source := *p
	source.Doc = markdown.Fresh("project")
	source.Title = "雪 Источник"
	file := filepath.Join(t.TempDir(), "note.md")
	if e := os.WriteFile(file, []byte("example"), 0600); e != nil {
		t.Fatal(e)
	}
	source.Resources = []Resource{{ID: "note", Title: "Note", Type: "file", Path: file}}
	if e := m.app.Save(&source); e != nil {
		t.Fatal(e)
	}
	for _, typ := range []string{"authentication", "stack"} {
		l, h, e := m.app.PreviewLink(t.Context(), Link{Consumer: owner, Source: source.ID, Resource: "note", Watch: Watch{Kind: "resource"}, Mode: "track", Choice: "pending", Type: typ}, false)
		if e != nil {
			t.Fatal(e)
		}
		if e = m.app.SaveLink(l, h); e != nil {
			t.Fatal(e)
		}
	}
	m.C = m.app.Scan(t.Context(), "")
	m.home()
	m.selected = owner
	m.restore()
	press(m, "enter", "!", "down")
	if m.modal == nil {
		t.Fatal("attention")
	}
	id := reasons(m.C)[m.modal.idx].Facts["link_id"]
	press(m, "enter")
	if m.page != "5" || m.ids()[m.row] != id {
		t.Fatal(m.page, m.row, id)
	}
	defer i18n.Use(i18n.Current())
	packs, _ := i18n.Load(m.app.Home)
	for _, code := range []string{"en", "ru"} {
		if e := i18n.Select(packs, code); e != nil {
			t.Fatal(e)
		}
		for _, size := range [][2]int{{80, 24}, {120, 36}, {80, 24}} {
			m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
			if !strings.Contains(view(m), i18n.T("Used by")) {
				t.Fatal(view(m))
			}
			press(m, "enter", "v")
			if !strings.Contains(strings.Join(m.modal.lines, "\n"), i18n.T("Since applied")) {
				t.Fatal(m.modal.title)
			}
			press(m, "esc")
		}
	}
	press(m, "o")
	if m.project != source.ID {
		t.Fatal(m.project)
	}
	press(m, "esc")
	if m.ids()[m.row] != id {
		t.Fatal("back")
	}
	press(m, "o", "5")
	view(m)
	for _, hit := range m.hits {
		if hit.key == "b" {
			m.mouse(hit.x, hit.y)
			break
		}
	}
	if !m.incoming || len(m.ids()) != 2 {
		t.Fatal("incoming")
	}
	press(m, "down", "enter")
	if m.project != owner || m.row != 1 {
		t.Fatal(m.project, m.row)
	}
	press(m, "esc")
	if !m.incoming || m.row != 1 {
		t.Fatal("reverse back")
	}
	if len(feed(m.C.Find(owner), historyLinks)) != 2 {
		t.Fatal("history")
	}
	press(m, "0", "j")
	if m.modal == nil || m.modal.title != i18n.T("New from projects") {
		t.Fatal("starter")
	}
}
func TestRelationshipRefresh(t *testing.T) {
	m := taskModel(t)
	first := m.scan()
	if cmd := m.scan(); cmd != nil || !m.queued {
		t.Fatal("refresh not coalesced")
	}
	old := first().(snapshot)
	old.c = Catalog{Missing: true}
	next := m.accept(old)
	if m.C.Missing || next == nil {
		t.Fatal("stale refresh")
	}
	m.accept(next().(snapshot))
	if m.busy || m.C.Missing {
		t.Fatal("new scan")
	}
}
