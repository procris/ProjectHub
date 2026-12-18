package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/procris/ProjectHub/internal/command"
	"github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/storage/markdown"
)

func shortcutFixture(t *testing.T) (*Model, *domain.Project) {
	t.Helper()
	store := markdown.Store{Home: t.TempDir(), Machine: "test"}
	if err := store.Init(); err != nil {
		t.Fatal(err)
	}
	p := &domain.Project{Doc: markdown.Fresh("project"), Title: "Fixture", Stage: "active"}
	p.ID = "demo"
	p.Created, p.Updated = time.Now(), time.Now()
	if err := store.Save(p); err != nil {
		t.Fatal(err)
	}
	m := New(store.Load())
	m.app.Store = store
	m.app.Commands = command.New(store)
	m.W, m.H = 100, 32
	m.project, m.page = p.ID, "6"
	p = m.C.Find(p.ID)
	if p == nil {
		t.Fatal(m.C.Diagnostics)
	}
	m.loadCommands(p)
	return m, p
}

func shortcutDefinition(t *testing.T, m *Model, id, def string) {
	t.Helper()
	text := "---\nschema: 1\nkind: command\nscope: workspace\nid: " + id + "\ntitle: " + id + "\nexecutor: " + def + "\n---\nFixture\n"
	if err := m.app.Commands.Save("demo", "", id, "workspace", text, ""); err != nil {
		t.Fatal(err)
	}
}

func shortcutSave(t *testing.T, m *Model, pairs map[string]string) {
	t.Helper()
	data, err := m.app.Shortcuts()
	if err != nil {
		t.Fatal(err)
	}
	data.Bindings = pairs
	if err = m.app.SaveShortcuts(data); err != nil {
		t.Fatal(err)
	}
}

func shortcutCtrl(m *Model, r rune) {
	m.Update(tea.KeyPressMsg{Mod: tea.ModCtrl, Code: r})
}

func TestH31ShortcutBuiltin(t *testing.T) {
	m, p := shortcutFixture(t)
	before := m.entries[0]
	m.commandKey(p, "k")
	m.modal.fields[0].input.SetValue("^gp")
	m.Update(m.dialogKey("ctrl+s", nil)())
	restarted := command.New(m.app.Store)
	m.app.Commands = restarted
	m.loadCommands(p)
	if m.shortcuts.pairs[command.Builtin] != "GP" || m.entries[0].Hash != before.Hash || m.entries[0].Path != "" {
		t.Fatal(m.entries, m.shortcuts)
	}
	m.editShortcut(p, before)
	m.modal.fields[0].input.SetValue("")
	m.Update(m.dialogKey("ctrl+s", nil)())
	data, err := m.app.Shortcuts()
	if err != nil || len(data.Bindings) != 0 {
		t.Fatal(data, err)
	}
}

func TestH32H33ShortcutPreview(t *testing.T) {
	m, _ := shortcutFixture(t)
	shortcutDefinition(t, m, "audit", "workflow\nselect: explicit\non_error: stop\nsteps:\n  - use: preflight")
	shortcutSave(t, m, map[string]string{command.Builtin: "GP", "workspace/audit": "GA"})
	shortcutCtrl(m, 'p')
	d := m.modal
	shortcutCtrl(m, 'g')
	if len(d.lines) != 2 || !strings.Contains(d.title, "^G_") || !strings.Contains(d.lines[0], "^GP") || !strings.Contains(d.lines[1], "^GA") {
		t.Fatal(d)
	}
	m.input("down", nil)
	m.input("enter", nil)
	if m.modal.prev != d || !strings.Contains(m.modal.title, "audit") {
		t.Fatal(m.modal)
	}
	m.input("esc", nil)
	shortcutCtrl(m, 'g')
	shortcutCtrl(m, 'p')
	preview := m.modal
	shortcutCtrl(m, 'p')
	if m.modal != preview || preview.prev != d || !strings.Contains(preview.title, "push git") || m.job != nil {
		t.Fatal(m.modal)
	}
}

func TestH34H35ShortcutSearchAndBlur(t *testing.T) {
	m, _ := shortcutFixture(t)
	shortcutSave(t, m, map[string]string{command.Builtin: "GP"})
	m.input(":", nil)
	d := m.modal
	m.input("end", nil)
	prior := d.idx
	shortcutCtrl(m, 'g')
	shortcutCtrl(m, 'z')
	if d.err == "" || len(d.lines) != 1 {
		t.Fatal(d)
	}
	m.input("backspace", nil)
	if d.idx != prior {
		t.Fatal(d)
	}
	m.Update(tea.KeyPressMsg{Code: 'r', Text: "r"})
	shortcutCtrl(m, 'g')
	m.Update(tea.KeyPressMsg{Code: 'p', Mod: tea.ModCtrl, IsRepeat: true})
	if m.modal != d || d.palette.prefix != "G" {
		t.Fatal(m.modal)
	}
	m.Update(tea.BlurMsg{})
	shortcutCtrl(m, 'p')
	if m.modal != d || d.palette.query != "r" || d.palette.prefix != "" {
		t.Fatal(d)
	}
	shortcutCtrl(m, 'g')
	m.Update(tea.KeyPressMsg{Code: 'p', Text: "p"})
	if m.modal != d || d.palette.query != "rp" || d.palette.prefix != "" {
		t.Fatal(d)
	}
	shortcutCtrl(m, 'g')
	m.input("esc", nil)
	if m.modal != d || d.palette.query != "rp" {
		t.Fatal(d)
	}
	m.input("esc", nil)
	if m.modal != nil {
		t.Fatal(m.modal)
	}
}

