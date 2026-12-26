package tui

import (
	"compress/zlib"
	"crypto/sha1"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	. "github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/storage/markdown"
)

// Build a standalone, empty-tree fixture without running any Git writes.
func releaseFixture(t *testing.T) (*Model, string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("isolated PATH uses a Unix symlink")
	}
	git, err := exec.LookPath("git")
	if err != nil {
		t.Skip("Git unavailable")
	}
	home, bin := t.TempDir(), t.TempDir()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.Symlink(git, filepath.Join(bin, "git")))
	t.Setenv("HOME", home)
	t.Setenv("PATH", bin)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	if _, err := exec.LookPath("lstat"); err == nil {
		t.Fatal("unexpected lstat executable")
	}
	path := filepath.Join(home, "Проект A")
	write := func(name, text string) {
		file := filepath.Join(path, ".git", name)
		must(os.MkdirAll(filepath.Dir(file), 0700))
		must(os.WriteFile(file, []byte(text), 0600))
	}
	object := func(kind, text string) string {
		data := fmt.Sprintf("%s %d\x00%s", kind, len(text), text)
		id := fmt.Sprintf("%x", sha1.Sum([]byte(data)))
		var buf strings.Builder
		w := zlib.NewWriter(&buf)
		_, err := w.Write([]byte(data))
		must(err)
		must(w.Close())
		write("objects/"+id[:2]+"/"+id[2:], buf.String())
		return id
	}
	person := "Fixture <fixture@example.org> 1700000000 +0000\n"
	tip := object("commit", "tree "+object("tree", "")+"\nauthor "+person+"committer "+person+"\nFirst\n")
	write("refs/heads/main", tip+"\n")
	write("HEAD", "ref: refs/heads/main\n")
	m := formsModel(t, Catalog{})
	must(m.app.Init())
	now := time.Now().UTC()
	r := Repo{ID: markdown.Fresh("repo").ID, Title: "Fixture", Path: path, Ref: "refs/heads/main", Release: Policy{Enabled: true, Target: "production", Criterion: "deploy"}}
	p := Project{Meta: Meta{Doc: markdown.Fresh("project"), Title: "Release fixture", Created: now, Updated: now}, Stage: "active", Repos: []Repo{r}}
	must(m.app.Save(&p))
	m.C = m.app.Scan(t.Context(), "")
	press(m, "enter", "2", "r", "ctrl+g")
	if m.modal == nil || m.modal.values()[2] != tip {
		t.Fatal(view(m))
	}
	m.modal.fields[1].input.SetValue("v1")
	m.modal.fields[4].input.SetValue("https://example.org/build")
	m.modal.fields[5].input.SetValue("first\nrelease")
	return m, path
}

func releaseReview(t *testing.T, m *Model) {
	t.Helper()
	cmd := press(m, "ctrl+s")
	if cmd == nil {
		t.Fatal(view(m))
	}
	m.Update(cmd())
	if m.modal.kind != "confirm" {
		t.Fatal(m.modal.err)
	}
}

func releaseConfirm(t *testing.T, m *Model) {
	t.Helper()
	cmd := press(m, "tab", "enter")
	if cmd == nil || press(m, "enter") != nil {
		t.Fatal("expected one submission")
	}
	m.Update(cmd())
}

func TestH01ManualReleaseNoLstat(t *testing.T) {
	m, _ := releaseFixture(t)
	want := m.modal.values()
	releaseReview(t, m)
	releaseConfirm(t, m)
	if m.modal != nil {
		t.Fatal(m.modal.err)
	}
	c := m.app.Scan(t.Context(), "")
	r := tracked(c.Find(m.project))[0]
	if r.Last.SHA != want[2] || r.Last.Version != want[1] || !r.Current() {
		t.Fatal(r.State, r.Problem, r.Last.ID)
	}
}

