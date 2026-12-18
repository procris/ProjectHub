package tui

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/procris/ProjectHub/internal/command"
	"github.com/procris/ProjectHub/internal/domain"
)

func builderFixture(t *testing.T, e command.Entry) *Model {
	t.Helper()
	m := &Model{W: 80, H: 24}
	m.editCommand(&domain.Project{ID: "demo"}, e)
	if m.modal.kind != "form" {
		t.Fatalf("builder: %v", m.modal.lines)
	}
	return m
}

func TestBuilderGuidedProcess(t *testing.T) {
	m := builderFixture(t, command.Entry{})
	d := m.modal
	if len(d.fields) != cmdMarkdown+1 || d.fields[cmdTitle].input.Value() != "" {
		t.Fatal("expected blank draft, Markdown last")
	}
	d.fields[cmdTitle].input.SetValue("Check my script")
	d.fields[cmdScope].input.SetValue("repo")
	d.fields[cmdRepo].input.SetValue("app")
	d.fields[cmdProgram].input.SetValue("bash")
	d.focus(cmdArgs)
	m.dialogKey("enter", nil)
	for _, s := range []string{"scripts/run this.sh", "--verbose", "a b"} {
		m.dialogKey("end", nil)
		m.dialogKey("enter", nil)
		m.dialogKey("", tea.PasteMsg{Content: s})
		m.dialogKey("ctrl+s", nil)
	}
	m.dialogKey("ctrl+up", nil)
	m.dialogKey("esc", nil)
	m.dialogKey("ctrl+e", nil)
	e := command.Entry{Key: "repo/demo/app/check-my-script", Text: d.editor.source}
	if code := command.Decode(&e); code != "" || e.Def.Program.Program != "bash" || !reflect.DeepEqual(e.Def.Args, []string{"scripts/run this.sh", "a b", "--verbose"}) {
		t.Fatalf("%s: %s", code, e.Text)
	}
	m.dialogKey("ctrl+s", nil)
	if d.editor != nil || d.idx != cmdMarkdown || d.values()[cmdRepo] != "app" {
		t.Fatal("apply must restore Markdown focus and repo")
	}
}

func TestBuilderManualRoundTrip(t *testing.T) {
	body := "## Notes\r\nbody with spaces  \r\n"
	raw := "---\nschema: 1\nkind: command\nid: check\ntitle: Before # retain\nscope: project\nexecutor: process\ncwd: repo\nprogram: bash\nargs: [run.sh]\ntimeout_seconds: 300\nenv_allow: []\nplatforms:\n  " + runtime.GOOS + ": {program: go, args: [version]}\n---\n"
	e := command.Entry{Key: "project/demo/check", Text: strings.ReplaceAll(raw, "\n", "\r\n") + body}
	m := builderFixture(t, e)
	d := m.modal
	m.dialogKey("ctrl+e", nil)
	ed := d.editor
	if ed.source != e.Text || ed.pos != 0 {
		t.Fatal("source changed on entry")
	}
	ed.source = strings.Replace(ed.source, "id: check", "id: moved", 1)
	m.dialogKey("ctrl+s", nil)
	if d.editor != ed || !strings.Contains(ed.err, "4 · id") {
		t.Fatalf("expected identity error: %q", ed.err)
	}
	ed.source = strings.Replace(e.Text, "[run.sh]", `["run file.sh", "two words"]`, 1)
	m.dialogKey("ctrl+s", nil)
	d.fields[cmdTitle].input.SetValue("After")
	m.dialogKey("ctrl+e", nil)
	src := d.editor.source
	if !strings.HasSuffix(src, body) || strings.Contains(strings.ReplaceAll(src, "\r\n", ""), "\n") || !strings.Contains(src, "After # retain") {
		t.Fatal(src)
	}
	b := commandDraft{original: e}
	def, err := b.parse(src, "")
	if err != nil || def.Program.Program != "bash" || !reflect.DeepEqual(def.Args, []string{"run file.sh", "two words"}) || def.Platforms[runtime.GOOS].Program != "go" {
		t.Fatalf("%v: %s", err, src)
	}
}

