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

func TestBuilderPromptTemplate(t *testing.T) {
	m := builderFixture(t, command.Entry{})
	d := m.modal
	d.fields[cmdTitle].input.SetValue("Audit tests")
	d.fields[cmdExecutor].input.SetValue("prompt")
	d.changed(cmdExecutor)
	if d.visible(cmdProgram) || d.visible(cmdSteps) || !d.visible(cmdPrompt) || !d.visible(cmdShortcut) {
		t.Fatal("prompt fields")
	}
	d.focus(cmdPrompt)
	m.dialogKey("enter", nil)
	m.dialogKey("", tea.PasteMsg{Content: "界.\n\"$${literal}\""})
	m.dialogKey("ctrl+home", nil)
	m.dialogKey("right", nil)
	if !strings.Contains(m.View().Content, "Insert placeholder") {
		t.Fatal("missing visible placeholder action")
	}
	m.dialogKey("ctrl+space", nil)
	picker := m.modal
	for i, line := range picker.lines {
		if strings.HasPrefix(line, "${repo.id}") {
			picker.idx = i
			m.dialogKey("enter", nil)
			if m.modal != picker || picker.err == "" {
				t.Fatal("unbound repository enabled")
			}
		}
	}
	m.dialogKey("home", nil)
	m.dialogKey("enter", nil)
	want := "界${project.id}.\n\"$${literal}\""
	if d.editor.source != want || d.editor.pos != len("界${project.id}") {
		t.Fatal(d.editor.source)
	}
	m.dialogKey("ctrl+s", nil)
	m.dialogKey("ctrl+e", nil)
	e := command.Entry{Key: "project/demo/audit-tests", Text: d.editor.source}
	if code := command.Decode(&e); code != "" || e.Def.Terminal != "separate" || command.Body(e.Text) != want {
		t.Fatalf("%s: %s", code, e.Text)
	}
	m.dialogKey("ctrl+end", nil)
	m.dialogKey("f2", nil)
	m.dialogKey("enter", nil)
	m.dialogKey("ctrl+s", nil)
	if d.editor != nil || d.values()[cmdPrompt] != want+"${project.id}" {
		t.Fatal("source edit lost")
	}
}

func TestBuilderInternalTemplate(t *testing.T) {
	raw := "---\nschema: 1\nkind: command\nid: dependency-review\ntitle: Create dependency review\nscope: workspace\nexecutor: internal\naction: create task\narguments:\n  title: \"Review dependencies in ${project.title}\" # title\n  priority: high # priority\n  status: todo\n  body: |\n    Check direct dependencies for project ${project.id}.\n    Include upgrade risks and a rollback plan.\n---\nCreates one project task for the highlighted project.\n"
	e := command.Entry{Key: "workspace/dependency-review", Text: strings.ReplaceAll(raw, "\n", "\r\n")}
	m := builderFixture(t, e)
	d := m.modal
	if !d.visible(cmdArguments) || d.visible(cmdCwd) || d.visible(cmdPrompt) {
		t.Fatal("internal fields")
	}
	d.focus(cmdArguments)
	m.dialogKey("enter", nil)
	form := m.modal
	for i, field := range form.fields {
		if strings.HasPrefix(field.label, "priority ") {
			form.focus(i)
			m.dialogKey("ctrl+space", nil)
			if m.modal != form || len(field.options) == 0 {
				t.Fatal("enum must use choices")
			}
		}
		if strings.HasPrefix(field.label, "body ") {
			form.focus(i)
			m.dialogKey("f2", nil)
			m.dialogKey("enter", nil)
		}
	}
	m.dialogKey("ctrl+s", nil)
	m.dialogKey("ctrl+e", nil)
	e.Text = d.editor.source
	if code := command.Decode(&e); code != "" || strings.Count(e.Def.Arguments["body"], "${project.id}") != 2 || !strings.Contains(e.Text, "# title") || !strings.Contains(e.Text, "# priority") || !strings.HasSuffix(e.Text, "highlighted project.\r\n") {
		t.Fatalf("%s: %s", code, e.Text)
	}
	d.editor.pos = strings.Index(e.Text, "Review dependencies")
	m.dialogKey("ctrl+space", nil)
	m.dialogKey("enter", nil)
	m.dialogKey("ctrl+s", nil)
	if d.editor != nil || !strings.Contains(d.values()[cmdArguments], "${project.id}Review dependencies") {
		t.Fatal("typed arguments did not refresh")
	}
}