func TestReleaseDefaults(t *testing.T) {
	m, _ := releaseFixture(t)
	m.modal.fields[1].input.SetValue("0.3.1")
	releaseReview(t, m)
	releaseConfirm(t, m)
	m.C = m.app.Scan(t.Context(), "")
	press(m, "r")
	d := m.modal
	if d == nil || d.kind != "form" || d.idx != 1 || d.values()[1] != "0.3.2" || d.dirty() {
		t.Fatal(view(m))
	}
	d.fields[1].input.SetValue("0.4.0")
	m.Update(press(m, "ctrl+r")())
	if m.modal != d || d.values()[1] != "0.4.0" {
		t.Fatal(view(m))
	}
	p := m.C.Find(m.project)
	m.newPlan(p)
	if got, want := m.modal.values()[1], p.Repos[0].ID+"/default"; got != want {
		t.Fatal(got, want)
	}
}

func TestReleaseVersionPerTarget(t *testing.T) {
	c := withPendingRepo(testCatalog(1))
	p := c.Projects[0]
	first := p.Repos[0]
	first.Release.Target, first.Last.Version = "prod", "v2.1.9"
	other := first
	other.Release.Target, other.Last.Version = "test", "1.0.0"
	p.Streams = []Repo{first, other}
	m := formsModel(t, c)
	m.release(p, first)
	if got := m.modal.values()[1]; got != "v2.1.10" {
		t.Fatal(got)
	}
	press(m, "right")
	if got := m.modal.values()[1]; got != "1.0.1" {
		t.Fatal(got)
	}
	m.modal.fields[1].input.SetValue("custom")
	press(m, "right")
	if got := m.modal.values()[1]; got != "custom" {
		t.Fatal(got)
	}
	for _, v := range []string{"", "release-42", "1.2.3-beta"} {
		first.Last.Version = v
		if got := releaseVersion(first); got != "" {
			t.Fatal(v, got)
		}
	}
}

func TestDesktopReleaseWithoutLink(t *testing.T) {
	m, _ := releaseFixture(t)
	q := clone(m.C.Find(m.project))
	q.Repos[0].Release = Policy{Enabled: true, Target: "сборка", Criterion: "package"}
	if err := m.app.Save(&q); err != nil {
		t.Fatal(err)
	}
	m.Update(press(m, "ctrl+r")())
	d := m.modal
	if opts := d.fields[0].options; len(opts) != 1 || opts[0].id != "сборка" {
		t.Fatal(view(m))
	}
	d.focus(0)
	press(m, "unknown", "esc")
	if m.modal != d || d.values()[0] != "сборка" {
		t.Fatal(view(m))
	}
	d.fields[4].input.SetValue("file:///build")
	if press(m, "ctrl+s") != nil || d.idx != 4 || d.err == "" {
		t.Fatal(view(m))
	}
	d.fields[4].input.SetValue("")
	releaseReview(t, m)
	releaseConfirm(t, m)
	p := m.app.Load().Find(m.project)
	if len(p.Events) != 1 || p.Events[0].Evidence != "" || p.Events[0].Target != "сборка" || p.Events[0].Criterion != "package" {
		t.Fatal(p.Events, view(m))
	}
}

func TestPlanConfiguredTargets(t *testing.T) {
	c := withPendingRepo(testCatalog(1))
	p := c.Projects[0]
	p.Repos[0].Release.Target = "сборка"
	other := p.Repos[0]
	other.ID, other.Release.Target = "web", "site"
	p.Repos = append(p.Repos, other)
	m := formsModel(t, c)
	m.newPlan(p)
	if got := m.modal.values(); got[0] != "сборка" || got[1] != "r/default" {
		t.Fatal(got)
	}
	press(m, "right")
	if got := m.modal.values(); got[0] != "site" || got[1] != "web/default" {
		t.Fatal(got)
	}
}