func TestBuilderEditorViewport(t *testing.T) {
	m := builderFixture(t, command.Entry{})
	m.dialogKey("ctrl+e", nil)
	ed := m.modal.editor
	m.dialogKey("ctrl+end", nil)
	m.dialogKey("", tea.PasteMsg{Content: strings.Repeat("界é👩‍💻", 500) + "\n" + strings.Repeat("body\n", 50)})
	for _, size := range [][2]int{{120, 36}, {80, 24}, {91, 26}} {
		m.W, m.H = size[0], size[1]
		for _, k := range []string{"pgup", "pgup", "home", "end", "left", "right", "up", "down", "pgdown", "ctrl+home", "ctrl+end"} {
			m.dialogKey(k, nil)
			v := m.View()
			if c := v.Cursor; c == nil || c.X < 4 || c.X >= m.W-4 || c.Y < 2 || c.Y >= m.H-2 {
				t.Fatalf("%v %s: %v", size, k, c)
			}
		}
	}
	pos, top := ed.pos, ed.top
	m.W = 79
	m.dialogKey("backspace", nil)
	if m.View().Cursor != nil || ed.pos != pos {
		t.Fatal("editor active below minimum size")
	}
	m.W = 91
	m.dialogKey("esc", nil)
	if m.modal.kind != "confirm" {
		t.Fatal("missing confirmation")
	}
	m.dialogKey("tab", nil)
	m.dialogKey("enter", nil)
	m.dialogKey("ctrl+e", nil)
	if ed.source != ed.original || strings.Contains(ed.source, "body") || ed.top != top {
		t.Fatal("discard failed")
	}
}

func TestBuilderWorkflow(t *testing.T) {
	m := builderFixture(t, command.Entry{})
	d := m.modal
	d.fields[cmdTitle].input.SetValue("Check")
	d.fields[cmdPreset].input.SetValue("New workflow")
	d.changed(cmdPreset)
	for _, i := range []int{cmdCwd, cmdPath, cmdProgram, cmdCustom, cmdArgs, cmdTimeout, cmdEnv, cmdPlatforms} {
		if d.visible(i) {
			t.Fatalf("process field %d visible", i)
		}
	}
	m.dialogKey("ctrl+e", nil)
	e := command.Entry{Key: "project/demo/check", Text: d.editor.source}
	if code := command.Decode(&e); code != "" || strings.Contains(e.Text, "program:") || e.Def.Executor != "workflow" {
		t.Fatalf("%s: %s", code, e.Text)
	}
}

func TestBuilderApplyRestoresCaretAndRejectsFutureFields(t *testing.T) {
	m := builderFixture(t, command.Entry{})
	m.dialogKey("right", nil)
	m.dialogKey("ctrl+e", nil)
	m.dialogKey("ctrl+end", nil)
	m.dialogKey("", tea.PasteMsg{Content: strings.Repeat("notes\n", 60)})
	m.View()
	ed := m.modal.editor
	pos, top := ed.pos, ed.top
	m.dialogKey("ctrl+s", nil)
	if m.modal.editor != nil {
		t.Fatal(ed.err)
	}
	m.dialogKey("ctrl+e", nil)
	m.View()
	if ed.pos != pos || ed.top != top || top == 0 {
		t.Fatal("caret or scroll changed on re-entry")
	}
	ed.source = strings.Replace(ed.source, "schema: 1", "schema: 1\nfuture_setting: true", 1)
	m.dialogKey("ctrl+s", nil)
	if m.modal.editor != ed || !strings.Contains(ed.err, "future_setting") || !strings.Contains(ed.source, "future_setting") {
		t.Fatalf("unsupported field: %q", ed.err)
	}
}

func TestBuilderBashCustomDirectory(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "scripts"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "scripts", "check it.sh"), []byte("exit 0\n"), 0600); err != nil {
		t.Fatal(err)
	}
	m := &Model{W: 80, H: 24}
	p := &domain.Project{ID: "demo"}
	p.Repos = []domain.Repo{{ID: "app", Title: "App", Path: dir}}
	m.editCommand(p, command.Entry{})
	d := m.modal
	m.dialogKey("right", nil)
	d.fields[cmdCwd].input.SetValue("custom")
	d.fields[cmdPath].input.SetValue("scripts")
	m.dialogKey("ctrl+f", nil)
	if m.modal == d {
		t.Fatal(d.err)
	}
	m.dialogKey("enter", nil)
	m.dialogKey("ctrl+e", nil)
	e := command.Entry{Key: "project/demo/check-script", Text: d.editor.source}
	if code := command.Decode(&e); code != "" || e.Def.CwdPath != "scripts" || e.Def.Program.Program != "bash" || !reflect.DeepEqual(e.Def.Args, []string{"check it.sh", "--verbose"}) {
		t.Fatalf("%s: %s", code, e.Text)
	}
	m.dialogKey("ctrl+s", nil)
	d.fields[cmdExecutor].input.SetValue("workflow")
	d.changed(cmdExecutor)
	if m.modal.kind != "confirm" {
		t.Fatal("expected reset warning")
	}
	m.dialogKey("esc", nil)
	if d.values()[cmdExecutor] != "process" {
		t.Fatal("cancel lost executor")
	}
}
