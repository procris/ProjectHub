package cli

import (
	"bytes"
	"context"
	"github.com/procris/ProjectHub/internal/i18n"
	"strings"
	"testing"
)

func TestLocalizedCLI(t *testing.T) {
	defer i18n.Use(i18n.Current())
	a := fixture(t)
	cfg, err := a.Settings()
	if err != nil {
		t.Fatal(err)
	}
	cfg.Language = "ru"
	if err = a.Save(&cfg); err != nil {
		t.Fatal(err)
	}
	if s := run(t, a, 0, "--help"); !strings.Contains(s, "Создать каталог") {
		t.Fatal(s)
	}
	var out, stderr bytes.Buffer
	if code := Run(context.Background(), []string{"--home", a.Home, "unknown"}, &out, &stderr, nil); code != 2 || !strings.Contains(stderr.String(), "Неизвестная команда") {
		t.Fatal(code, stderr.String())
	}
	if s := run(t, a, 0, "check", "--json"); !strings.Contains(s, `"project`) || !strings.Contains(s, `"title":"Проект"`) {
		t.Fatal(s)
	}
	b := fixture(t)
	if s := run(t, b, 0, "--help"); !strings.Contains(s, "Create workspace") {
		t.Fatal(s)
	}
}
