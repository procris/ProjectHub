package cli

import (
	"bytes"
	tea "charm.land/bubbletea/v2"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"github.com/procris/ProjectHub/internal/application"
	. "github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/gitcli"
	"github.com/procris/ProjectHub/internal/tui"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=Fixture", "-c", "user.email=test@example.invalid", "-c", "commit.gpgsign=false", "-c", "core.autocrlf=false"}, args...)...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1", "GIT_OPTIONAL_LOCKS=0")
	b, e := cmd.CombinedOutput()
	if e != nil {
		t.Fatalf("git %v: %s %v", args, b, e)
	}
	return strings.TrimSpace(string(b))
}
func repo(t *testing.T, name string) string {
	d := filepath.Join(t.TempDir(), name+" Проект")
	if e := os.Mkdir(d, 0700); e != nil {
		t.Fatal(e)
	}
	git(t, d, "init", "-b", "main")
	return d
}
func put(t *testing.T, path, s string) {
	t.Helper()
	if e := os.WriteFile(path, []byte(s), 0600); e != nil {
		t.Fatal(e)
	}
}
func commit(t *testing.T, d, s string) string {
	put(t, filepath.Join(d, "тест файл"), s)
	git(t, d, "add", ".")
	git(t, d, "commit", "-m", s)
	return git(t, d, "rev-parse", "HEAD")
}
func fingerprint(t *testing.T, d string) string {
	var b bytes.Buffer
	for _, name := range []string{".git/HEAD", ".git/index", "тест файл"} {
		raw, e := os.ReadFile(filepath.Join(d, name))
		if e != nil {
			t.Fatal(e)
		}
		b.Write(raw)
	}
	b.WriteString(git(t, d, "show-ref"))
	b.WriteString(git(t, d, "status", "--porcelain=v2", "-z"))
	return fmt.Sprintf("%x", sha256.Sum256(b.Bytes()))
}
func fixture(t *testing.T, dirs ...string) application.App {
	a, e := application.New(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	if e = a.Init(); e != nil {
		t.Fatal(e)
	}
	p := &Project{Stage: "active"}
	p.Doc = Doc{Schema: 1, Kind: "project", ID: "test"}
	p.Title = "Проект"
	p.Created = time.Now().UTC()
	p.Updated = p.Created
	for i, dir := range dirs {
		p.Repos = append(p.Repos, Repo{ID: []string{"web", "api"}[i], Title: []string{"Web", "API"}[i], Path: dir, Ref: "refs/heads/main", Release: Policy{Enabled: true, Target: "production", Criterion: "deploy"}})
	}
	if e = a.Save(p); e != nil {
		t.Fatal(e)
	}
	return a
}
func run(t *testing.T, a application.App, want int, args ...string) string {
	t.Helper()
	var out, err bytes.Buffer
	code := Run(context.Background(), append([]string{"--home", a.Home}, args...), &out, &err, nil)
	if code != want {
		t.Fatalf("%v: %d want %d %s %s", args, code, want, err.String(), out.String())
	}
	return strings.TrimSpace(out.String())
}
func recordArgs(id, version, sha string, day int) []string {
	return []string{"release", "record", "--project", "test", "--repo", id, "--version", version, "--target", "production", "--sha", sha, "--released-at", fmt.Sprintf("2025-01-%02dT10:00:00Z", day), "--confirm"}
}
func TestPartialReleaseLifecycle(t *testing.T) {
	web, api := repo(t, "web"), repo(t, "api")
	w1, a1 := commit(t, web, "W1"), commit(t, api, "A1")
	a := fixture(t, web, api)
	fp := func() string { return fingerprint(t, web) + fingerprint(t, api) }
	call := func(code int, args ...string) string {
		t.Helper()
		before := fp()
		out := run(t, a, code, args...)
		if fp() != before {
			t.Fatal("Git изменён")
		}
		return out
	}
	check := func(want ...string) string {
		t.Helper()
		code := 0
		if len(want) > 0 {
			code = 1
		}
		s := call(code, "check", "--json")
		var v struct {
			Schema   int
			Projects []struct{ Reasons []Reason }
		}
		if e := json.Unmarshal([]byte(s), &v); e != nil || v.Schema != 1 || len(v.Projects) != 1 {
			t.Fatal(s)
		}
		rs := v.Projects[0].Reasons
		if len(rs) != len(want) {
			t.Fatalf("want %v, got %s", want, s)
		}
		for i, k := range want {
			if rs[i].Code != k || rs[i].Action == "" || rs[i].Facts == nil {
				t.Fatal(s)
			}
		}
		before := fp()
		c := a.Scan(context.Background(), "")
		m := tui.New(c)
		m.Update(tea.WindowSizeMsg{Width: 120, Height: 36})
		if len(rs) > 0 && !strings.Contains(m.View().Content, rs[0].Short) {
			t.Fatal(rs[0].Short, m.View().Content)
		}
		if before != fp() {
			t.Fatal("скан изменил Git")
		}
		return s
	}
	check("RELEASE_UNKNOWN", "RELEASE_UNKNOWN")
	call(0, recordArgs("web", "1", w1, 1)...)
	call(0, recordArgs("api", "1", a1, 1)...)
	check()
	w2, a2 := commit(t, web, "W2"), commit(t, api, "A2")
	check("RELEASE_PENDING", "RELEASE_PENDING")
	call(0, recordArgs("api", "2.8.0", a2, 2)...)
	s := check("PARTIAL_RELEASE")
	for _, part := range []string{"API 2.8.0", "Web awaits", w1 + " → " + w2} {
		if !strings.Contains(s, part) {
			t.Fatal(s)
		}
	}
	a, _ = application.New(a.Home)
	check("PARTIAL_RELEASE")
	w3 := commit(t, web, "W3")
	call(0, recordArgs("web", "2", w2, 2)...)
	if !strings.Contains(check("PARTIAL_RELEASE"), w2+" → "+w3) {
		t.Fatal("подмена SHA")
	}
	call(0, recordArgs("web", "3", w3, 3)...)
	check()
	put(t, filepath.Join(web, "тест файл"), "dirty")
	check("WORKTREE_DIRTY")
}
func TestFactsAndArguments(t *testing.T) {
	d := repo(t, "api")
	s1 := commit(t, d, "1")
	s2 := commit(t, d, "2")
	a := fixture(t, d)
	args := recordArgs("web", "v2", s2[:10], 2)
	run(t, a, 2, args[:len(args)-1]...)
	run(t, a, 2, recordArgs("web", "v1", "deadbeef", 1)...)
	run(t, a, 2, "check", "--unknown")
	if len(a.Load().Projects[0].Events) != 0 {
		t.Fatal("недопустимая запись")
	}
	id := run(t, a, 0, args...)
	if id != run(t, a, 0, args...) {
		t.Fatal("дубль")
	}
	run(t, a, 0, recordArgs("web", "v1", s1, 1)...)
	run(t, a, 0, "check")
	other := run(t, a, 0, recordArgs("web", "oops", s1, 2)...)
	run(t, a, 2, "check", "--json")
	void := []string{"release", "void", "--project", "test", "--id", other, "--reason", "ошибка"}
	run(t, a, 2, void...)
	run(t, a, 0, append(void, "--confirm")...)
	run(t, a, 0, "check")
	s := run(t, a, 0, "release", "history", "--project", "test", "--repo", "web", "--json")
	var events []Event
	if json.Unmarshal([]byte(s), &events) != nil || len(events) != 4 || !strings.Contains(s, s2) {
		t.Fatal(s)
	}
}
func TestGitStates(t *testing.T) {
	d := repo(t, "ветка")
	r := Repo{Ref: "refs/heads/main", Release: Policy{Enabled: true, Initial: "never"}}
	r.Dir = d
	inspect := func(sha, state string) Scan {
		t.Helper()
		s := gitcli.Inspect(context.Background(), r, Event{SHA: sha}, false)
		if s.State != state {
			t.Fatalf("%s: %+v", state, s)
		}
		return s
	}
	inspect("", "empty")
	first := commit(t, d, "first")
	inspect("", "first_pending")
	git(t, d, "switch", "-c", "feature")
	feat := commit(t, d, "feature")
	inspect(first, "current")
	inspect(feat, "ref_behind")
	git(t, d, "switch", "main")
	commit(t, d, "second")
	inspect(feat, "diverged")
	commit(t, d, "first")
	inspect(first, "equivalent")
	git(t, d, "switch", "--detach", feat)
	s := inspect(first, "equivalent")
	if s.Head != feat || s.Head == s.Tip {
		t.Fatal(s)
	}
	inspect(strings.Repeat("a", 40), "unknown")
	r.Ref = "refs/heads/missing"
	inspect(first, "unknown")
	r.Ref = "refs/heads/main"
	sub := filepath.Join(d, "sub")
	if e := os.Mkdir(sub, 0700); e != nil {
		t.Fatal(e)
	}
	r.Dir = sub
	inspect(first, "unknown")
	r.Dir = d
	git(t, d, "switch", "main")
	tip := git(t, d, "rev-parse", "HEAD")
	put(t, filepath.Join(d, ".git", "shallow"), tip+"\n")
	if !strings.Contains(inspect(first, "unknown").Problem, "shallow") {
		t.Fatal("shallow")
	}
	t.Setenv("PATH", t.TempDir())
	inspect(first, "unknown")
}

func TestConcurrentRecord(t *testing.T) {
	d := repo(t, "api")
	sha := commit(t, d, "start")
	a := fixture(t, d)
	args := append([]string{"--home", a.Home}, recordArgs("web", "1", sha, 1)...)
	done := make(chan string, 2)
	for range 2 {
		go func() {
			var out, err bytes.Buffer
			code := Run(context.Background(), args, &out, &err, nil)
			if code != 0 {
				done <- "error: " + err.String()
				return
			}
			done <- out.String()
		}()
	}
	id, other := <-done, <-done
	if id != other || !ID(strings.TrimSpace(id)) || len(a.Load().Projects[0].Events) != 1 {
		t.Fatalf("%q %q", id, other)
	}
}
