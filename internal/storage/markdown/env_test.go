package markdown

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	. "github.com/procris/ProjectHub/internal/domain"
)

func TestEnvRecords(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	t.Setenv("LocalAppData", t.TempDir())
	s := Store{Home: t.TempDir(), Machine: "laptop"}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(s.Init())
	p := Project{Stage: "active", Meta: Meta{Doc: Fresh("project"), Title: "Demo", Created: time.Now(), Updated: time.Now()},
		Repos: []Repo{{ID: "web", Title: "Web", Path: t.TempDir(), Ref: "refs/heads/main", Components: []Component{{ID: "front", Targets: []Target{{ID: "prod", Criterion: "deploy"}}}}}}}
	must(s.Save(&p))
	e := Environment{Doc: Fresh("environment"), Project: p.ID, Title: "Front", Host: "2001:db8::1", User: "tester", Port: 22, Active: true, Repo: "web", Component: "front", Target: "prod"}
	e.ID = "front"
	e.Body = "Notes\n"
	e.Local.Identity = "/local/identity"
	must(s.SaveEnvironment(e))
	second := e
	second.ID, second.Title, second.Host = "server", "Backend", "server.example"
	must(s.SaveEnvironment(second))
	load := func() Environment {
		t.Helper()
		all, err := s.Environments(p.ID)
		must(err)
		if len(all) != 2 || all[1].Host != second.Host {
			t.Fatal(all)
		}
		p.Endpoints = all
		return all[0]
	}
	e = load()
	if e.Body != "Notes\n" || e.Local.Identity != "" || e.Hash == "" {
		t.Fatal(e)
	}
	path := filepath.Join(s.Home, "projects", p.ID, "environments", "front.md")
	b, err := os.ReadFile(path)
	must(err)
	if strings.Contains(string(b), "identity") {
		t.Fatal("identity leaked")
	}
	b, err = json.Marshal(p)
	must(err)
	if strings.Contains(string(b), e.Host) {
		t.Fatal("endpoint leaked into project JSON")
	}
	must(s.SaveEnvCheck(e, "/local/identity", "authenticated"))
	if c := load().Local; c.State != "authenticated" || c.Checked.IsZero() {
		t.Fatal(c)
	}
	s.Machine = "other"
	if c := load().Local; c.State != "stale" || c.Identity != "" {
		t.Fatal(c)
	}
	s.Machine = "laptop"
	for _, change := range []func(*Environment){
		func(v *Environment) { v.User = "other" }, func(v *Environment) { v.Port++ },
		func(v *Environment) { v.Host = "another.example" }, func(v *Environment) { v.Hash = "changed" },
	} {
		v := e
		change(&v)
		c, err := s.envCheck(v)
		must(err)
		if c.State != "stale" {
			t.Fatal(c)
		}
	}
	if s.envBinding(e, "") == s.envBinding(e, "/local/identity") {
		t.Fatal("identity not bound")
	}
	old := e
	e.Title = "Updated"
	must(s.SaveEnvironment(e))
	if s.SaveEnvironment(old) == nil {
		t.Fatal("stale edit accepted")
	}
	e = load()
	if e.Local.State != "stale" || e.Title != "Updated" {
		t.Fatal(e)
	}
	e.Active = false
	must(s.SaveEnvironment(e))
	e = load()
	if e.Active || e.Component != "front" || e.Target != "prod" || e.Repo != "web" {
		t.Fatal(e)
	}
	for _, change := range []func(*Environment){
		func(v *Environment) { v.Project = "../outside" }, func(v *Environment) { v.Component = "other" },
		func(v *Environment) { v.Target = "wrong" }, func(v *Environment) { v.Repo = "missing" },
		func(v *Environment) { v.Host = "me@host" }, func(v *Environment) { v.User = "-oProxyCommand" },
		func(v *Environment) { v.Body = "-----BEGIN OPENSSH PRIVATE KEY-----" }, func(v *Environment) { v.Body = "password: abc" },
	} {
		v := e
		change(&v)
		if s.SaveEnvironment(v) == nil {
			t.Fatal("invalid endpoint accepted")
		}
	}
	if len(s.Load().Find(p.ID).Events) != 0 {
		t.Fatal("release created")
	}
	b, err = os.ReadFile(path)
	must(err)
	must(os.WriteFile(path, []byte(strings.Replace(string(b), p.ID, "other", 1)), 0600))
	if _, err := s.Environments(p.ID); err == nil {
		t.Fatal("wrong owner accepted")
	}
}
