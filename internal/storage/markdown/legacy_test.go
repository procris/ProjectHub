package markdown

import (
	. "github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/i18n"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func legacy(t *testing.T) Store {
	t.Helper()
	s := Store{Home: t.TempDir(), Machine: "test"}
	if err := s.Init(); err != nil {
		t.Fatal(err)
	}
	if len(s.Load().Projects) != 0 {
		t.Fatal("seeded workspace")
	}
	at := time.Unix(123456, 0).UTC()
	p := Project{Meta: Meta{Doc: Doc{ID: "p", Kind: "project", Schema: 1}, Title: "Test", Created: at, Updated: at}, Stage: "active"}
	if err := s.Save(&p); err != nil {
		t.Fatal(err)
	}
	return s
}
func TestLegacyCriteria(t *testing.T) {
	defer i18n.Use(i18n.Current())
	s := legacy(t)
	body := "- [ ] unrelated\r\n## Приёмка\r\n- [x] A\r\n~~~\r\n## Acceptance Criteria\r\n- [ ] example\r\n~~~\r\n## Acceptance Criteria\r\n- [ ] B\r\n## Other\r\n- [ ] C"
	path := filepath.Join(s.Home, "projects", "p", "tasks", "t.md")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	data := strings.ReplaceAll("---\nschema: 1\nid: t\nkind: task\nproject_id: p\ntitle: T\ncreated_at: 2020-01-01T00:00:00Z\nupdated_at: 2020-01-01T00:00:00Z\nstatus: todo\npriority: normal\nextension: keep\n---\n", "\n", "\r\n") + body
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	packs, _ := i18n.Load(s.Home)
	for _, code := range []string{"ru", "en"} {
		if err := i18n.Select(packs, code); err != nil {
			t.Fatal(err)
		}
		s.Load()
		if b, _ := os.ReadFile(path); string(b) != data {
			t.Fatal("read modified file")
		}
	}
	task := s.Load().Find("p").Tasks[0]
	m := CriteriaLines(strings.Split(task.Body, "\n"))
	if len(m) != 4 || !m[1] || !m[7] {
		t.Fatal(m)
	}
	task.Status = "doing"
	if err := s.Save(&task); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); !strings.HasSuffix(string(b), body) || !strings.Contains(string(b), "extension: keep\r\n") {
		t.Fatal(string(b))
	}
}
