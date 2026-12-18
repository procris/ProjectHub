package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/procris/ProjectHub/internal/actions"
	. "github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/i18n"
)

func actionTestModel(t *testing.T) *Model {
	t.Helper()
	p := &Project{}
	p.ID, p.Title, p.Stage = "sample-id", "Sample", "active"
	m := &Model{W: 80, H: 24, C: Catalog{Projects: []*Project{p}}}
	m.input("ctrl+e", nil)
	if m.modal == nil || m.modal.actionInput == nil || m.modal.actionInput.projectID != p.ID {
		t.Fatal("Ctrl+E did not capture the catalog project")
	}
	return m
}

func TestActionInputCompletion(t *testing.T) {
	for _, key := range []string{"tab", "right"} {
		t.Run(key, func(t *testing.T) {
			m := actionTestModel(t)
			d := m.modal
			in := d.actionInput
			for _, step := range []struct{ k, value, ghost string }{
				{"c", "c", "reate"}, {key, "create ", "project"}, {"t", "create t", "ask"}, {key, "create task ", ""},
			} {
				m.input(step.k, nil)
				if m.modal != d || string(in.text) != step.value || in.cursor != len(step.value) || in.ghost(d.idx) != step.ghost {
					t.Fatalf("%s: %q @%d +%q", step.k, string(in.text), in.cursor, in.ghost(d.idx))
				}
			}
			m.input("enter", nil)
			if m.modal == nil || m.modal.kind != "form" || m.modal.prev == d {
				t.Fatal("expected a single task form after dispatch")
			}
		})
	}
}

func TestActionInputEdit(t *testing.T) {
	m := actionTestModel(t)
	in := m.modal.actionInput
	m.input("", tea.PasteMsg{Content: "create t "})
	m.input("left", nil)
	m.input("tab", nil)
	if string(in.text) != "create task " || in.cursor != 12 {
		t.Fatal("completion duplicated separator")
	}
	m.input("home", nil)
	m.input("right", nil)
	if in.cursor != 1 || string(in.text) != "create task " {
		t.Fatal("mid-token Right accepted a completion")
	}
	m.input("end", nil)
	m.input("", tea.PasteMsg{Content: `--title "界 `})
	m.input("?", tea.KeyPressMsg{Text: "?"})
	if in.reference != nil || !strings.HasSuffix(string(in.text), "界 ?") {
		t.Fatal("literal question mark was intercepted")
	}
	m.input("backspace", nil)
	m.input("backspace", nil)
	m.input("backspace", nil)
	if string(in.text) != `create task --title "` {
		t.Fatal(string(in.text))
	}
}

func TestActionInputTargetAndHints(t *testing.T) {
	m := actionTestModel(t)
	m.input("", tea.PasteMsg{Content: "create task --project sa"})
	d := m.modal
	in := d.actionInput
	if in.ghost(0) != "mple-id" {
		t.Fatal("expected a local project completion")
	}
	m.input("tab", nil)
	m.input("", tea.PasteMsg{Content: "--priority h"})
	if in.ghost(0) != "igh" || in.target() != "sample-id" {
		t.Fatal("missing enum hint or explicit target")
	}
	m.input("tab", nil)
	for _, s := range in.options {
		if s == "--priority" || s == "--project" {
			t.Fatal("already supplied singleton offered twice")
		}
	}
	m.input("ctrl+u", nil)
	m.input("", tea.PasteMsg{Content: "create task --project gone"})
	m.input("enter", nil)
	if m.modal != d || d.err == "" || in.target() != "gone" {
		t.Fatal("stale project fell back to the highlighted row")
	}
}

