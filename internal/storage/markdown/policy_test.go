package markdown

import (
	. "github.com/procris/ProjectHub/internal/domain"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestC37PolicyMerge(t *testing.T) {
	s := legacy(t)
	p := s.Load().Find("p")
	p.Repos = []Repo{{ID: "r", Title: "R", Path: t.TempDir(), Ref: "refs/heads/main", Commands: CommandPolicy{Version: VersionPolicy{Adapter: "npm", Path: "package.json"}}}}
	if err := s.Save(p); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(s.Home, "projects", "p", "project.md")
	b, _ := os.ReadFile(path)
	if err := os.WriteFile(path, []byte(strings.Replace(string(b), "adapter: npm", "adapter: npm\n            custom: retain", 1)), 0600); err != nil {
		t.Fatal(err)
	}
	p = s.Load().Find("p")
	if p == nil {
		t.Fatal(s.Load().Diagnostics)
	}
	p.Repos[0].Commands = CommandPolicy{}
	if err := s.Save(p); err != nil {
		t.Fatal(err)
	}
	p = s.Load().Find("p")
	p.Title = "Renamed"
	if err := s.Save(p); err != nil {
		t.Fatal(err)
	}
	b, _ = os.ReadFile(path)
	if !strings.Contains(string(b), "custom: retain") || strings.Contains(string(b), "npm") || strings.Contains(string(b), "package.json") {
		t.Fatal(string(b))
	}
}
