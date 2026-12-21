package application

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func discoveryFixture(t *testing.T) (App, string) {
	t.Helper()
	a, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Init(); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	m := a.Load().Machine
	m.Roots = map[string]string{"src": root, "alias": filepath.Join(root, "web")}
	if err := a.Save(&m); err != nil {
		t.Fatal(err)
	}
	return a, root
}

func discoveryFile(t *testing.T, name, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
}

// Minimal, unborn working trees. No git write commands, global config or network.
func discoveryGit(t *testing.T, admin string) {
	t.Helper()
	for _, folder := range []string{"objects", "refs/heads"} {
		if err := os.MkdirAll(filepath.Join(admin, folder), 0700); err != nil {
			t.Fatal(err)
		}
	}
	discoveryFile(t, filepath.Join(admin, "HEAD"), "ref: refs/heads/trunk\n")
	discoveryFile(t, filepath.Join(admin, "config"), "[remote \"origin\"]\n url = https://private:password@example.org/repo\n")
}

func discoveryScan(t *testing.T, a App) Discovery {
	t.Helper()
	d, err := a.Discover(t.Context(), []string{"src", "src"}, 8, []string{"skip"})
	if err != nil || !d.Complete {
		t.Fatalf("%v %v", err, d.Diagnostics)
	}
	return d
}

func TestDiscoveryOverlapWorktreeAndOwnership(t *testing.T) {
	a, root := discoveryFixture(t)
	admin := filepath.Join(root, "web", ".git")
	discoveryGit(t, admin)
	discoveryFile(t, root+"/web/ui/package.json", "{}")
	discoveryFile(t, root+"/web/ui/index.ts", "private body")
	discoveryFile(t, root+"/web/core/go.mod", "module local")
	discoveryFile(t, root+"/skip/package.json", "{}")
	discoveryFile(t, root+"/web/.gitignore", "ignored/\n")
	discoveryFile(t, root+"/web/ignored/pom.xml", "")
	sub := filepath.Join(admin, "modules", "sub")
	discoveryGit(t, sub)
	discoveryFile(t, root+"/web/sub/.git", "gitdir: "+sub+"\n")
	link := filepath.Join(admin, "worktrees", "other")
	discoveryFile(t, root+"/other/.git", "gitdir: "+link+"\n")
	discoveryFile(t, link+"/commondir", "../..\n")
	discoveryFile(t, link+"/gitdir", root+"/other/.git\n")
	discoveryFile(t, link+"/HEAD", "ref: refs/heads/other\n")
	d, err := a.Discover(t.Context(), []string{"alias", "src", "alias"}, 8, []string{"skip"})
	if err != nil || !d.Complete || len(d.Candidates) != 3 {
		t.Fatalf("%v %+v %v", err, d.Candidates, d.Diagnostics)
	}
	other, web, child := d.Candidates[0], d.Candidates[1], d.Candidates[2]
	if other.Kind != "worktree" || other.Common != web.Common || child.Kind != "submodule" || !child.Nested || child.Disposition != "excluded" || !slices.Equal(web.Modules, []string{"core", "ui"}) || !slices.Contains(web.Languages, "typescript") {
		t.Fatal(d.Candidates)
	}
	b, err := json.Marshal(d)
	if err != nil || strings.Contains(string(b), root) || strings.Contains(string(b), "private") || strings.Contains(string(b), "password") {
		t.Fatal(string(b), err)
	}
	if len(a.Load().Projects) != 0 {
		t.Fatal("preview wrote project")
	}
	if err := a.Register(t.Context(), d, []Registration{{Path: web.Path, Project: "old", Stage: "archived", Repo: "web"}}); err != nil {
		t.Fatal(err)
	}
	p := a.Load().Find("old")
	p.Repos[0].Inactive = true
	if err := a.Save(p); err != nil {
		t.Fatal(err)
	}
	d, err = a.Discover(t.Context(), []string{"alias"}, 8, nil)
	if err != nil || d.Candidates[0].Selectable || d.Candidates[0].Owner != "old" {
		t.Fatal(d.Candidates, err)
	}
}

func TestDiscoveryCombineAndAttach(t *testing.T) {
	a, root := discoveryFixture(t)
	for _, dir := range []string{"web", "api", "extra"} {
		discoveryGit(t, filepath.Join(root, dir, ".git"))
	}
	d := discoveryScan(t, a)
	choices := []Registration{{Path: "root://src/web", Project: "app", Repo: "front", Title: "App", Tags: []string{"tag"}}, {Path: "root://src/api", Project: "app", Repo: "back"}}
	for range 2 {
		if err := a.Register(t.Context(), d, choices); err != nil {
			t.Fatal(err)
		}
	}
	d = discoveryScan(t, a)
	if err := a.Register(t.Context(), d, []Registration{{Path: "root://src/extra", Project: "app", Repo: "third"}}); err != nil {
		t.Fatal(err)
	}
	p := a.Load().Find("app")
	if len(p.Repos) != 3 || p.Title != "App" || p.Repos[0].Ref != "refs/heads/trunk" || !slices.Equal(p.Tags, []string{"tag"}) {
		t.Fatal(p)
	}
	for _, v := range discoveryScan(t, a).Candidates {
		if v.Selectable || v.Owner != "app" {
			t.Fatal(v)
		}
	}
}

