package tui

import (
	tea "charm.land/bubbletea/v2"
	"github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/i18n"
	"github.com/procris/ProjectHub/internal/portfolio"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPortfolioRevokedMessage(t *testing.T) {
	c := testCatalog(1)
	p := c.Projects[0]
	dir := t.TempDir()
	if e := os.WriteFile(filepath.Join(dir, "note.md"), []byte("private phrase"), 0600); e != nil {
		t.Fatal(e)
	}
	c.Machine.Roots = map[string]string{"docs": dir}
	d := domain.Resource{ID: "note", Type: "file", Path: "root://docs/note.md"}
	p.Resources = []domain.Resource{d}
	_, key, e := portfolio.Scope(d, c.Machine.Roots)
	if e != nil {
		t.Fatal(e)
	}
	c.Machine.DocumentGrants = map[string]string{portfolio.GrantKey(p.ID, d.ID): key}
	m := New(c)
	m.query = "text:private"
	late := m.refreshIndex(true)()
	m.invalidateIndex()
	delete(m.C.Machine.DocumentGrants, portfolio.GrantKey(p.ID, d.ID))
	m.Update(m.refreshIndex(false)())
	m.Update(late)
	if len(m.index.Documents) != 0 || len(m.visible()) != 0 {
		t.Fatal("revoked excerpt returned")
	}
}
func TestPortfolioLocales(t *testing.T) {
	defer i18n.Use(i18n.Current())
	t.Setenv("NO_COLOR", "1")
	packs, _ := i18n.Load(t.TempDir())
	for _, code := range []string{"en", "ru"} {
		if e := i18n.Select(packs, code); e != nil {
			t.Fatal(e)
		}
		m := New(testCatalog(2))
		m.C.Projects[0].Title = "Мир " + strings.Repeat("ё", 80)
		for _, w := range []int{80, 120} {
			size(m, w, 24+(w/40-2)*12)
			view(m)
			m.Update(tea.MouseClickMsg{X: 4, Y: 6, Button: tea.MouseLeft})
			m.Update(tea.MouseReleaseMsg{X: 4, Y: 6, Button: tea.MouseLeft})
			if m.modal == nil || !strings.Contains(view(m), i18n.T("Catalog actions")) {
				t.Fatal(code, view(m))
			}
			press(m, "esc", "/", "мир", "enter")
			if len(m.visible()) != 1 {
				t.Fatal(code)
			}
			press(m, "esc")
		}
	}
}

func TestPortfolioNavigation(t *testing.T) {
	m := New(testCatalog(7))
	size(m, 80, 24)
	id := "project-5"
	m.index = portfolio.Index{Rows: map[string][]portfolio.Evidence{id: {{Project: id, Kind: "language", Repo: "web", Name: "python", Path: "app.py"}}}}
	press(m, "/", "lang:py", "enter")
	if len(m.visible()) != 1 || !strings.Contains(view(m), "app.py") {
		t.Fatal(view(m))
	}
	press(m, "w")
	if m.modal != nil {
		t.Fatal("unexpected match dialog")
	}
	press(m, "enter")
	if m.project != id {
		t.Fatal(m.position)
	}
	size(m, 120, 36)
	press(m, "esc")
	if m.query != "lang:py" || m.visible()[0].ID != id {
		t.Fatal(m.position)
	}
	press(m, "/")
	m.Update(tea.PasteMsg{Content: " bad:value"})
	press(m, "enter")
	if m.queryError == "" || m.modal == nil || len(m.visible()) != 1 {
		t.Fatal("invalid", m.query, m.queryError)
	}
	press(m, "esc", "f", "end", "up", "enter", "ctrl+s")
	if len(m.visible()) != 1 || m.visible()[0].ID != id {
		t.Fatal(m.position)
	}
	m.remember()
	old := indexReady{m.epoch, m.index}
	m.invalidateIndex()
	m.acceptIndex(old)
	if len(m.visible()) != 0 {
		t.Fatal("obsolete read")
	}
	old.epoch = m.epoch
	m.acceptIndex(old)
	if m.visible()[m.row].ID != id {
		t.Fatal("focus")
	}
}