func TestH36ShortcutCollisionCaptureAndExternalEdits(t *testing.T) {
	m, p := shortcutFixture(t)
	shortcutDefinition(t, m, "disabled", "process\ndisabled: true")
	shortcutSave(t, m, map[string]string{command.Builtin: "GP", "workspace/disabled": "GP"})
	m.palette(p, nil)
	d := m.modal
	shortcutCtrl(m, 'g')
	shortcutCtrl(m, 'p')
	if m.modal != d || d.err == "" {
		t.Fatal(d)
	}
	m.modal = nil
	m.editShortcut(p, m.entries[0])
	m.input("f2", nil)
	m.input("tab", nil)
	if !m.modal.capture || !strings.Contains(m.modal.err, "tab") {
		t.Fatal(m.modal)
	}
	shortcutCtrl(m, 'g')
	shortcutCtrl(m, 'p')
	m.input("ctrl+s", nil)
	if m.modal.kind != "confirm" || !strings.Contains(m.modal.lines[0], "workspace/disabled") || !strings.Contains(m.modal.lines[0], command.Builtin) {
		t.Fatal(m.modal)
	}
	m.input("tab", nil)
	m.Update(m.input("enter", nil)())
	m.palette(p, nil)
	d = m.modal
	shortcutCtrl(m, 'g')
	shortcutSave(t, m, map[string]string{command.Builtin: "GT"})
	shortcutCtrl(m, 'p')
	if m.modal != d || d.err == "" {
		t.Fatal(m.modal)
	}
	shortcutSave(t, m, map[string]string{"workspace/disabled": "GD"})
	m.palette(p, nil)
	d = m.modal
	shortcutCtrl(m, 'g')
	shortcutCtrl(m, 'd')
	if m.modal != d || d.err != "DISABLED" {
		t.Fatal(m.modal)
	}
}

func TestH36ShortcutScopeAndReservedKeys(t *testing.T) {
	m, p := shortcutFixture(t)
	shortcutSave(t, m, map[string]string{"repo/other/main/run": "GP"})
	m.editShortcut(p, command.Entry{Key: "project/demo/run"})
	for _, invalid := range []string{"GGG", "©P", "^", "CG", "gc", "G1"} {
		m.modal.fields[0].input.SetValue(invalid)
		if cmd := m.input("ctrl+s", nil); cmd != nil || m.modal.err == "" {
			t.Fatal("accepted", invalid)
		}
	}
	m.modal.fields[0].input.SetValue("gp")
	save := m.input("ctrl+s", nil)
	if save == nil {
		t.Fatal("disjoint scopes conflict")
	}
	m.Update(save())
	data, err := m.app.Shortcuts()
	if err != nil || data.Bindings["repo/other/main/run"] != "GP" || data.Bindings["project/demo/run"] != "GP" {
		t.Fatal(data, err)
	}
	m.editShortcut(p, command.Entry{Key: command.Builtin})
	m.modal.fields[0].input.SetValue("GP")
	m.input("ctrl+s", nil)
	if m.modal.kind != "confirm" || !strings.Contains(m.modal.lines[0], "repo/other/main/run") || !strings.Contains(m.modal.lines[0], "project/demo/run") {
		t.Fatal(m.modal)
	}
	m.input("esc", nil)
	after, err := m.app.Shortcuts()
	if err != nil || after.Hash != data.Hash {
		t.Fatal("cancel changed bindings", err)
	}
}

func TestH37ShortcutEnterParity(t *testing.T) {
	for name, def := range map[string]string{
		"process":  "process\ncwd: workspace\nprogram: go\ntimeout_seconds: 10",
		"workflow": "workflow\nselect: explicit\non_error: stop\nsteps:\n  - use: preflight",
		"prompt":   "prompt\ncwd: workspace\nterminal: separate",
		"internal": "internal\naction: create task\narguments:\n  title: Fixture",
	} {
		t.Run(name, func(t *testing.T) {
			if name == "prompt" {
				t.Setenv("PATH", t.TempDir())
			}
			m, _ := shortcutFixture(t)
			shortcutDefinition(t, m, name, def)
			shortcutSave(t, m, map[string]string{"workspace/" + name: "GA"})
			m.input(":", nil)
			d := m.modal
			m.input("down", nil)
			m.input("enter", nil)
			if m.modal == nil || m.modal == d {
				t.Fatal(d.lines, d.err)
			}
			title, kind := m.modal.title, m.modal.kind
			m.modal = nil
			m.input(":", nil)
			shortcutCtrl(m, 'g')
			shortcutCtrl(m, 'a')
			if m.modal == nil || m.modal.title != title || m.modal.kind != kind || m.job != nil {
				t.Fatal(m.modal)
			}
			m.modal = nil
			m.input(":", nil)
			shortcutCtrl(m, 'g')
			if err := os.Remove(filepath.Join(m.app.Home, "commands", name+".md")); err != nil {
				t.Fatal(err)
			}
			d = m.modal
			shortcutCtrl(m, 'a')
			if m.modal != d || d.err == "" {
				t.Fatal(m.modal)
			}
			m.input("esc", nil)
			m.input("end", nil)
			m.input("enter", nil)
			if m.page != "5" || m.modal != nil {
				t.Fatal(m.page, m.modal)
			}
		})
	}
}
