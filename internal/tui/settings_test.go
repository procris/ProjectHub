package tui

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/procris/ProjectHub/internal/application"
	"github.com/procris/ProjectHub/internal/i18n"
)

func TestSettingsAndRestart(t *testing.T) {
	defer i18n.Use(i18n.Current())
	home := t.TempDir()
	start := func() *Model {
		t.Helper()
		a, err := application.New(home)
		if err != nil {
			t.Fatal(err)
		}
		if err = a.Init(); err != nil {
			t.Fatal(err)
		}
		a.Configure()
		m := New(a.Scan(context.Background(), ""))
		m.app = a
		m.applyAppearance()
		size(m, 120, 36)
		return m
	}
	m := start()
	apply := func(cmd tea.Cmd) {
		t.Helper()
		if cmd == nil {
			t.Fatal(view(m))
		}
		m.Update(cmd())
		if m.modal != nil && m.modal.err != "" {
			t.Fatal(m.modal.err)
		}
		if m.busy {
			m.Update(snapshot{m.generation, m.app.Scan(m.ctx, "")})
		}
	}
	if !strings.Contains(view(m), "[S] Settings") || !strings.Contains(view(m), "Personal projects") {
		t.Fatal(view(m))
	}
	press(m, "s", "enter")
	if !strings.Contains(view(m), "Language packs") || !strings.Contains(view(m), "Русский") {
		t.Fatal(view(m))
	}
	apply(press(m, "down", "enter"))
	if !strings.Contains(view(m), "Создать проект") || !strings.Contains(view(m), "Личные проекты") {
		t.Fatal(view(m))
	}
	apply(press(m, "s", "down", "enter", "down", "enter"))
	apply(press(m, "s", "down", "down", "enter", "down", "enter"))
	press(m, "s", "down", "down", "down", "enter")
	m.modal.fields[0].input.SetValue("0")
	apply(press(m, "ctrl+s"))
	m = start()
	if !m.list || m.theme != 1 || m.timer() != nil || i18n.Current().Code != "ru" {
		t.Fatalf("settings lost: %+v", m.app.Config)
	}
	press(m, "s", "enter", "down", "enter")
	path := filepath.Join(t.TempDir(), "es.yaml")
	if err := os.WriteFile(path, []byte("code: es\nname: Español\nmessages:\n  '[S] Settings': '[S] Ajustes'\n"), 0600); err != nil {
		t.Fatal(err)
	}
	apply(press(m, path, "ctrl+s"))
	if !strings.Contains(view(m), "Español") {
		t.Fatal(view(m))
	}
	apply(press(m, "down", "enter"))
	m = start()
	if !strings.Contains(view(m), "[S] Ajustes") || !strings.Contains(view(m), "Create project") {
		t.Fatal(view(m))
	}
	apply(press(m, "s", "enter", "home", "enter"))
	if i18n.Current().Code != "en" {
		t.Fatal(view(m))
	}
}