func TestReleaseTargetSwitch(t *testing.T) {
	m, _ := releaseFixture(t)
	q := clone(m.C.Find(m.project))
	q.Repos[0].Components = []Component{{ID: "desktop", Targets: []Target{{ID: "stable", Criterion: "deploy"}, {ID: "stable", Criterion: "package"}, {ID: "beta", Criterion: "package"}}}}
	if err := m.app.Save(&q); err != nil {
		t.Fatal(err)
	}
	m.Update(press(m, "ctrl+r")())
	d := m.modal
	if len(d.fields[0].options) != 3 {
		t.Fatal(view(m))
	}
	d.focus(0)
	press(m, "enter", "down", "enter")
	d.fields[4].input.SetValue("  ")
	releaseReview(t, m)
	releaseConfirm(t, m)
	p := m.app.Load().Find(m.project)
	if len(p.Events) != 1 || p.Events[0].Target != "stable" || p.Events[0].Criterion != "package" || p.Events[0].Component != "desktop" {
		t.Fatal(p.Events, view(m))
	}
}

func TestH05ReleaseWriteRetry(t *testing.T) {
	m, _ := releaseFixture(t)
	d, want := m.modal, m.modal.values()
	releaseReview(t, m)
	dst := filepath.Join(m.app.Home, "projects", m.project, "releases")
	if err := os.Remove(dst); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst, nil, 0600); err != nil {
		t.Fatal(err)
	}
	releaseConfirm(t, m)
	if m.modal != d || d.err == "" || !slices.Equal(d.values(), want) {
		t.Fatal("failed publication lost draft")
	}
	if err := os.Remove(dst); err != nil {
		t.Fatal(err)
	}
	releaseReview(t, m)
	releaseConfirm(t, m)
	files, err := os.ReadDir(dst)
	if err != nil || len(files) != 1 || m.modal != nil {
		t.Fatal("retry", len(files), err)
	}
}

func TestH06ReleaseDriftAndReselection(t *testing.T) {
	m, _ := releaseFixture(t)
	d, want := m.modal, m.modal.values()
	releaseReview(t, m)
	q := clone(m.C.Find(m.project))
	q.Title = "Changed project"
	if err := m.app.Save(&q); err != nil {
		t.Fatal(err)
	}
	releaseConfirm(t, m)
	if m.modal != d || d.err == "" {
		t.Fatal("stale confirmation accepted")
	}
	m.Update(press(m, "ctrl+r")())
	if m.modal != d || !slices.Equal(want, d.values()) {
		t.Fatal("stream reselection lost draft")
	}
	releaseReview(t, m)
	releaseConfirm(t, m)
	if m.modal != nil {
		t.Fatal(m.modal.err)
	}
}

func TestH07ReleaseDiagnosisAndRepair(t *testing.T) {
	m, path := releaseFixture(t)
	d, want := m.modal, m.modal.values()
	stale := snapshot{m.generation, m.C}
	if err := os.Rename(path, path+" new"); err != nil {
		t.Fatal(err)
	}
	m.Update(press(m, "ctrl+s")())
	if d.err == "" || state(tracked(m.C.Find(m.project))[0]) != "No confirmed release" {
		t.Fatal("missing comparison failure")
	}
	press(m, "ctrl+d", "e")
	m.modal.fields[1].input.SetValue(path + " new")
	_, refresh := m.Update(press(m, "ctrl+s")())
	m.Update(refresh())
	m.Update(stale)
	if m.modal != d || !slices.Equal(want, d.values()) || tracked(m.C.Find(m.project))[0].Path != path+" new" {
		t.Fatal("repair lost draft or accepted stale scan")
	}
	releaseReview(t, m)
	releaseConfirm(t, m)
	if m.modal != nil {
		t.Fatal(m.modal.err)
	}
	if err := os.Rename(path+" new", path); err != nil {
		t.Fatal(err)
	}
	m.C = m.app.Scan(t.Context(), "")
	r := tracked(m.C.Find(m.project))[0]
	for _, text := range []string{"Recorded · comparison unavailable", Short(want[2]), "v1", r.Problem} {
		if text == "" || !strings.Contains(view(m), text) {
			t.Fatal(text, view(m))
		}
	}
	press(m, "d")
	if !strings.Contains(strings.Join(m.modal.lines, "\n"), path+" new") {
		t.Fatal("missing local diagnostic")
	}
}
