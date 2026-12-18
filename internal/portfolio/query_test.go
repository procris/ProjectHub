package portfolio

import (
	. "github.com/procris/ProjectHub/internal/domain"
	"testing"
)

func TestQueryBindings(t *testing.T) {
	p := &Project{Stage: "active", Next: "gateway", Tags: []string{"api", "Я"}, Reasons: []Reason{{Code: "test"}}}
	p.ID = "shop"
	p.Title = "Billing"
	p.Repos = []Repo{{ID: "backend"}, {ID: "web"}}
	c := Catalog{Projects: []*Project{p}}
	x := Index{Rows: map[string][]Evidence{}}
	test := func(raw string, n, u int) {
		t.Helper()
		q, e := Parse(raw, "")
		if e != nil {
			t.Fatal(e)
		}
		r := q.Search(c, x, "", "")
		if r.Count != n || r.Unknown != u {
			t.Fatal(raw, r)
		}
	}
	test("billing gateway", 1, 0)
	test(`tag:API tag:"я"`, 1, 0)
	p.Stage = "archived"
	test("", 0, 0)
	test("stage:archived", 1, 0)
	p.Stage = "active"
	for _, s := range []string{"what:x", "text:", "lang:a lang:b", "version:3.x", "framework:a dep:b", `text:"abc`, `text:"bad\q"`, `dep:a version:^3`} {
		if _, e := Parse(s, ""); e == nil {
			t.Fatal(s)
		}
	}
	for _, s := range []string{`text:"я \"файл\""`, "https://localhost/a", `C:\test`, `"foo:bar"`} {
		if _, e := Parse(s, ""); e != nil {
			t.Fatal(e)
		}
	}
	if _, e := Parse("stage:paused", "active"); e == nil {
		t.Fatal("stage conflict")
	}
	boot := "framework:springboot version:3.x"
	p.Starters = []Starter{{Inputs: []Input{{Technology: "spring-boot", Version: "3.2.5"}}}}
	test(boot, 0, 0)
	add := func(kind, name, version, module string) {
		x.Rows[p.ID] = append(x.Rows[p.ID], Evidence{Kind: kind, Name: name, Version: version, Module: module, Repo: "backend"})
	}
	add("dependency", "other", "3.2.5", "a")
	for _, v := range []string{"2.7.18", "4.0.0", "30.1.1", "3.1.0-RC1", "3.2.1-SNAPSHOT"} {
		add("framework", "spring-boot", v, "a")
	}
	test(boot, 0, 0)
	add("framework", "spring-boot", "", "u")
	test(boot, 0, 1)
	test("framework:spring-boot version:unknown", 1, 0)
	add("framework", "spring-boot", "3.2.5", "b")
	add("framework", "spring-boot", "3.2.6", "c")
	add("language", "java", "", "a")
	test(boot, 1, 1)
	test(boot+" lang:java", 0, 0)
	test(boot+" repo:web", 0, 0)
	q, _ := Parse("framework:spring-boot version:3.2.x", "warnings")
	if len(q.Search(c, x, "warnings", "").Results[0].Matches) != 2 {
		t.Fatal("aggregation")
	}
}
