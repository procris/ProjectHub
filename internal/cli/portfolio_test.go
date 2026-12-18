package cli

import (
	"encoding/json"
	. "github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/portfolio"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func treeHash(t *testing.T, root string) string {
	data := map[string]string{}
	mustOK(t, filepath.WalkDir(root, func(path string, d fs.DirEntry, e error) error {
		if e != nil {
			return e
		}
		if d.IsDir() || d.Type()&os.ModeSymlink != 0 {
			data[path] = d.Type().String()
			return nil
		}
		b, e := os.ReadFile(path)
		data[path] = string(b)
		return e
	}))
	return Seal(data)
}
func TestPortfolioReadOnly(t *testing.T) {
	a, p, s, _, _ := compose(t, true)
	mustOK(t, a.SaveStarter(t.Context(), p, s))
	before := treeHash(t, a.Home)
	run(t, a, 0, "search", "test", "--json")
	c, e := a.ReadOnly()
	mustOK(t, e)
	if c.Find(p.ID).Starter(s.ID) == nil || len(c.Find(p.ID).Uses) != 3 || treeHash(t, a.Home) != before {
		t.Fatal("legacy changed")
	}
	put(t, filepath.Join(a.Home, ".phub-pending"), "pending")
	before = treeHash(t, a.Home)
	if _, e = a.ReadOnly(); e == nil || treeHash(t, a.Home) != before {
		t.Fatal("recovered during preview")
	}
	run(t, a, 2, "search", "lang:py", "--json")
	run(t, a, 2, "resume", "--project", "test", "--json")
	run(t, a, 2, "discover", "--root", "work", "--json")
	run(t, a, 2, "import", "backlog", "--source", t.TempDir(), "--destination", filepath.Join(t.TempDir(), "new"), "--json")
	if treeHash(t, a.Home) != before {
		t.Fatal("preview mutated home")
	}
}
func TestSearchCLI(t *testing.T) {
	web, api := t.TempDir(), t.TempDir()
	a := fixture(t, web, api)
	query := "framework:spring-boot version:3.x"
	for _, v := range []string{"2.7.18", "3.2.5", "${unresolved}"} {
		for _, m := range []string{"orders", "billing"} {
			mustOK(t, os.MkdirAll(filepath.Join(api, m), 0700))
			put(t, filepath.Join(api, m, "pom.xml"), `<project><parent><groupId>org.springframework.boot</groupId><artifactId>spring-boot-starter-parent</artifactId><version>`+v+`</version></parent><dependencies><dependency><groupId>x</groupId><artifactId>other</artifactId><version>3.2.5</version></dependency></dependencies></project>`)
		}
		before := treeHash(t, a.Home)
		raw := run(t, a, 0, "search", query, "--project", "test", "--json")
		var r portfolio.Report
		mustOK(t, json.Unmarshal([]byte(raw), &r))
		if r.Schema != 1 || strings.Contains(raw, api) || treeHash(t, a.Home) != before {
			t.Fatal(raw)
		}
		if v == "3.2.5" {
			if r.Count != 1 || len(r.Results[0].Matches) != 2 || r.Results[0].Matches[0].Module != "billing" || r.Results[0].Repos[0] != "api" {
				t.Fatal(raw)
			}
		} else if r.Count != 0 || v == "${unresolved}" && r.Unknown != 1 {
			t.Fatal(raw)
		}
	}
	run(t, a, 2, "search", "version:3.x")
	run(t, a, 2, "search", "abc", "--project", "missing")
	put(t, filepath.Join(web, "package.json"), "{")
	run(t, a, 1, "search", "lang:python")
}
func TestDocumentRevocationRestart(t *testing.T) {
	a := fixture(t)
	p := a.Load().Find("test")
	d := Resource{ID: "note", Title: "Design", Type: "file", Path: filepath.Join(t.TempDir(), "design.md")}
	put(t, d.Path, "confidential token rotation")
	p.Resources = []Resource{d}
	mustOK(t, a.Save(p))
	check := func(count int) {
		raw := run(t, a, 0, "search", `text:"token rotation"`, "--json")
		var r portfolio.Report
		mustOK(t, json.Unmarshal([]byte(raw), &r))
		if r.Count != count || strings.Contains(raw, "confidential") || strings.Contains(raw, d.Path) {
			t.Fatal(raw)
		}
	}
	check(0)
	_, key, e := portfolio.Scope(d, nil)
	mustOK(t, e)
	m := a.Load().Machine
	m.DocumentGrants = map[string]string{"test/note": key}
	mustOK(t, a.Save(&m))
	check(1)
	m = a.Load().Machine
	delete(m.DocumentGrants, "test/note")
	mustOK(t, a.Save(&m))
	check(0)
}
