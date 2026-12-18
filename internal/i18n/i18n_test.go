package i18n

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLanguagePacks(t *testing.T) {
	t.Setenv("LANG", "ru_RU.UTF-8")
	if Current().Code != "en" {
		t.Fatal(Current().Code)
	}
	defer Use(Current())
	home := t.TempDir()
	packs, problems := Load(home)
	if len(problems) != 0 || len(packs) != 2 {
		t.Fatal(problems)
	}
	if err := Select(packs, "ru"); err != nil {
		t.Fatal(err)
	}
	for n, want := range map[int]string{1: "1 задача", 2: "2 задачи", 5: "5 задач", 11: "11 задач", 21: "21 задача"} {
		if Count(n, "task", "tasks") != want {
			t.Error(n)
		}
	}
	if T("Settings") != "Настройки" || Count(21, "task", "tasks") != "21 задача" || Count(12, "task", "tasks") != "12 задач" || Count(3, "task", "tasks") != "3 задачи" {
		t.Fatal("Russian translation or plural rule")
	}
	if err := Select(packs, "missing"); err == nil || T("Settings") != "Settings" || Count(21, "task", "tasks") != "21 tasks" {
		t.Fatal("English fallback")
	}
	source := filepath.Join(t.TempDir(), "de.yaml")
	if err := os.WriteFile(source, []byte("code: de\nname: Deutsch\nmessages:\n  Settings: Einstellungen\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := Install(home, source); err != nil {
		t.Fatal(err)
	}
	if err := Install(home, source); err == nil {
		t.Fatal("overwritten pack")
	}
	if err := os.WriteFile(filepath.Join(home, "languages", "fr.yaml"), []byte("code: fr\nname: French\nmessages: {Help: '%s'}"), 0600); err != nil {
		t.Fatal(err)
	}
	packs, problems = Load(home)
	if len(problems) != 1 || len(packs) != 3 {
		t.Fatal(problems)
	}
	if err := Select(packs, "de"); err != nil || T("Settings") != "Einstellungen" || T("Help") != "Help" {
		t.Fatal("external language and key fallback", err)
	}
}

func TestRejectInvalidPack(t *testing.T) {
	for _, s := range []string{
		"code: en\nname: wrong\nmessages: {Help: A}",
		"code: fr\nname: F\nmessages: {Help: A, Help: B}",
		"code: fr\nname: F\nmessages: {Help: \"\\x1b[31m\"}",
		"code: fr\nname: F\nmessages: {'%d': '%9999999d'}",
		"code: fr\nname: F\nmessages: {Help: A}\n---\ncode: en",
	} {
		if _, err := parse("fr", []byte(s)); err == nil {
			t.Errorf("accepted: %s", s)
		}
	}
}
