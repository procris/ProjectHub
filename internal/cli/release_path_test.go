package cli

import (
	"crypto/sha256"
	"github.com/procris/ProjectHub/internal/application"
	. "github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/storage/markdown"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestH06ReplacedRootAndOfflineAcknowledgement(t *testing.T) {
	dir := repo(t, "fixture")
	sha := commit(t, dir, "base")
	a := fixture(t, dir)
	c := a.Load()
	p := c.Find("test")
	draft := Event{Doc: markdown.Fresh("release"), Repo: "web", Version: "v1", Target: "production", SHA: sha, Released: time.Now().UTC()}
	x, _, err := application.Prepare(t.Context(), p, c.Machine.Roots, draft)
	mustOK(t, err)
	mustOK(t, os.Rename(dir, dir+"-old"))
	mustOK(t, os.Mkdir(dir, 0700))
	mustOK(t, os.Rename(filepath.Join(dir+"-old", ".git"), filepath.Join(dir, ".git")))
	if _, err = a.Record(t.Context(), p, c.Machine.Roots, x); err == nil {
		t.Fatal("replaced directory accepted")
	}
	x, _, err = application.Prepare(t.Context(), p, c.Machine.Roots, draft)
	mustOK(t, err)
	id, err := a.Record(t.Context(), p, c.Machine.Roots, x)
	mustOK(t, err)
	mustOK(t, os.Rename(dir, dir+"-offline"))
	again, err := a.Record(t.Context(), p, c.Machine.Roots, x)
	mustOK(t, err)
	if id != again || len(a.Load().Find("test").Events) != 1 {
		t.Fatal(id, again)
	}
}

func TestH07RecordedStreamsSurviveBrokenBinding(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX fixture")
	}
	bin := t.TempDir()
	gitPath, err := exec.LookPath("git")
	mustOK(t, err)
	mustOK(t, os.Symlink(gitPath, filepath.Join(bin, "git")))
	dir := repo(t, "service")
	sha := commit(t, dir, "base")
	git(t, dir, "branch", "alternate")
	t.Setenv("PATH", bin)
	t.Setenv("HOME", t.TempDir())
	if _, e := exec.LookPath("lstat"); e == nil {
		t.Fatal("unexpected lstat")
	}
	a := fixture(t, dir)
	p := a.Load().Find("test")
	p.Repos[0].Components = []Component{{ID: "default", Targets: []Target{{ID: "production", Criterion: "deploy"}, {ID: "staging", Criterion: "deploy"}}}}
	mustOK(t, a.Save(p))
	for _, target := range []string{"production", "staging"} {
		run(t, a, 0, "release", "record", "--project", "test", "--repo", "web", "--target", target, "--version", "v1", "--sha", sha, "--released-at", time.Now().UTC().Format(time.RFC3339), "--confirm")
	}
	ledger := func() map[string][32]byte {
		out := map[string][32]byte{}
		for _, ev := range a.Load().Find("test").Events {
			data, err := os.ReadFile(filepath.Join(a.Home, "projects/test/releases", ev.ID+".md"))
			mustOK(t, err)
			out[ev.ID] = sha256.Sum256(data)
		}
		return out
	}
	before := ledger()
	if len(before) != 2 {
		t.Fatal(before)
	}
	scan := func() *Project { return a.Scan(t.Context(), "test").Find("test") }
	p = scan()
	if len(p.Streams) != 2 || !p.Streams[0].Current() {
		t.Fatal(p.Streams)
	}
	raw := strings.Replace(dir, " ", `\ `, 1)
	p.Repos[0].Path = raw
	mustOK(t, a.Save(p))
	if _, err := os.Stat(dir); err != nil {
		t.Fatal(err)
	}
	p = scan()
	t.Logf("stored=%q accessible=%q ref=%s rows=%d problem=%q", p.Repos[0].Path, dir, p.Repos[0].Ref, len(p.Streams), p.Repos[0].Problem)
	if len(p.Streams) != 2 {
		t.Fatal("lost release streams")
	}
	for _, r := range p.Streams {
		if r.Last.SHA != sha || r.Last.Version != "v1" || r.State != "unknown" || r.Problem == "" {
			t.Fatal(r)
		}
	}
	if !strings.Contains(run(t, a, 2, "check", "--json"), "v1") {
		t.Fatal("CLI lost prior release")
	}
	p.Repos[0].Path = dir
	p.Repos[0].Ref = "refs/heads/alternate"
	mustOK(t, a.Save(p))
	for _, r := range scan().Streams {
		if !r.Current() || r.Last.SHA != sha {
			t.Fatal(r)
		}
	}
	if Seal(before) != Seal(ledger()) {
		t.Fatal("ledger changed")
	}
}
