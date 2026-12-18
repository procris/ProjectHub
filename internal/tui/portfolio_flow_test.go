package tui

import (
	"bytes"
	"encoding/json"
	"github.com/procris/ProjectHub/internal/application"
	"github.com/procris/ProjectHub/internal/backlog"
	"github.com/procris/ProjectHub/internal/cli"
	. "github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/portfolio"
	"github.com/procris/ProjectHub/internal/storage/markdown"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPortfolioFlow(t *testing.T) {
	check := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	app, e := application.New(t.TempDir())
	check(e)
	check(app.Init())
	root := t.TempDir()
	for _, name := range []string{"backend", "frontend"} {
		dir := filepath.Join(root, name)
		check(os.Mkdir(dir, 0700))
		git := func(args ...string) {
			t.Helper()
			cmd := exec.Command("git", args...)
			cmd.Dir = dir
			cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1")
			if b, e := cmd.CombinedOutput(); e != nil {
				t.Fatal(e, string(b))
			}
		}
		git("init", "-b", "main")
		if name == "backend" {
			check(os.WriteFile(filepath.Join(dir, "pom.xml"), []byte(`<project><parent><groupId>org.springframework.boot</groupId><artifactId>spring-boot-starter-parent</artifactId><version>3.2.5</version></parent></project>`), 0600))
		} else {
			check(os.WriteFile(filepath.Join(dir, "package.json"), []byte(`{"name":"web"}`), 0600))
		}
		git("add", ".")
		git("-c", "user.name=Fixture", "-c", "user.email=test@example.invalid", "commit", "-m", "fixture")
	}
	machine := app.Load().Machine
	machine.Roots = map[string]string{"work": root}
	check(app.Save(&machine))
	call := func(want int, args ...string) []byte {
		t.Helper()
		var out, diag bytes.Buffer
		if code := cli.Run(t.Context(), append([]string{"--home", app.Home}, args...), &out, &diag, nil); code != want {
			t.Fatal(args, code, diag.String(), out.String())
		}
		if want != 2 && (!json.Valid(out.Bytes()) || strings.Contains(out.String(), root)) {
			t.Fatal(out.String())
		}
		return out.Bytes()
	}
	call(0, "discover", "--root", "work", "--root", "work", "--json")
	call(2, "discover", "--root", "missing", "--json")
	m := New(app.Load())
	m.app = app
	size(m, 80, 24)
	press(m, "x", "down", "down", "down", "down", "enter")
	scan := press(m, "ctrl+s")
	press(m, "esc")
	m.Update(scan())
	if len(app.Load().Projects) > 0 || m.modal.kind != "form" {
		t.Fatal("cancel")
	}
	m.Update(press(m, "ctrl+s")())
	for i, name := range []string{"backend", "frontend"} {
		if i > 0 {
			press(m, "down")
		}
		press(m, "enter")
		if len(m.modal.fields) != 5 {
			t.Fatal(m.modal)
		}
		m.modal.fields[0].input.SetValue("shop")
		m.modal.fields[1].input.SetValue("Shop")
		m.modal.fields[4].input.SetValue(name)
		press(m, "ctrl+s")
	}
	m.Update(press(m, "end", "enter", "tab", "enter")())
	p := app.Load().Find("shop")
	if p == nil || len(p.Repos) != 2 {
		t.Fatal("publication", m.modal)
	}
	now := time.Now().UTC()
	task := Task{Meta: Meta{Doc: markdown.Fresh("task"), Title: "Finish order", Created: now, Updated: now}, Project: p.ID, Priority: "normal", Status: "doing"}
	check(app.Save(&task))
	m = New(app.Load())
	m.app = app
	size(m, 120, 36)
	m.Update(m.refreshIndex(true)())
	raw := "framework:spring-boot version:3.x"
	press(m, "/", raw, "enter")
	var report portfolio.Report
	check(json.Unmarshal(call(0, "search", raw, "--json"), &report))
	if report.Count != 1 || Seal(report) != Seal(m.report()) || report.Results[0].Repos[0] != "backend" {
		t.Fatal(report, m.report())
	}
	press(m, "w", "enter")
	if !strings.Contains(view(m), "pom.xml") {
		t.Fatal(view(m))
	}
	press(m, "esc", "esc")
	if !bytes.Contains(call(0, "resume", "--project", "shop", "--json"), []byte(task.ID)) {
		t.Fatal("task")
	}
	m.Update(press(m, "u")())
	press(m, "enter")
	if !strings.Contains(view(m), task.Title) {
		t.Fatal(view(m))
	}
	press(m, "esc", "esc")
	source := t.TempDir()
	dest := filepath.Join(t.TempDir(), "new")
	check(os.Mkdir(filepath.Join(source, "tasks"), 0700))
	check(os.WriteFile(filepath.Join(source, "tasks", "one.md"), []byte("---\nid: T-1\ntitle: First\nstatus: To Do\n---\nBody\n"), 0600))
	for _, result := range []string{"new", "unchanged"} {
		var plan backlog.Plan
		check(json.Unmarshal(call(0, "import", "backlog", "--source", source, "--destination", dest, "--json"), &plan))
		if plan.Counts[result] != 1 {
			t.Fatal(plan)
		}
		m.importForm()
		m.modal.fields[0].input.SetValue(source)
		m.modal.fields[1].input.SetValue(dest)
		m.Update(press(m, "ctrl+s")())
		m.Update(press(m, "enter", "tab", "enter")())
		press(m, "esc")
		imported := markdown.Store{Home: dest, Machine: app.Machine}.Load()
		if len(imported.Projects) != 1 || len(imported.Projects[0].Tasks) != 1 || m.query != raw || m.visible()[0].ID != "shop" {
			t.Fatal(imported.Diagnostics, m.position)
		}
	}
	call(2, "import", "backlog", "--source", source, "--destination", app.Home, "--json")
	call(2, "resume", "--project", "missing", "--json")
}