func TestActionInputReference(t *testing.T) {
	m := actionTestModel(t)
	d := m.modal
	in := d.actionInput
	m.input("c", nil)
	m.input("down", nil)
	ghost := in.ghost(d.idx)
	if ghost == "reate" || string(in.text) != "c" {
		t.Fatal("candidate cycle committed input")
	}
	m.View()
	for _, h := range m.hits {
		if h.key == "option" && h.row == 0 {
			m.mouse(h.x, h.y)
			break
		}
	}
	if d.idx != 0 || string(in.text) != "c" {
		t.Fatal("click should only select the suggestion")
	}
	m.input("down", nil)
	m.input("?", nil)
	if len(in.matches) != len(actions.All) {
		t.Fatal("reference omitted commands")
	}
	m.input("", tea.PasteMsg{Content: "create task"})
	screen := ansi.Strip(m.View().Content)
	if !strings.Contains(screen, "--priority") || !strings.Contains(screen, "high") {
		t.Fatal("missing enum details")
	}
	m.input("esc", nil)
	if in.reference != nil || in.ghost(d.idx) != ghost || string(in.text) != "c" || in.cursor != 1 {
		t.Fatal("reference changed draft")
	}
	m.input("?", nil)
	m.input("", tea.PasteMsg{Content: "create task"})
	m.input("enter", nil)
	if m.modal != d || in.reference != nil || string(in.text) != "create task " || in.cursor != 12 {
		t.Fatal("reference must insert without executing")
	}
	m.input("?", nil)
	m.input("", tea.PasteMsg{Content: "cancel run"})
	if !strings.Contains(ansi.Strip(m.View().Content), i18n.T("No running operation")) {
		t.Fatal("missing reason for disabled action")
	}
}

func TestActionInputSyntax(t *testing.T) {
	a, args, err := parseAction([]rune(`CrEaTe TaSk --TITLE "界 \"Hi\"; $(echo X) ?" --priority high`))
	if err != nil || a.Phrase != "create task" || args["title"] != `界 "Hi"; $(echo X) ?` || args["priority"] != "high" {
		t.Fatalf("%v %#v", err, args)
	}
	for _, line := range []string{"", "c", "create t", "create task --oops x", "create task --title a --TITLE b", "create task --title", "create task --priority urgent", "create task --title \"unclosed", "create task --title x\x00", "create task ; echo", "create task --title --priority high", `create task --title "x"y`} {
		m := actionTestModel(t)
		d := m.modal
		m.input("", tea.PasteMsg{Content: line})
		if m.modal != d || string(d.actionInput.text) != line {
			t.Fatalf("paste %q changed workflow", line)
		}
		m.input("enter", nil)
		if m.modal != d || d.err == "" || !strings.Contains(d.err, ":") {
			t.Fatalf("expected positioned error for %q: %q", line, d.err)
		}
	}
}

func TestActionInputCancel(t *testing.T) {
	m := &Model{W: 120, H: 36}
	m.position = position{row: 7, top: 5, filter: "active", query: "q", list: true}
	m.selecting = true
	m.picks = []projectPick{{id: "one"}, {id: "two"}}
	m.openActionInput(nil)
	m.input("c", nil)
	m.input("esc", nil)
	if m.modal != nil || m.row != 7 || m.top != 5 || m.filter != "active" || m.query != "q" || !m.list || !m.selecting || len(m.picks) != 2 || m.picks[1].id != "two" {
		t.Fatal("catalog state changed")
	}
	m.search()
	d := m.modal
	m.input("ctrl+e", nil)
	if m.modal != d {
		t.Fatal("Ctrl+E replaced search")
	}
}

func TestActionInputView(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	original := i18n.Current()
	defer i18n.Use(original)
	packs, _ := i18n.Load(t.TempDir())
	for _, pack := range append(packs, i18n.Pack{Code: "old"}) {
		i18n.Use(pack)
		m := actionTestModel(t)
		m.input("c", nil)
		view := m.View()
		if !strings.Contains(view.Content, "c[reate]") || !strings.Contains(view.Content, i18n.T("All commands")) {
			t.Fatalf("%s: no ghost/help", pack.Code)
		}
		m.input("", tea.PasteMsg{Content: `reate task --title "` + strings.Repeat("界", 120)})
		in := m.modal.actionInput
		draft := string(in.text)
		for _, size := range [][2]int{{120, 36}, {80, 24}} {
			m.W, m.H = size[0], size[1]
			view = m.View()
			c := view.Cursor
			if c == nil || c.X < 0 || c.X >= m.W || c.Y < 0 || c.Y >= m.H || string(in.text) != draft {
				t.Fatalf("%s: cursor or draft lost on resize: %+v", pack.Code, c)
			}
		}
	}
}
