package cli

import (
	"bytes"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/procris/ProjectHub/internal/application"
	. "github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/i18n"
	"github.com/procris/ProjectHub/internal/storage/markdown"
)

func TestH02DiscoveredReleaseBindings(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX symlink fixture")
	}
	t.Setenv("HOME", t.TempDir())
	bin := t.TempDir()
	path, err := exec.LookPath("git")
	mustOK(t, err)
	mustOK(t, os.Symlink(path, filepath.Join(bin, "git")))
	t.Setenv("PATH", bin)
	dir := repo(t, "Сервис")
	sha := commit(t, dir, "base")
	root := filepath.Dir(dir)
	link := "Ссылка на проект"
	before := fingerprint(t, dir)
	for _, mode := range []string{"mapped", "absolute", "symlink"} {
		t.Run(mode, func(t *testing.T) {
			a, err := application.New(t.TempDir())
			mustOK(t, err)
			mustOK(t, a.Init())
			m := a.Load().Machine
			m.Roots = map[string]string{"src": root}
			mustOK(t, a.Save(&m))
			d, err := a.Discover(t.Context(), []string{"src"}, 8, nil)
			mustOK(t, err)
			if !d.Complete || len(d.Candidates) != 1 {
				t.Fatal(d.Candidates, d.Diagnostics)
			}
			raw := d.Candidates[0].Path
			mustOK(t, a.Register(t.Context(), d, []application.Registration{{Path: raw, Project: "test", Repo: "web"}}))
			p := a.Load().Find("test")
			r := p.Repo("web")
			if r.Path != raw || raw != "root://src/"+filepath.Base(dir) || r.Ref != "refs/heads/main" {
				t.Fatalf("discovered binding: %q %q", r.Path, r.Ref)
			}
			switch mode {
			case "absolute":
				raw = dir
			case "symlink":
				mustOK(t, os.Symlink(dir, filepath.Join(root, link)))
				raw = "root://src/" + link
			}
			r.Path = raw
			r.Release = Policy{Enabled: true, Target: "production", Criterion: "deploy"}
			mustOK(t, a.Save(p))
			id := run(t, a, 0, recordArgs("web", "v1", sha, 1)...)
			p = a.Scan(t.Context(), "test").Find("test")
			if p.Repo("web").Path != raw || len(p.Events) != 1 || len(p.Streams) != 1 ||
				p.Streams[0].Last.ID != id || p.Streams[0].Last.SHA != sha || !p.Streams[0].Current() {
				t.Fatalf("binding %q: %+v", raw, p.Streams)
			}
			if fingerprint(t, dir) != before {
				t.Fatal("source repository changed")
			}
		})
	}
}

func TestH04ReleaseBindingDiagnostics(t *testing.T) {
	dir := repo(t, "service")
	sha := commit(t, dir, "base")
	for _, tc := range []struct {
		name, commit, diagnostic string
	}{
		{"missing commit", strings.Repeat("a", len(sha)), "SHA not found or ambiguous"},
		{"missing SHA", "", "Enter a commit SHA"},
		{"stale ref", sha, "refs/heads/gone"},
		{"disabled", sha, "Check the repository and release target"},
		{"ambiguous", sha, "AMBIGUOUS_OR_UNKNOWN_STREAM"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := fixture(t, dir)
			p := a.Load().Find("test")
			r := p.Repo("web")
			switch tc.name {
			case "stale ref":
				r.Ref = "refs/heads/gone"
			case "disabled":
				r.Release.Enabled = false
			case "ambiguous":
				for _, id := range []string{"api", "ui"} {
					r.Components = append(r.Components, Component{ID: id, Targets: []Target{{ID: "production", Criterion: "deploy"}}})
				}
			}
			mustOK(t, a.Save(p))
			var out, stderr bytes.Buffer
			args := append([]string{"--home", a.Home}, recordArgs("web", "v1", tc.commit, 1)...)
			code := Run(t.Context(), args, &out, &stderr, nil)
			msg := stderr.String()
			if code != 2 || out.Len() != 0 || !strings.Contains(msg, i18n.T(tc.diagnostic)) ||
				strings.Contains(msg, i18n.T("Repository path")) || strings.Contains(msg, "lstat") || strings.Contains(msg, dir) {
				t.Fatalf("exit %d, stdout %q, stderr %q", code, out.String(), msg)
			}
			if events := a.Load().Find("test").Events; len(events) != 0 {
				t.Fatal(events)
			}
		})
	}
}

