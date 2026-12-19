package tui

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/procris/ProjectHub/internal/application"
	"github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/portfolio"
	"github.com/procris/ProjectHub/internal/storage/markdown"
)

func TestCatalogQuitConfirmation(t *testing.T) {
	m := formsModel(t, testCatalog(1))
	for _, typed := range []bool{false, true} {
		if typed {
			typedAction(t, m, "quit")
		} else {
			press(m, "q")
		}
		if m.modal == nil || m.modal.kind != "confirm" || m.modal.idx != 0 {
			t.Fatal(view(m))
		}
		if cmd := press(m, "enter"); cmd != nil || m.modal != nil {
			t.Fatal("default choice must cancel")
		}
	}
	cmd := press(m, "q", "tab", "enter")
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Fatal("did not quit")
	}
}

func TestCatalogStackAndWrappedActions(t *testing.T) {
	m := formsModel(t, testCatalog(1))
	size(m, 80, 24)
	p := m.visible()[0]
	m.index.Rows = map[string][]portfolio.Evidence{p.ID: {{Kind: "language", Name: "java"}, {Kind: "language", Name: "java"}, {Kind: "framework", Name: "spring-boot"}}}
	for _, key := range []string{"", "enter"} {
		press(m, key)
		if !strings.Contains(view(m), "java, spring-boot") {
			t.Fatal(view(m))
		}
	}
	m.details("Repo", "Details")
	m.modal.hint = "Ctrl+D Diagnose · O Folder · E Edit · D Unlink · L All commits · 2 Releases"
	clicked := false
	m.modal.actions = map[string]func() tea.Cmd{"2": func() tea.Cmd { clicked = true; return nil }}
	formsClick(t, m, "2 Releases", "2 Releases")
	if !clicked {
		t.Fatal("wrapped action was not clickable")
	}
}

func TestDiscoveryNewProject(t *testing.T) {
	m := formsModel(t, testCatalog(1))
	c := application.Candidate{Title: "New", Selectable: true, Path: "root://code/new"}
	selected := map[string]application.Registration{}
	m.discoveryChoices(application.Discovery{Candidates: []application.Candidate{c}}, nil, selected, 0)
	press(m, "enter", "ctrl+g", "down", "enter")
	if m.modal.values()[0] != m.C.Projects[0].ID {
		t.Fatal(view(m))
	}
	press(m, "ctrl+g", "enter", "ctrl+s")
	if r := selected[c.Path]; r.Title != c.Title || !domain.ID(r.Project) || m.C.Find(r.Project) != nil {
		t.Fatal(r, view(m))
	}
}

func TestCatalogWorkspaceCommandRun(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("requires sh")
	}
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	for _, key := range []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_OBJECT_DIRECTORY"} {
		t.Setenv(key, "")
		if err := os.Unsetenv(key); err != nil {
			t.Fatal(err)
		}
	}
	m := formsModel(t, domain.Catalog{})
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(m.app.Init())
	press(m, "b")
	if m.modal.values()[cmdScope] != "workspace" || len(m.modal.fields[cmdScope].options) != 1 {
		t.Fatal(view(m))
	}
	m.modal.fields[cmdTitle].input.SetValue("Check")
	m.modal.fields[cmdProgram].input.SetValue("sh")
	m.modal.focus(cmdArgs)
	press(m, "enter")
	for _, arg := range []string{"check.sh", "${project.id}"} {
		press(m, "end", "enter")
		m.Update(tea.PasteMsg{Content: arg})
		press(m, "ctrl+s")
	}
	press(m, "esc")
	cmd := press(m, "ctrl+s")
	if cmd == nil {
		t.Fatal(view(m))
	}
	m.Update(cmd())
	path := filepath.Join(m.app.Home, "commands", "check.md")
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err, view(m))
	}
	dirs := map[string]string{}
	for _, id := range []string{"alpha", "beta", "other"} {
		dir := t.TempDir()
		dirs[id] = dir
		check(exec.Command("git", "init", "-b", "main", dir).Run())
		check(os.WriteFile(filepath.Join(dir, "check.sh"), []byte(`printf '%s' "$1" > result`), 0600))
		check(exec.Command("git", "-C", dir, "add", "check.sh").Run())
		check(exec.Command("git", "-C", dir, "-c", "user.name=test", "-c", "user.email=test@example.invalid", "commit", "-m", "base").Run())
		p := domain.Project{Doc: markdown.Fresh("project"), Title: id, Stage: "active", Repos: []domain.Repo{{ID: "api", Title: "API", Path: dir, Ref: "refs/heads/main"}}}
		p.ID, p.Created, p.Updated = id, time.Now(), time.Now()
		check(m.app.Save(&p))
	}
	m.C = m.app.Load()
	m.busy = false
	m.selectProjects()
	m.addProjects([]*domain.Project{m.C.Find("beta"), m.C.Find("alpha")})
	for i, p := range m.visible() {
		if p.ID == "other" {
			m.row = i
		}
	}
	press(m, "ctrl+p")
	if m.modal == nil || m.modal.palette == nil || len(m.modal.palette.visible) != 1 || m.modal.palette.visible[0].Key != "workspace/check" {
		t.Fatal(view(m))
	}
	press(m, "enter")
	for i, id := range []string{"beta", "alpha"} {
		if m.modal.fields[i].label != id {
			t.Fatal(view(m))
		}
		m.modal.fields[i].input.SetValue("api")
	}
	cmd = press(m, "ctrl+s")
	m.Update(cmd())
	cmd = press(m, "l")
	if cmd == nil {
		t.Fatal(view(m))
	}
	_, cmd = m.Update(cmd())
	for m.job != nil {
		if cmd == nil {
			t.Fatal(view(m))
		}
		_, cmd = m.Update(cmd())
	}
	for id, dir := range dirs {
		data, err := os.ReadFile(filepath.Join(dir, "result"))
		if id == "other" && os.IsNotExist(err) {
			continue
		}
		if err != nil || string(data) != id || id == "other" {
			t.Fatal(id, err, string(data), view(m))
		}
	}
}

func TestWorkspaceInternalTargets(t *testing.T) {
	m, p := shortcutFixture(t)
	m.home()
	other := *p
	other.Doc = markdown.Fresh("project")
	other.ID, other.Title = "second", "Second"
	if err := m.app.Save(&other); err != nil {
		t.Fatal(err)
	}
	m.C = m.app.Load()
	shortcutDefinition(t, m, "record", "internal\naction: create task\narguments:\n  title: 'Review ${project.id}'")
	m.selectProjects()
	m.addProjects([]*domain.Project{m.C.Find("demo"), m.C.Find("second")})
	press(m, "ctrl+p", "enter", "enter")
	for _, id := range []string{"demo", "second"} {
		if !strings.Contains(view(m), "Review "+id) {
			t.Fatal(view(m))
		}
		cmd := press(m, "l")
		if cmd == nil {
			t.Fatal(view(m))
		}
		m.Update(cmd())
		if len(m.app.Load().Find(id).Tasks) != 1 {
			t.Fatal(view(m))
		}
	}
}
