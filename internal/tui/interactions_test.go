package tui

import (
	tea "charm.land/bubbletea/v2"
	"context"
	"github.com/charmbracelet/x/ansi"
	"github.com/procris/ProjectHub/internal/application"
	. "github.com/procris/ProjectHub/internal/domain"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func size(m *Model, w, h int) { m.Update(tea.WindowSizeMsg{Width: w, Height: h}) }
func press(m *Model, keys ...string) tea.Cmd {
	var cmd tea.Cmd
	for _, k := range keys {
		code, ok := map[string]rune{"enter": tea.KeyEnter, "esc": tea.KeyEsc, "tab": tea.KeyTab, "down": tea.KeyDown, "up": tea.KeyUp, "right": tea.KeyRight, "end": tea.KeyEnd, "home": tea.KeyHome}[k]
		if ok {
			_, cmd = m.Update(tea.KeyPressMsg{Code: code})
			continue
		}
		if strings.HasPrefix(k, "ctrl+") {
			_, cmd = m.Update(tea.KeyPressMsg{Code: []rune(k)[5], Mod: tea.ModCtrl})
			continue
		}
		for _, r := range k {
			_, cmd = m.Update(tea.KeyPressMsg{Text: string(r), Code: r})
		}
	}
	return cmd
}
func view(m *Model) string { return ansi.Strip(m.View().Content) }
func testCatalog(n int) Catalog {
	c := Catalog{Checked: time.Unix(1, 0).UTC()}
	for i := range n {
		p := &Project{Stage: "active", Activity: c.Checked}
		p.ID = f("project-%d", i)
		p.Title = p.ID
		c.Projects = append(c.Projects, p)
	}
	return c
}
func withPendingRepo(c Catalog) Catalog {
	r := Repo{ID: "r", Title: "r", Ref: "refs/heads/main", Release: Policy{Enabled: true, Target: "production", Criterion: "deploy"}}
	r.State = "first_pending"
	c.Projects[0].Repos = []Repo{r}
	c.Projects[0].Explain()
	return c
}
func TestUI02(t *testing.T) {
	t.Setenv("TERM", "xterm-256color")
	t.Setenv("NO_COLOR", "")
	os.Unsetenv("NO_COLOR")
	m := New(withPendingRepo(testCatalog(2)))
	size(m, 120, 36)
	raw := m.View().Content
	for _, s := range []string{"48;2;120;222;187", "38;2;19;27;36", "38;2;69;81;105", "48;2;21;25;35"} {
		if !strings.Contains(raw, s) {
			t.Fatal(s)
		}
	}
	press(m, "down")
	if !strings.Contains(m.View().Content, "38;2;234;195;124") {
		t.Fatal("inactive row lost warning color")
	}
	press(m, "up")
	press(m, "enter", "2")
	body := view(m)
	for _, i := range []int{4, 16} {
		if !strings.Contains(strings.Split(m.View().Content, "\n")[i-1], "48;2;120;222;187") {
			t.Fatal(i)
		}
	}
	press(m, "T")
	if view(m) != body {
		t.Fatal("light")
	}
	press(m, "t")
	if m.View().Content != body {
		t.Fatal("mono")
	}
	press(m, "t")
	t.Setenv("NO_COLOR", "1")
	if m.View().Content != body {
		t.Fatal("NO_COLOR")
	}
}
func TestInvertedFocus(t *testing.T) {
	t.Setenv("TERM", "xterm-256color")
	t.Setenv("NO_COLOR", "")
	if err := os.Unsetenv("NO_COLOR"); err != nil {
		t.Fatal(err)
	}
	for theme, bg := range []string{"48;2;120;222;187", "48;2;0;119;99"} {
		m := New(testCatalog(2))
		m.theme = theme
		size(m, 80, 24)
		check := func(label string) {
			t.Helper()
			for _, line := range strings.Split(m.View().Content, "\n") {
				if before, _, found := strings.Cut(line, "▶ "+label); found {
					if i := strings.LastIndex(before, "\x1b["); i >= 0 && strings.Contains(before[i:], bg) {
						return
					}
				}
			}
			t.Fatalf("theme %d: missing focus on %q\n%s", theme, label, view(m))
		}
		check("project-0")
		press(m, "down")
		check("project-1")
		m.menu("Menu", []string{"First", "第二项"}, nil)
		m.modal.meta = map[int]int{1: 6}
		press(m, "down")
		check("第二项")
		m.form("Form", []string{"Name"}, []string{"Example"}, nil)
		check("Name")
		press(m, "tab")
		check("[Ctrl+S]")
		press(m, "tab")
		check("[Esc]")
		m.confirm("Confirm", "Continue?", nil)
		check("Back")
		press(m, "tab")
		check("Confirm")
	}
}
func TestUI03(t *testing.T) {
	m := New(testCatalog(5))
	p := m.C.Projects[0]
	p.Title = strings.Repeat("界е\u0301ящик", 22) + "\x1b[2J"
	p.Next = strings.Repeat("中", 70)
	for _, s := range [][2]int{{80, 24}, {89, 30}, {90, 30}, {100, 30}, {119, 36}, {120, 36}, {140, 45}, {160, 45}} {
		size(m, s[0], s[1])
		for _, k := range []string{"0", "enter", "2", "3", "7", "0"} {
			press(m, k)
			lines := strings.Split(view(m), "\n")
			if len(lines) != s[1] {
				t.Fatal(s)
			}
			for j, line := range lines {
				if width(line) != s[0] || strings.Contains(line, "\x1b") {
					t.Errorf("%v:%d width %d %q", s, j, width(line), line)
				}
			}
		}
	}
	press(m, "end")
	size(m, 60, 10)
	if !strings.Contains(view(m), "80") {
		t.Fatal("tiny")
	}
	size(m, 120, 36)
	if m.row != 4 {
		t.Fatal("focus")
	}
}
func TestCatalogListOnly(t *testing.T) {
	m := New(testCatalog(10))
	m.app.Config.View = "grid"
	m.applyAppearance()
	for _, w := range []int{80, 100, 120} {
		size(m, w, 24)
		press(m, "home", "down")
		before := view(m)
		press(m, "tab")
		if m.row != 1 || !strings.Contains(before, "Next step · ") || strings.Contains(before, "[Tab]") || view(m) != before {
			t.Fatal(view(m))
		}
	}
}
func TestUI05And06(t *testing.T) {
	m := New(testCatalog(6))
	size(m, 120, 36)
	press(m, "right", "/", "нет совпадений", "enter", "enter")
	if !strings.Contains(view(m), "No matches") || m.project != "" {
		t.Fatal(view(m))
	}
	press(m, "esc", "/", "project-0", "enter", "tab", "enter", "esc")
	if m.query != "project-0" {
		t.Fatal(m.position)
	}
	press(m, "esc", "n", "0r!q?тест")
	size(m, 80, 24)
	if m.modal.values()[0] != "0r!q?тест" || !strings.Contains(view(m), "тест") {
		t.Fatal(view(m))
	}
	press(m, "esc", "enter")
	if m.modal.values()[0] != "0r!q?тест" {
		t.Fatal("потерян ввод")
	}
	press(m, "esc", "tab", "enter")
	size(m, 120, 36)
	press(m, "tab")
	click := func(x, y int) {
		m.View()
		m.Update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
		m.Update(tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft})
	}
	point := mousePoint(t, m, "project-1")
	click(point.X, point.Y)
	if m.project != "project-1" {
		t.Fatal(m.position)
	}
	click(17, 3)
	if m.page != "2" {
		t.Fatal(m.position)
	}
	press(m, "!")
	click(1, 1)
	if m.modal == nil || m.page != "2" {
		t.Fatal("подложка")
	}
	press(m, "esc", "0")
	size(m, 90, 24)
	press(m, "end")
	point = mousePoint(t, m, "project-4")
	click(point.X, point.Y)
	if m.project != "project-4" {
		t.Fatal(m.position)
	}
	press(m, "0")
	m.C.Projects[4].Stage = "archived"
	press(m, "f", "end", "enter")
	if len(m.visible()) != 1 || m.visible()[0].ID != "project-4" {
		t.Fatal(m.position)
	}
}
func TestUI07(t *testing.T) {
	m := New(Catalog{Checked: time.Now()})
	size(m, 80, 24)
	m.busy = true
	if !strings.Contains(view(m), "Scanning") {
		t.Fatal(view(m))
	}
	m.generation = 3
	m.Update(snapshot{2, testCatalog(1)})
	if len(m.C.Projects) != 0 {
		t.Fatal("устаревший результат")
	}
	m.Update(snapshot{3, testCatalog(1)})
	press(m, "enter", "2")
	if !strings.Contains(view(m), "No tracked repositories") {
		t.Fatal(view(m))
	}
	press(m, "h")
	if !strings.Contains(view(m), "No records") {
		t.Fatal(view(m))
	}
	press(m, "esc", "?")
	if strings.Contains(view(m), "Kanban") {
		t.Fatal("будущая версия")
	}
}
func TestCreateAndConflict(t *testing.T) {
	a, e := application.New(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	if e = a.Init(); e != nil {
		t.Fatal(e)
	}
	ctx := context.Background()
	m := New(a.Scan(ctx, ""))
	m.app = a
	size(m, 80, 24)
	save := func() {
		t.Helper()
		cmd := press(m, "ctrl+s")
		if cmd == nil {
			t.Fatal(view(m))
		}
		m.Update(cmd())
		if m.modal != nil {
			t.Fatal(view(m))
		}
		m.Update(snapshot{m.generation, a.Scan(ctx, "")})
	}
	press(m, "n", "Проект")
	save()
	press(m, "enter", "3", "n", "Задача", "tab", "tab", "tab", "tab", "tab", "Описание", "enter", "- [ ] Принято")
	save()
	c := a.Scan(ctx, "")
	p := c.Projects[0]
	if len(p.Filter("")) != 1 || p.Tasks[0].Body != "Описание\n- [ ] Принято" {
		t.Fatal(p.Tasks)
	}
	press(m, "e", " черновик")
	task := p.Tasks[0]
	task.Title = "Извне"
	if e = a.Save(&task); e != nil {
		t.Fatal(e)
	}
	cmd := press(m, "ctrl+s")
	m.Update(cmd())
	if m.modal == nil || !strings.Contains(m.modal.err, "conflict") || !strings.Contains(m.modal.values()[0], "черновик") {
		t.Fatal(view(m))
	}
}

func TestRecordFromTUI(t *testing.T) {
	dir := t.TempDir()
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-c", "user.name=test", "-c", "user.email=test@example.invalid"}, args...)...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1")
		b, e := cmd.CombinedOutput()
		if e != nil {
			t.Fatalf("%v: %s", e, b)
		}
		return strings.TrimSpace(string(b))
	}
	git("init", "-b", "main")
	if e := os.WriteFile(filepath.Join(dir, "x"), []byte("x"), 0600); e != nil {
		t.Fatal(e)
	}
	git("add", "x")
	git("commit", "-m", "Релиз")
	sha := git("rev-parse", "HEAD")
	a, e := application.New(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	if e = a.Init(); e != nil {
		t.Fatal(e)
	}
	p := &Project{Stage: "active", Repos: []Repo{{Title: "Web", ID: "web", Ref: "refs/heads/main", Path: dir, Release: Policy{Enabled: true, Target: "production", Criterion: "deploy", Initial: "never"}}}}
	p.Doc = Doc{Schema: 1, Kind: "project", ID: "p"}
	p.Title = "Тест"
	p.Created = time.Now().UTC()
	p.Updated = p.Created
	if e = a.Save(p); e != nil {
		t.Fatal(e)
	}
	ctx := context.Background()
	m := New(a.Scan(ctx, ""))
	m.app = a
	size(m, 80, 24)
	if !strings.Contains(view(m), "first release") {
		t.Fatal(view(m))
	}
	apply := func(cmd tea.Cmd) {
		t.Helper()
		if cmd == nil {
			t.Fatal(view(m))
		}
		m.Update(cmd())
	}
	press(m, "enter", "enter", "R")
	if m.page != "2" || m.modal == nil {
		t.Fatal(view(m))
	}
	press(m, "esc")
	if m.modal != nil || len(a.Load().Find("p").Events) != 0 {
		t.Fatal("отмена")
	}
	apply(press(m, "r", "1.2", "ctrl+g", "ctrl+s"))
	if !strings.Contains(view(m), sha) || m.modal.kind != "confirm" || !strings.Contains(view(m), "Recording this release does not deploy anything") {
		t.Fatal(view(m))
	}
	press(m, "enter")
	if m.modal.kind != "form" {
		t.Fatal("по умолчанию возврат")
	}
	apply(press(m, "ctrl+s"))
	git("commit", "--allow-empty", "-m", "новая вершина")
	apply(press(m, "tab", "enter"))
	if len(a.Load().Find("p").Events) != 0 || m.modal == nil || m.modal.kind != "form" || m.modal.values()[2] != sha || m.modal.err == "" {
		t.Fatal("tip drift must preserve the reviewed SHA and require a new confirmation", view(m))
	}
	apply(press(m, "ctrl+s"))
	apply(press(m, "tab", "enter"))
	q := a.Load().Find("p")
	if len(q.Events) != 1 || q.Events[0].SHA != sha || q.Events[0].Version != "1.2" || q.Events[0].Repo != "web" {
		t.Fatal(q.Events)
	}
	m.Update(snapshot{m.generation, a.Scan(ctx, "")})
	m.Update(clearNotice(m.serial))
	if len(reasons(m.C)) != 0 || !strings.Contains(view(m), "1 / 1 current") {
		t.Fatal(view(m))
	}
	press(m, "7")
	if m.project != "p" || !strings.Contains(view(m), "1.2") {
		t.Fatal(view(m))
	}
	press(m, "1")
	if strings.Contains(view(m), "Needs attention") {
		t.Fatal(view(m))
	}
	press(m, "0")
	if !strings.Contains(view(m), "[!] 0") {
		t.Fatal(view(m))
	}
	apply(press(m, "enter", "2", "h", "v", "ошибка", "ctrl+s", "tab", "enter"))
	m.Update(snapshot{m.generation, a.Scan(ctx, "")})
	if len(reasons(m.C)) != 1 || !m.C.Find("p").Voided(q.Events[0].ID) {
		t.Fatal(view(m))
	}
}