func TestH06ChangedMappingRequiresReview(t *testing.T) {
	dir := repo(t, "service")
	sha := commit(t, dir, "base")
	a := fixture(t, "root://src/"+filepath.Base(dir))
	m := a.Load().Machine
	m.Roots = map[string]string{"src": filepath.Dir(dir)}
	mustOK(t, a.Save(&m))
	c := a.Load()
	p := c.Find("test")
	draft := Event{Doc: markdown.Fresh("release"), Repo: "web", Version: "v1", Target: "production", SHA: sha, Released: time.Now().UTC()}
	preview, _, err := application.Prepare(t.Context(), p, c.Machine.Roots, draft)
	mustOK(t, err)
	// Move the entire disposable root, keeping the reviewed commit available.
	next := filepath.Join(t.TempDir(), "Новый корень")
	mustOK(t, os.Rename(filepath.Dir(dir), next))
	m = a.Load().Machine
	m.Roots["src"] = next
	mustOK(t, a.Save(&m))
	if _, err := a.Record(t.Context(), p, c.Machine.Roots, preview); err == nil || !strings.Contains(err.Error(), i18n.T("Release preview changed. Review again")) {
		t.Fatalf("stale confirmation: %v", err)
	}
	if len(a.Load().Find("test").Events) != 0 {
		t.Fatal("stale preview published")
	}
	fresh, _, err := application.Prepare(t.Context(), p, m.Roots, draft)
	mustOK(t, err)
	_, err = a.Record(t.Context(), p, m.Roots, fresh)
	mustOK(t, err)
}

func TestH06LostReleaseAcknowledgement(t *testing.T) {
	dir := repo(t, "service")
	sha := commit(t, dir, "base")
	a := fixture(t, dir)
	args := recordArgs("web", "v1", sha, 1)
	var stderr bytes.Buffer
	Run(t.Context(), append([]string{"--home", a.Home}, args...), io.Discard, &stderr, nil)
	events := a.Load().Find("test").Events
	if len(events) != 1 {
		t.Fatalf("first publication: %v %s", events, stderr.String())
	}
	id := events[0].ID
	file := filepath.Join(a.Home, "projects/test/releases", id+".md")
	before, err := os.ReadFile(file)
	mustOK(t, err)
	for range 2 {
		if got := run(t, a, 0, args...); got != id {
			t.Fatalf("retry returned %q, want %q", got, id)
		}
	}
	after, err := os.ReadFile(file)
	mustOK(t, err)
	if !bytes.Equal(before, after) || len(a.Load().Find("test").Events) != 1 {
		t.Fatal("retry changed ledger")
	}
}

func TestH07BrokenBindingVoidedAndUnreleasedStreams(t *testing.T) {
	dir := repo(t, "service")
	sha := commit(t, dir, "base")
	a := fixture(t, dir)
	p := a.Load().Find("test")
	p.Repos[0].Components = []Component{{ID: "default", Targets: []Target{{ID: "production", Criterion: "deploy"}, {ID: "staging", Criterion: "deploy"}}}}
	mustOK(t, a.Save(p))
	id := run(t, a, 0, recordArgs("web", "voided", sha, 1)...)
	run(t, a, 0, "release", "void", "--project", "test", "--id", id, "--reason", "ошибка", "--confirm")
	p = a.Load().Find("test")
	missing := filepath.Join(dir, "Нет папки")
	p.Repos[0].Path = missing
	mustOK(t, a.Save(p))
	history := func() string {
		return run(t, a, 0, "release", "history", "--project", "test", "--repo", "web", "--json")
	}
	before := history()
	p = a.Scan(t.Context(), "test").Find("test")
	want := map[string]bool{"production": true, "staging": true}
	for _, r := range p.Streams {
		if !want[r.Release.Target] || r.State != "unknown" || r.Problem == "" || r.Last.ID != "" || r.Last.SHA != "" || r.Last.Version != "" || !r.Last.Released.IsZero() {
			t.Fatalf("unexpected stream: %+v", r)
		}
		delete(want, r.Release.Target)
	}
	if len(want) != 0 || len(p.Events) != 2 || history() != before {
		t.Fatalf("missing targets %v, events %v", want, p.Events)
	}
	if _, err := os.Stat(missing); !os.IsNotExist(err) {
		t.Fatalf("expected absent source: %v", err)
	}
}
