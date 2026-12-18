package application

import (
	"context"
	. "github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/storage/markdown"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestExternalMaterials(t *testing.T) {
	dir := t.TempDir()
	a, e := New(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	if e = a.Init(); e != nil {
		t.Fatal(e)
	}
	c := a.Load()
	c.Machine.Roots["docs"] = dir
	if e = a.Save(&c.Machine); e != nil {
		t.Fatal(e)
	}
	file := filepath.Join(dir, "Файл с пробелами.pdf")
	if e = os.WriteFile(file, []byte("PDF"), 0600); e != nil {
		t.Fatal(e)
	}
	p := &Project{Stage: "active"}
	p.Doc = markdown.Fresh("project")
	p.Title = "Материалы"
	p.Created = time.Unix(1, 0).UTC()
	p.Updated = p.Created
	p.Resources = []Resource{{ID: "pdf", Type: "file", Title: "PDF", Path: "root://docs/Файл с пробелами.pdf"}, {ID: "md", Title: "MD", Type: "file", Path: "root://docs/нет.md"}, {ID: "doc", Title: "Неизвестный корень", Type: "directory", Path: "root://other/notes"}}
	if e = a.Save(p); e != nil {
		t.Fatal(e)
	}
	p = a.Scan(context.Background(), "").Find(p.ID)
	if p == nil || len(p.Reasons) != 2 || p.Reasons[0].Code != "RESOURCE_MISSING" || !p.Activity.After(p.Updated) {
		t.Fatal(p)
	}
	p.Resources[0].Inactive = true
	if e = a.Save(p); e != nil {
		t.Fatal(e)
	}
	b, e := os.ReadFile(file)
	if e != nil || string(b) != "PDF" {
		t.Fatal("оригинал изменён")
	}
}
