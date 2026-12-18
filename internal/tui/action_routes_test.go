package tui

import (
	tea "charm.land/bubbletea/v2"
	"github.com/procris/ProjectHub/internal/actions"
	. "github.com/procris/ProjectHub/internal/domain"
	"go/ast"
	"go/parser"
	"go/token"
	"slices"
	"strings"
	"testing"
)

func TestH08ActionHandlers(t *testing.T) {
	f, err := parser.ParseFile(token.NewFileSet(), "action_routes.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	phrases, pages := map[string]bool{}, map[string]bool{}
	ast.Inspect(f, func(node ast.Node) bool {
		sw, ok := node.(*ast.SwitchStmt)
		if !ok {
			return true
		}
		set := phrases
		if field, ok := sw.Tag.(*ast.SelectorExpr); ok && field.Sel.Name == "Page" {
			set = pages
		} else if id, ok := sw.Tag.(*ast.Ident); !ok || id.Name != "phrase" {
			return true
		}
		for _, stmt := range sw.Body.List {
			for _, v := range stmt.(*ast.CaseClause).List {
				set[strings.Trim(v.(*ast.BasicLit).Value, `"`)] = true
			}
		}
		return true
	})
	for _, a := range actions.All {
		if !phrases[a.Phrase] && !pages[a.Page] {
			t.Error(a.Phrase, a.Page)
		}
	}
}

func typedAction(t *testing.T, m *Model, line string) {
	t.Helper()
	press(m, "ctrl+e")
	if m.modal == nil || m.modal.actionInput == nil {
		t.Fatal(line)
	}
	m.Update(tea.PasteMsg{Content: line})
	press(m, "enter")
}
func TestH09ActionFormParity(t *testing.T) {
	labels := func(m *Model) []string {
		var fields []string
		for _, f := range m.modal.fields {
			fields = append(fields, f.label)
		}
		return fields
	}
	for _, line := range []string{"create project", "create task"} {
		catalog := Catalog{}
		if line == "create task" {
			catalog = selectionFixture("test").C
		}
		m, n := formsModel(t, catalog), formsModel(t, catalog)
		if line == "create task" {
			press(n, "enter", "3")
		}
		press(n, "n")
		typedAction(t, m, line)
		if !slices.Equal(labels(m), labels(n)) || len(labels(m)) == 0 || !slices.Equal(m.modal.values(), n.modal.values()) {
			t.Fatal(line)
		}
	}
}
func TestH10ActionTarget(t *testing.T) {
	m := formsModel(t, selectionFixture("a", "b").C)
	if err := m.app.Init(); err != nil {
		t.Fatal(err)
	}
	for _, p := range m.C.Projects {
		p.Kind, p.Schema, p.Created, p.Updated, p.Title = "project", 1, m.stamp(), m.stamp(), "Same"
		if err := m.app.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	m.C = m.app.Load()
	press(m, "v", "a")
	if len(m.picks) != 2 {
		t.Fatal(m.picks)
	}
	id := m.visible()[m.row].ID
	for _, line := range []string{`create task --project Same`, `create task --project missing`} {
		typedAction(t, m, line)
		if m.modal == nil || m.modal.err == "" || m.modal.actionInput == nil {
			t.Fatal(line)
		}
		press(m, "esc")
	}
	typedAction(t, m, `create task --title "Only one" --priority high`)
	if m.modal.values()[2] != "high" {
		t.Fatal(m.modal.values())
	}
	m.Update(press(m, "ctrl+s")())
	c := m.app.Load()
	for _, p := range c.Projects {
		if (p.ID == id && len(p.Tasks) != 1) || (p.ID != id && len(p.Tasks) != 0) {
			t.Fatal(p.ID, p.Tasks)
		}
	}
	other := "a"
	if id == "a" {
		other = "b"
	}
	typedAction(t, m, "open project --project "+other)
	if m.project != other {
		t.Fatal(m.project)
	}
}
func TestH11OwningWorkflows(t *testing.T) {
	for phrase, page := range map[string]string{"open project": "1", "open releases": "2", "open board": "3", "open relationships": "5", "open commands": "6", "open history": "7"} {
		m, _ := shortcutFixture(t)
		m.home()
		typedAction(t, m, phrase)
		if m.page != page || m.modal != nil || page == "3" && !m.board {
			t.Fatal(phrase, m.page)
		}
		press(m, "esc")
		if m.project != "" {
			t.Fatal(phrase)
		}
	}
	for _, phrase := range []string{"open agent", "open opencode", "resume batch", "check ssh", "record release"} {
		m, _ := shortcutFixture(t)
		m.home()
		p := m.C.Projects[0]
		p.Repos = []Repo{{ID: "demo", Title: "Test", Ref: "refs/heads/main", Release: Policy{Enabled: true, Target: "production", Criterion: "deploy"}}}
		p.Endpoints = []Environment{{Title: "SSH", Active: true}}
		typedAction(t, m, phrase)
		if m.modal == nil || m.modal.kind == "action" || m.modal.wait || m.job != nil || m.cancelRun != nil {
			t.Fatal(phrase, m.modal)
		}
	}
}
