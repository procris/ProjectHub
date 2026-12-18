package markdown

import (
	. "github.com/procris/ProjectHub/internal/domain"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func ok(t *testing.T, e error) {
	t.Helper()
	if e != nil {
		t.Fatal(e)
	}
}
func setup(t *testing.T) Store {
	s := Store{Home: t.TempDir(), Machine: "laptop"}
	ok(t, s.Init())
	ok(t, s.Init())
	p := &Project{Stage: "active"}
	p.Doc = Fresh("project")
	p.ID = "abc"
	p.Title = "Новый"
	p.Created = time.Now().UTC()
	p.Updated = p.Created
	ok(t, s.Save(p))
	return s
}
func TestMetadataAndConflict(t *testing.T) {
	s := setup(t)
	task := Task{Project: "abc", Status: "doing", Priority: "normal"}
	task.Doc = Fresh("task")
	task.Title = "Тест"
	task.Body = "текст"
	task.Created = time.Now().UTC()
	task.Updated = task.Created
	ok(t, s.Save(&task))
	c := s.Load()
	if n := len(c.Projects[0].Filter("")); n != 1 {
		t.Fatal(n, c.Diagnostics)
	}
	stale := c.Projects[0].Tasks[0]
	file := filepath.Join(s.Home, "projects", "abc", "tasks", task.ID+".md")
	b, e := os.ReadFile(file)
	ok(t, e)
	body := "# Мой текст  \r\n\r\n\t- [ ] xyz\n```\r\n---\r\n```"
	front, _, _ := strings.Cut(string(b), "\n---\n")
	front = strings.ReplaceAll(front, "\n", "\r\n") + "\r\ncustom: {a: [1, 2]}\r\nurl: secret-free\r\n---\r\n"
	ok(t, os.WriteFile(file, []byte(front+body), 0600))
	if e := s.Save(&stale); e == nil {
		t.Fatal("перезапись изменений")
	}
	fresh := s.Load().Projects[0].Tasks[0]
	fresh.Status = "done"
	ok(t, s.Save(&fresh))
	b, e = os.ReadFile(file)
	ok(t, e)
	if !strings.HasSuffix(string(b), "\r\n---\r\n"+body) || !strings.Contains(string(b), "custom:") || !strings.Contains(string(b), "url: secret-free") {
		t.Fatal(string(b))
	}
	if len(s.Load().Projects[0].Filter("")) != 0 {
		t.Fatal("статус")
	}
}
func TestNestedUnknownAndConcurrentWriters(t *testing.T) {
	s := setup(t)
	path := filepath.Join(s.Home, "projects", "abc", "project.md")
	b, e := os.ReadFile(path)
	ok(t, e)
	data := strings.Replace(string(b), "repositories: []", "repositories:\n  - id: api\n    title: API\n    ref: refs/heads/main\n    path: root://dev/api\n    release: {enabled: true, extra: keep}\n    nested: {a: 1}", 1)
	ok(t, os.WriteFile(path, []byte(data), 0600))
	c := s.Load()
	if len(c.Diagnostics) > 0 {
		t.Fatal(c.Diagnostics)
	}
	q := *c.Projects[0]
	q.Title = "A"
	r := q
	r.Title = "B"
	ch := make(chan error, 2)
	go func() { ch <- s.Save(&q) }()
	go func() { ch <- s.Save(&r) }()
	if ((<-ch) == nil) == ((<-ch) == nil) {
		t.Fatal("ожидается один конфликт")
	}
	b, e = os.ReadFile(path)
	ok(t, e)
	if !strings.Contains(string(b), "extra: keep") || !strings.Contains(string(b), "nested:") {
		t.Fatal(string(b))
	}
}
func TestBrokenSiblingAndEscape(t *testing.T) {
	s := setup(t)
	for _, name := range []string{"bad", "future"} {
		dir := filepath.Join(s.Home, "projects", name)
		ok(t, os.Mkdir(dir, 0700))
		head := "schema: 1\nschema: 1"
		if name == "future" {
			head = "schema: 2"
		}
		ok(t, os.WriteFile(filepath.Join(dir, "project.md"), []byte("---\n"+head+"\nid: "+name+"\nkind: project\n---\n"), 0600))
	}
	c := s.Load()
	if len(c.Diagnostics) != 2 || len(c.Projects) != 1 {
		t.Fatal(c)
	}
	outside := t.TempDir()
	if e := os.Symlink(outside, filepath.Join(s.Home, "projects", "escape")); e != nil {
		t.Skip(e)
	}
	p := *c.Projects[0]
	p.Hash = ""
	p.ID = "escape"
	if s.Save(&p) == nil {
		t.Fatal("выход по ссылке")
	}
	if _, e := os.Stat(filepath.Join(outside, "project.md")); !os.IsNotExist(e) {
		t.Fatal(e)
	}
}
