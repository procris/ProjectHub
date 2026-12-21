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
	"github.com/procris/ProjectHub/internal/i18n"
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

func TestDiscoveryAddOnlySelected(t *testing.T) {
	defer i18n.Use(i18n.Current())
	packs, _ := i18n.Load(t.TempDir())
	if err := i18n.Select(packs, "ru"); err != nil {
		t.Fatal(err)
	}
	m := formsModel(t, domain.Catalog{})
	size(m, 80, 24)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(m.app.Init())
	root := t.TempDir()
	machine := m.app.Load().Machine
	machine.Roots = map[string]string{"src": root}
	check(m.app.Save(&machine))
	for _, name := range []string{"alpha", "bravo", "charlie", "delta", "echo"} {
		dir := filepath.Join(root, name)
		check(os.Mkdir(dir, 0700))
		check(os.WriteFile(filepath.Join(dir, "package.json"), []byte(`{"name":"demo"}`), 0600))
	}
	m.C = m.app.Load()
	plan, err := m.app.Discover(t.Context(), []string{"src"}, 8, nil)
	check(err)
	if len(plan.Candidates) != 5 {
		t.Fatal(plan.Lines)
	}
	selected := map[string]application.Registration{}
	m.discoveryChoices(plan, nil, selected, 2)
	press(m, "enter", "ctrl+g", "enter")
	m.modal.fields[1].input.SetValue("Мой проект")
	press(m, "ctrl+s", "end")
	t.Setenv("TERM", "xterm-256color")
	t.Setenv("NO_COLOR", "1")
	if !strings.Contains(m.View().Content, "✓ Мой проект") {
		t.Fatal(view(m))
	}
	check(os.Unsetenv("NO_COLOR"))
	if !strings.Contains(m.View().Content, "48;2;203;212;228") {
		t.Fatal("missing selected project highlight")
	}
	if !strings.Contains(view(m), "✓ Мой проект") || m.modal.emphasis[2] == 0 || m.modal.lines[m.modal.idx] != "Добавить проекты" {
		t.Fatal(view(m))
	}
	press(m, "up", "enter")
	scan := strings.Join(m.modal.lines, "\n")
	if !strings.Contains(scan, plan.Candidates[4].Path) || strings.Contains(scan, "suggested") || strings.Contains(scan, "MANIFEST") {
		t.Fatal(scan)
	}
	press(m, "esc", "end", "enter")
	if !strings.Contains(m.View().Content, "48;2;203;212;228") {
		t.Fatal("missing confirmation highlight")
	}
	summary := strings.Join(m.modal.lines, "\n")
	if m.modal.kind != "confirm" || m.modal.emphasis[0] != width("Мой проект") || strings.Count(summary, "root://") != 1 || !strings.Contains(summary, plan.Candidates[2].Path) || strings.Contains(summary, "repo-") {
		t.Fatal(view(m))
	}
	press(m, "esc", "home", "down", "down", "enter", "ctrl+d", "end", "enter")
	if len(selected) != 0 || m.modal.kind != "menu" || m.modal.err == "" {
		t.Fatal(view(m))
	}
	press(m, "home", "down", "down", "enter", "ctrl+g", "enter", "ctrl+s", "end", "enter")
	cmd := press(m, "tab", "enter")
	if cmd == nil {
		t.Fatal(view(m))
	}
	m.Update(cmd())
	m.C = m.app.Scan(t.Context(), "")
	projects := m.C.Projects
	if len(projects) != 1 || len(projects[0].Active()) != 1 || len(projects[0].Resources) != 0 || projects[0].Repos[0].Path != plan.Candidates[2].Path {
		t.Fatal(view(m))
	}
	repo := projects[0].Repos[0]
	if !repo.Unversioned || repo.Problem != "" || repo.Dir == "" || len(m.C.Diagnostics) > 0 {
		t.Fatal(repo, m.C.Diagnostics)
	}
	m.Update(m.refreshIndex(true)())
	press(m, "enter", "g1")
	if !strings.Contains(view(m), "Без Git") || !strings.Contains(view(m), "javascript") {
		t.Fatal(view(m))
	}
	press(m, "enter")
	if !strings.Contains(view(m), repo.Path) {
		t.Fatal(view(m))
	}
}

