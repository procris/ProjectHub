package tui

import (
	"github.com/procris/ProjectHub/internal/application"
	"github.com/procris/ProjectHub/internal/storage/markdown"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/portfolio"
)

func selectionFixture(ids ...string) *Model {
	m := &Model{W: 120, H: 24, theme: 2}
	for _, id := range ids {
		p := &domain.Project{Stage: "active"}
		p.ID, p.Title = id, "Project "+id
		m.C.Projects = append(m.C.Projects, p)
	}
	m.input("v", nil)
	return m
}

func TestSelectionPageAndMouse(t *testing.T) {
	m := selectionFixture("a", "b", "c", "d", "e", "f", "g", "h")
	for _, list := range []bool{false, true} {
		m.list = list
		m.row, m.top = 0, 0
		m.input("space", nil)
		m.View()
		box := slices.IndexFunc(m.hits, func(h hit) bool { return h.key == "checkbox" && h.row == 1 })
		if box < 0 {
			t.Fatal("missing checkbox", list)
		}
		m.mouse(m.hits[box].x, m.hits[box].y)
		if len(m.picks) != 2 || m.picks[1].id != "b" || m.modal != nil {
			t.Fatal(m.picks)
		}
		m.input("c", nil)
		m.input("end", nil)
		m.input("p", nil)
		m.View()
		var page []string
		for _, h := range m.hits {
			if h.key == "checkbox" {
				page = append(page, m.C.Projects[h.row].ID)
			}
		}
		ids, _ := m.freezeProjects(nil)
		if len(page) == 0 || len(page) >= 8 || !slices.Equal(ids, page) {
			t.Fatal(ids, page)
		}
		m.input("a", nil)
		if len(m.picks) != 8 {
			t.Fatal(m.picks)
		}
		m.input("c", nil)
	}
	m.input("a", nil)
	m.input("enter", nil)
	m.input("esc", nil)
	if !m.selecting || len(m.picks) != 8 {
		t.Fatal("back lost selection")
	}
	if m.input("esc", nil) != nil || m.selecting || len(m.picks) != 0 || m.notice == "" {
		t.Fatal("cancel")
	}
}

func TestSelectionHiddenRefreshAndOrder(t *testing.T) {
	m := selectionFixture("a", "b", "c")
	m.input("a", nil)
	m.query = "Project b"
	m.W = 80
	slices.Reverse(m.C.Projects)
	m.C.Projects = append(m.C.Projects, selectionFixture("b2").C.Projects...)
	if len(m.hiddenPicks(m.visible())) != 2 || len(m.picks) != 3 {
		t.Fatal(m.picks)
	}
	m.input("enter", nil)
	m.input("ctrl+s", nil)
	if m.modal.err == "" || m.modal.idx != 0 {
		t.Fatal("hidden project accepted")
	}
	m.input("space", nil)
	m.input("+", nil)
	m.input("ctrl+s", nil)
	if m.modal.err == "" || m.modal.idx != 1 {
		t.Fatal("reorder retained approval")
	}
	m.input("d", nil)
	ids, blocked := m.freezeProjects(map[string]bool{"c": true})
	if blocked != -1 || !slices.Equal(ids, []string{"b", "c"}) {
		t.Fatal(ids, blocked)
	}
	m.input("-", nil)
	if ids[0] != "b" || m.picks[0].id != "c" {
		t.Fatal("order not frozen")
	}
}

func TestSelectionBlockers(t *testing.T) {
	for _, problem := range []string{"missing", "archived", "stale", "invalid", "ambiguous"} {
		t.Run(problem, func(t *testing.T) {
			m := selectionFixture("a")
			m.input("a", nil)
			m.input("enter", nil)
			p := m.C.Projects[0]
			switch problem {
			case "missing":
				m.C.Projects = nil
			case "archived":
				p.Stage = "archived"
			case "stale":
				p.Hash = "changed"
			case "invalid":
				p.Invalid = true
			case "ambiguous":
				m.C.Projects = append(m.C.Projects, p)
			}
			if ids, blocked := m.freezeProjects(map[string]bool{"a": true}); ids != nil || blocked != 0 {
				t.Fatal(ids, blocked)
			}
			m.input("ctrl+s", nil)
			if m.modal.err == "" {
				t.Fatal("expected blocker")
			}
		})
	}
}

func TestSelectionBoot3(t *testing.T) {
	m := selectionFixture("first", "legacy", "second", "other", "third")
	m.index.Rows = map[string][]portfolio.Evidence{}
	for _, p := range m.C.Projects {
		e := portfolio.Evidence{Project: p.ID, Kind: "framework", Name: "spring-boot", Version: "3.2.1", Repo: "backend", Module: "service"}
		if p.ID == "legacy" {
			e.Version = "2.7.18"
		}
		if p.ID == "other" {
			e.Name = "vue"
		}
		m.index.Rows[p.ID] = []portfolio.Evidence{e}
		e.Name = "unrelated"
		e.Version = "3.1.1"
		m.index.Rows[p.ID] = append(m.index.Rows[p.ID], e)
	}
	m.query = "framework:springboot version:3.x"
	m.input("a", nil)
	ids, blocked := m.freezeProjects(nil)
	if blocked != -1 || !slices.Equal(ids, []string{"first", "second", "third"}) {
		t.Fatal(ids, blocked)
	}
	m.query = ""
	m.input("enter", nil)
	if !strings.Contains(m.modal.describe(0), "backend/service") {
		t.Fatal("lost match hint")
	}
	app, err := application.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err = app.Init(); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	for _, p := range m.C.Projects {
		p.Created, p.Updated, p.Kind, p.Schema = now, now, "project", 1
		if err = app.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	parent := domain.WorkspaceTask{Meta: domain.Meta{Doc: markdown.Fresh("workspace_task"), Title: "Upgrade Spring Boot"}, Status: "todo", Priority: "high"}
	parent.Body = "- [ ] Test upgrade"
	if err = app.SaveWorkspaceTask(&parent); err != nil {
		t.Fatal(err)
	}
	tasks, err := app.WorkspaceTasks()
	if err != nil {
		t.Fatal(err)
	}
	parent = tasks[0]
	b := domain.Batch{Doc: markdown.Fresh("batch"), Action: "tasks", Created: now, Source: parent.ID, Revision: parent.Hash, Title: parent.Title, Priority: parent.Priority}
	b.Body = parent.Body
	for _, id := range ids {
		b.Targets = append(b.Targets, domain.BatchTarget{Project: id})
	}
	b, _, err = app.PreviewBatch(t.Context(), b, "")
	if err != nil {
		t.Fatal(err)
	}
	if err = app.ConfirmBatch(t.Context(), b, ""); err != nil {
		t.Fatal(err)
	}
	c := app.Load()
	for _, p := range c.Projects {
		if slices.Contains(ids, p.ID) {
			if len(p.Tasks) != 1 || p.Tasks[0].Body != parent.Body || p.Tasks[0].Batch != b.ID {
				t.Fatal(p.ID, p.Tasks)
			}
		} else if len(p.Tasks) > 0 {
			t.Fatal("unmatched project changed", p.ID)
		}
	}
	parent.Body = "changed independently"
	if err = app.SaveWorkspaceTask(&parent); err != nil {
		t.Fatal(err)
	}
	if app.Load().Find(ids[0]).Tasks[0].Body != b.Body {
		t.Fatal("child overwritten")
	}
}
