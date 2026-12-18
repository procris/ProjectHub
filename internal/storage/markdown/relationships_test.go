package markdown

import (
	. "github.com/procris/ProjectHub/internal/domain"
	"os"
	"strings"
	"testing"
	"time"
)

func TestRelationshipStorage(t *testing.T) {
	s := setup(t)
	p := s.Load().Find("abc")
	if len(p.Uses) != 0 {
		t.Fatal(p)
	}
	p.Doc = Fresh("project")
	p.ID = "core"
	ok(t, s.Save(p))
	now := time.Now().UTC()
	l := Link{Doc: Fresh("relationship"), Consumer: "abc", Source: "core", Mode: "reference", Type: "custom", Custom: "ui", Forward: "uses", Reverse: "used by", Generation: 1, Active: true, Created: now, Updated: now}
	l.Body = "notes\n"
	ok(t, s.SaveLink(l, ""))
	file := s.Home + "/" + linkPath(l)
	b, e := os.ReadFile(file)
	ok(t, e)
	ok(t, os.WriteFile(file, []byte(strings.Replace(string(b), "---\n", "---\nextra: keep\n", 1)), 0600))
	for _, active := range []bool{false, true} {
		c := s.Load()
		v := c.Find("abc").Relationship(l.ID)
		if v == nil || len(c.Find("core").UsedBy) != 1 {
			t.Fatal(c.Diagnostics)
		}
		edit := v.Link
		edit.Active = active
		edit.Forward = "depends on"
		ok(t, s.SaveLink(edit, v.Head))
	}
	b, e = os.ReadFile(file)
	ok(t, e)
	if !strings.Contains(string(b), "extra: keep") || !strings.HasSuffix(string(b), "notes\n") {
		t.Fatal(string(b))
	}
	l.Doc = Fresh("relationship")
	if s.SaveLink(l, "") == nil {
		t.Fatal("duplicate")
	}
	l.Source = "abc"
	if s.SaveLink(l, "") == nil {
		t.Fatal("self")
	}
	l.Source = "missing"
	if s.SaveLink(l, "") == nil {
		t.Fatal("missing")
	}
	c := s.Load()
	v := c.Find("abc").Uses[0]
	root, e := os.OpenRoot(s.Home)
	ok(t, e)
	defer root.Close()
	next := v.Link
	next.Generation++
	next.Type = "library"
	var ops batch
	ok(t, stageLink(root, &ops, next, v, s.Machine, ""))
	ok(t, ops.stage(root))
	ok(t, ops[0].apply(root))
	ok(t, s.Recover())
	if c = s.Load(); len(c.Diagnostics) > 0 || c.Find("abc").Uses[0].Generation != 2 {
		t.Fatal(c.Diagnostics)
	}
	b, e = os.ReadFile(file)
	ok(t, e)
	for _, bad := range []string{strings.Replace(string(b), "schema: 1", "schema: 8", 1), strings.Replace(string(b), "consumer_project_id: abc", "consumer_project_id: core", 1)} {
		ok(t, os.WriteFile(file, []byte(bad), 0600))
		c = s.Load()
		if len(c.Diagnostics) == 0 || len(c.Find("abc").Uses) != 0 || c.Find("core") == nil {
			t.Fatal(c.Diagnostics)
		}
	}
}
func TestLinkTaskRecovery(t *testing.T) {
	s := setup(t)
	p := s.Load().Find("abc")
	p.Doc = Fresh("project")
	p.Resources = []Resource{{ID: "note", Title: "Note", Type: "file", Path: s.Home + "/note"}}
	ok(t, s.Save(p))
	l := Link{Doc: Fresh("relationship"), Consumer: "abc", Source: p.ID, Resource: "note", Watch: Watch{Kind: "resource"}, Initial: "sha256:" + strings.Repeat("a", 64), Choice: "pending", Generation: 1, Type: "template", Mode: "track", Active: true, Created: p.Created, Updated: p.Created}
	ok(t, s.SaveLink(l, ""))
	r := *s.Load().Find("abc").Relationship(l.ID)
	r.Observation = Seal(l.ID)
	r.Observed = l.Initial
	f, e := s.AppendLink(r, LinkFact{Doc: Fresh("link_event"), Action: "task", At: p.Created})
	ok(t, e)
	root, e := os.OpenRoot(s.Home)
	ok(t, e)
	defer root.Close()
	var ops batch
	for _, path := range []string{"projects/abc/tasks/" + f.Task + ".md", factPath(f)} {
		b, e := root.ReadFile(path)
		ok(t, e)
		ops = append(ops, mutation{path, "", string(b)})
	}
	ok(t, ops.stage(root))
	ok(t, root.Remove(factPath(f)))
	retry, e := s.AppendLink(r, LinkFact{Doc: Fresh("link_event"), Action: "task", At: p.Created})
	ok(t, e)
	if retry.ID != f.ID || len(s.Load().Find("abc").Tasks) != 1 {
		t.Fatal("duplicate task")
	}
}
func TestStarterInterruptedPublication(t *testing.T) {
	s := setup(t)
	p := *s.Load().Find("abc")
	p.Doc = Fresh("project")
	p.Title = "New"
	l := Link{Doc: Fresh("relationship"), Source: "abc", Consumer: p.ID, Mode: "reference", Type: "template", Generation: 1, Active: true, Created: p.Created, Updated: p.Created}
	plan := Starter{Doc: Fresh("starter"), Title: p.Title, Project: p.ID, Policy: 1, State: "ready", Inputs: []Input{{ID: l.ID, Link: l}}, Brief: "Reviewed\n"}
	plan.Fingerprint = plan.Seal()
	root, e := os.OpenRoot(s.Home)
	ok(t, e)
	defer root.Close()
	var ops batch
	ok(t, s.stageStarter(root, &ops, s.Load(), p, plan))
	ok(t, ops.stage(root))
	for _, op := range ops[:len(ops)-1] {
		ok(t, op.apply(root))
	}
	if s.Load().Find(p.ID) != nil {
		t.Fatal("partially visible project")
	}
	ok(t, s.PublishStarter(p, plan))
	ok(t, s.PublishStarter(p, plan))
	c := s.Load()
	q := c.Find(p.ID)
	if q == nil || len(c.Diagnostics) != 0 || len(q.Uses) != 1 || len(q.Starters) != 1 || len(q.Tasks) != 0 {
		t.Fatal(c.Diagnostics)
	}
}
