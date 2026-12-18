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
	press(m, "enter")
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