func TestBuilderCreatesInternal(t *testing.T) {
	m := builderFixture(t, command.Entry{})
	d := m.modal
	d.fields[cmdTitle].input.SetValue("Review")
	d.fields[cmdPreset].input.SetValue("New internal")
	d.changed(cmdPreset)
	d.focus(cmdAction)
	m.dialogKey("right", nil)
	if d.values()[cmdAction] != "create task" {
		t.Fatal("expected first eligible action")
	}
	d.focus(cmdArguments)
	m.dialogKey("enter", nil)
	form := m.modal
	m.dialogKey("ctrl+s", nil)
	if m.modal != form || form.err == "" {
		t.Fatal("missing title accepted")
	}
	m.dialogKey("", tea.PasteMsg{Content: "Check \"quotes\""})
	m.dialogKey("ctrl+s", nil)
	m.dialogKey("ctrl+e", nil)
	e := command.Entry{Key: "project/demo/review", Text: d.editor.source}
	if code := command.Decode(&e); code != "" || e.Def.Arguments["priority"] != "normal" || e.Def.Arguments["status"] != "todo" || e.Def.Arguments["title"] != `Check "quotes"` {
		t.Fatalf("%s: %s", code, e.Text)
	}
}

func TestBuilderProcessPlaceholderEligibility(t *testing.T) {
	m := builderFixture(t, command.Entry{})
	d := m.modal
	d.fields[cmdTitle].input.SetValue("Check")
	d.fields[cmdProgram].input.SetValue("go")
	d.focus(cmdArgs)
	m.dialogKey("enter", nil)
	m.dialogKey("enter", nil)
	m.dialogKey("", tea.PasteMsg{Content: "prefix="})
	m.dialogKey("ctrl+space", nil)
	for _, line := range m.modal.lines {
		if strings.Contains(line, "${project.stage}") || strings.Contains(line, "${release.") {
			t.Fatal(line)
		}
	}
	m.dialogKey("enter", nil)
	m.dialogKey("ctrl+s", nil)
	m.dialogKey("esc", nil)
	m.dialogKey("ctrl+e", nil)
	ed := d.editor
	ed.pos = strings.Index(ed.source, "prefix=")
	if process, ok := ed.templateField(); !ok || !process {
		t.Fatal(ed.source)
	}
	ed.pos = strings.Index(ed.source, "Check")
	m.dialogKey("f2", nil)
	if m.modal != d || ed.err == "" || !strings.Contains(ed.source, "prefix=${project.id}") {
		t.Fatal("expected blocked insertion in definition title")
	}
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

func TestCommandSaveErrorWrap(t *testing.T) {
	m := builderFixture(t, command.Entry{})
	d := m.modal
	message := "Ошибка: " + strings.Repeat("界", 48) + " конец"
	d.err = message
	if s := view(m); !strings.Contains(s, "Ошибка:") || !strings.Contains(s, "конец") || !strings.Contains(s, "[Ctrl+S]") {
		t.Fatal(s)
	}
	m.dialogKey("ctrl+e", nil)
	ed := d.editor
	ed.err = message
	if s := view(m); !strings.Contains(s, "конец") || !strings.Contains(s, "Insert placeholder") {
		t.Fatal(s)
	}
	ed.err = strings.Repeat("long validation error\n", 50) + "last line"
	if s := view(m); !strings.Contains(s, "F3 Full error") {
		t.Fatal(s)
	}
	m.dialogKey("f3", nil)
	m.dialogKey("end", nil)
	if s := view(m); !strings.Contains(s, "last line") {
		t.Fatal(s)
	}
	m.dialogKey("esc", nil)
	if m.modal != d || d.editor != ed {
		t.Fatal("lost draft")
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