func TestDiscoveryRejectChangesBeforePublication(t *testing.T) {
	a, root := discoveryFixture(t)
	for _, dir := range []string{"web", "api"} {
		discoveryFile(t, root+"/"+dir+"/pom.xml", "content")
	}
	d := discoveryScan(t, a)
	choices := []Registration{{Path: "root://src/api", Project: "api"}, {Path: "root://src/web", Project: "web"}}
	if err := os.Rename(root+"/web", root+"/moved"); err != nil {
		t.Fatal(err)
	}
	discoveryFile(t, root+"/web/pom.xml", "content")
	if err := a.Register(t.Context(), d, choices); err == nil {
		t.Fatal("accepted replacement")
	}
	if len(a.Load().Projects) != 0 {
		t.Fatal("partial publication")
	}
	d = discoveryScan(t, a)
	if err := a.Register(t.Context(), d, choices[:1]); err != nil {
		t.Fatal(err)
	}
	if err := a.Register(t.Context(), d, choices[1:]); err == nil {
		t.Fatal("accepted stale catalog")
	}
	if a.Load().Find("web") != nil {
		t.Fatal("stale publication")
	}
}

type discoveryCancel struct {
	context.Context
	after string
}

func (c discoveryCancel) Err() error {
	if _, err := os.Stat(c.after); err == nil {
		return context.Canceled
	}
	return c.Context.Err()
}

func TestDiscoveryResume(t *testing.T) {
	a, root := discoveryFixture(t)
	for _, dir := range []string{"web", "api"} {
		discoveryFile(t, root+"/"+dir+"/pom.xml", "unchanged")
	}
	d := discoveryScan(t, a)
	choices := []Registration{{Path: "root://src/api", Project: "api"}, {Path: "root://src/web", Project: "web"}}
	ctx := discoveryCancel{t.Context(), filepath.Join(a.Home, "projects/api/project.md")}
	err := a.Register(ctx, d, choices)
	var progress *RegistrationError
	if !errors.As(err, &progress) || !errors.Is(err, context.Canceled) || !slices.Equal(progress.Completed, []string{"api"}) || !slices.Equal(progress.Pending, []string{"web"}) {
		t.Fatal(err)
	}
	before := a.Load().Find("api").Hash
	if err := a.Register(t.Context(), d, choices); err != nil {
		t.Fatal(err)
	}
	c := a.Load()
	if c.Find("api").Hash != before || len(c.Projects) != 2 || len(c.Machine.DocumentGrants) != 0 {
		t.Fatal("unexpected changes")
	}
	for _, p := range c.Projects {
		if len(p.Active()) != 1 || len(p.Resources) != 0 || !p.Repos[0].Unversioned || p.Repos[0].Ref != "" || p.Repos[0].Path != "root://src/"+p.ID {
			t.Fatal(p)
		}
		if _, err := os.Lstat(filepath.Join(root, p.ID, ".git")); !os.IsNotExist(err) {
			t.Fatal("unexpected Git initialization", err)
		}
		if b, err := os.ReadFile(root + "/" + p.ID + "/pom.xml"); err != nil || string(b) != "unchanged" {
			t.Fatal(err)
		}
	}
}

func TestDiscoveryScopeAndRemap(t *testing.T) {
	a, root := discoveryFixture(t)
	discoveryFile(t, root+"/web/package.json", "{}")
	discoveryFile(t, root+"/web/deeper/go.mod", "module local")
	discoveryFile(t, root+"/skip/package.json", "{}")
	discoveryFile(t, root+"/vendor/module/go.mod", "module vendor")
	d, err := a.Discover(t.Context(), []string{"src"}, 1, []string{"skip"})
	if err != nil || !d.Complete || len(d.Candidates) != 1 || d.Candidates[0].Path != "root://src/web" {
		t.Fatal(d.Candidates, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	choices := []Registration{{Path: d.Candidates[0].Path, Project: "web"}}
	if err := a.Register(ctx, d, choices); !errors.Is(err, context.Canceled) || len(a.Load().Projects) != 0 {
		t.Fatal(err)
	}
	if err := a.Register(t.Context(), d, append(choices, choices...)); err == nil {
		t.Fatal("duplicate selection accepted")
	}
	if err := a.Register(t.Context(), d, choices); err != nil {
		t.Fatal(err)
	}
	m := a.Load().Machine
	m.Roots["src"] = t.TempDir()
	discoveryFile(t, m.Roots["src"]+"/web/package.json", "{}")
	if err := a.Save(&m); err != nil {
		t.Fatal(err)
	}
	next := discoveryScan(t, a)
	if len(next.Candidates) != 1 || next.Candidates[0].Owner != "web" || next.Candidates[0].Selectable {
		t.Fatal(next.Candidates)
	}
}