func TestLinkPreviouslyDiscoveredDirectory(t *testing.T) {
	m, p := shortcutFixture(t)
	dir := t.TempDir()
	p.Resources = []domain.Resource{{ID: "repo-old", Type: "directory", Title: "Legacy folder", Path: dir}}
	if err := m.app.Save(p); err != nil {
		t.Fatal(err)
	}
	m.C = m.app.Scan(t.Context(), "")
	m.home()
	press(m, "enter", "g2", "enter", "r")
	if m.modal == nil || m.modal.kind != "form" || m.modal.values()[1] != dir || m.modal.values()[2] != "" {
		t.Fatal(view(m))
	}
	cmd := press(m, "ctrl+s")
	if cmd == nil {
		t.Fatal(view(m))
	}
	m.Update(cmd())
	got := m.app.Load().Find(p.ID)
	if got == nil || len(got.Active()) != 1 || !got.Repos[0].Unversioned || got.Repos[0].Path != dir || len(got.Docs()) != 1 {
		t.Fatal(got)
	}
	m.editRepo(got, &got.Repos[0])
	m.modal.fields[2].input.SetValue("refs/heads/trunk")
	cmd = press(m, "ctrl+s")
	if cmd == nil {
		t.Fatal(view(m))
	}
	m.Update(cmd())
	got = m.app.Load().Find(p.ID)
	if got == nil || len(got.Repos) != 1 || got.Repos[0].Unversioned || got.Repos[0].Ref != "refs/heads/trunk" {
		t.Fatal(got, m.app.Load().Diagnostics)
	}
}

func TestDiscoveryLinksGitRootWithManifest(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("requires git")
	}
	m := formsModel(t, domain.Catalog{})
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(m.app.Init())
	root := t.TempDir()
	machine := m.app.Load().Machine
	machine.Roots = map[string]string{"src": root}
	check(m.app.Save(&machine))
	dir := filepath.Join(root, "desktop")
	for _, folder := range []string{".git/refs/heads", ".git/objects", "app"} {
		check(os.MkdirAll(filepath.Join(dir, folder), 0700))
	}
	check(os.WriteFile(filepath.Join(dir, ".git", "HEAD"), []byte("ref: refs/heads/trunk\n"), 0600))
	check(os.WriteFile(filepath.Join(dir, "app", "go.mod"), []byte("module example.org/app\n"), 0600))
	m.C = m.app.Load()
	plan, err := m.app.Discover(t.Context(), []string{"src"}, 8, nil)
	check(err)
	if len(plan.Candidates) != 1 || !plan.Candidates[0].Selectable {
		t.Fatal(plan.Lines)
	}
	m.discoveryChoices(plan, nil, map[string]application.Registration{}, 0)
	cmd := press(m, "enter", "ctrl+g", "enter", "ctrl+s", "end", "enter", "tab", "enter")
	if cmd == nil {
		t.Fatal(view(m))
	}
	m.Update(cmd())
	m.C = m.app.Scan(t.Context(), "")
	if len(m.C.Projects) != 1 || len(m.C.Projects[0].Active()) != 1 {
		t.Fatal(m.C.Diagnostics, view(m))
	}
	r := m.C.Projects[0].Repos[0]
	if r.Unversioned || r.Ref != "refs/heads/trunk" || r.Path != "root://src/desktop" || !r.StatusOK {
		t.Fatal(r)
	}
	press(m, "enter", "g1")
	if !strings.Contains(view(m), "Git · trunk") {
		t.Fatal(view(m))
	}
}

func TestDiscoveryGroupSummary(t *testing.T) {
	plan := application.Discovery{Candidates: []application.Candidate{
		{Path: "root://src/web", Languages: []string{"javascript", "typescript"}},
		{Path: "root://src/api", Languages: []string{"go"}},
	}, Hashes: map[string]string{"shop": "private-hash"}}
	lines, names := registrationSummary(plan, []application.Registration{
		{Project: "shop", Title: "Shop", Path: plan.Candidates[0].Path},
		{Project: "shop", Title: "Shop", Path: plan.Candidates[1].Path},
	})
	text := strings.Join(lines, "\n")
	if len(names) != 1 || strings.Count(text, "Shop") != 1 || strings.Count(text, "root://") != 2 || !strings.Contains(text, "javascript, typescript") || strings.Contains(text, "private-hash") {
		t.Fatal(text)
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
