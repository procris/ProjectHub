package portfolio

import (
	"context"
	"encoding/json"
	. "github.com/procris/ProjectHub/internal/domain"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDocumentConsent(t *testing.T) {
	c, d := fixture(t)
	p := c.Projects[0]
	c.Machine.Roots = map[string]string{"docs": d}
	p.Resources = []Resource{{ID: "txt", Type: "file", Path: "root://docs/a.txt"}, {ID: "notes", Type: "directory", Path: "root://docs/notes"}, {ID: "vault", Type: "obsidian", Path: "root://docs/vault", Note: "Мир"}, {ID: "url", Type: "url", URL: "https://invalid.invalid/"}}
	for _, name := range []string{"a.txt", "notes/hello.md", "vault/Мир.md", "notes/.hidden.md", "notes/credentials.txt", "vault/unlisted.md"} {
		put(t, d, name, "Private ПрИвет\n  Мир!\n\nsecond")
	}
	var x Index
	read := func(n int) {
		x.ReadDocuments(t.Context(), c, Defaults())
		r := find(t, c, x, `text:"привет мир"`, min(n, 1))
		if n > 0 && len(r.Results[0].Matches) != n {
			t.Fatal(r)
		}
		b, _ := json.Marshal(r)
		if strings.Contains(string(b), "private") || strings.Contains(string(b), d) {
			t.Fatal("leak")
		}
	}
	read(0)
	if x.Reads != 0 {
		t.Fatal(x.Reads)
	}
	c.Machine.DocumentGrants = map[string]string{}
	for _, doc := range p.Resources[:3] {
		_, key, e := Scope(doc, c.Machine.Roots)
		if e != nil {
			t.Fatal(e)
		}
		c.Machine.DocumentGrants[GrantKey(p.ID, doc.ID)] = key
	}
	read(3)
	hit := x.Documents[p.ID][0].Evidence
	if _, e := DocumentHit(p, c.Machine, hit); e != nil {
		t.Fatal(e)
	}
	delete(c.Machine.DocumentGrants, GrantKey(p.ID, "txt"))
	read(2)
	if _, e := DocumentHit(p, c.Machine, hit); e == nil {
		t.Fatal("revoked")
	}
	c.Machine.Roots["docs"] = t.TempDir()
	read(0)
	if len(x.Problems[p.ID]) != 2 {
		t.Fatal(x.Problems)
	}
}
func TestDocumentPDF(t *testing.T) {
	c, d := fixture(t)
	p := c.Projects[0]
	doc := Resource{ID: "pdf", Type: "directory", Path: d}
	p.Resources = []Resource{doc}
	_, key, e := Scope(doc, nil)
	if e != nil {
		t.Fatal(e)
	}
	c.Machine.DocumentGrants = map[string]string{GrantKey(p.ID, doc.ID): key}
	pdf := "%PDF-1.4\n1 0 obj << /Type /Page >> endobj\n2 0 obj << /Type /Page /Contents 3 0 R >> endobj\n3 0 obj << >> stream\nBT (token rotation) Tj ET\nendstream endobj\n%%EOF"
	for name, data := range map[string]string{"good": pdf, "bad": "token rotation", "protected": pdf + "/Encrypt", "scan": strings.Replace(pdf, "BT", "XX", 1), "big": strings.Repeat("x", 1025)} {
		put(t, d, name+".pdf", data)
	}
	lim := Defaults()
	lim.Document = 1024
	reversed := strings.Replace(pdf, "%%EOF", "4 0 obj << /Type /Catalog /Pages 5 0 R >> endobj\n5 0 obj << /Type /Pages /Kids [2 0 R 1 0 R] >> endobj\n%%EOF", 1)
	if pages, e := pdfPages(t.Context(), []byte(reversed), lim); e != nil || !strings.Contains(pages[0], "token rotation") {
		t.Fatal(e, pages)
	}
	var x Index
	x.ReadDocuments(t.Context(), c, lim)
	r := find(t, c, x, `text:"token rotation"`, 1)
	if r.Results[0].Matches[0].Locator != "page:2" || len(r.Results[0].Matches) != 1 {
		t.Fatal(r)
	}
	for _, s := range []string{"ENCRYPTED_PDF", "IMAGE_ONLY_PDF", "MALFORMED_PDF", "SIZE_LIMIT"} {
		if !strings.Contains(strings.Join(r.Coverage.Unavailable, " "), s) {
			t.Fatal(s, r)
		}
	}
	lim.Pages = 1
	if _, e := pdfPages(t.Context(), []byte(pdf), lim); e == nil {
		t.Fatal("pages")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, e := pdfPages(ctx, []byte(pdf), lim); e == nil {
		t.Fatal("cancel")
	}
}
func TestReadContainment(t *testing.T) {
	d := t.TempDir()
	other := t.TempDir()
	put(t, other, "a.md", "outside")
	root, e := os.OpenRoot(d)
	if e != nil {
		t.Fatal(e)
	}
	defer root.Close()
	if e = os.Symlink(other, filepath.Join(d, "link")); e != nil {
		t.Skip(e)
	}
	for _, name := range []string{"../a.md", "link/a.md"} {
		if _, e := Read(t.Context(), root, name, 100); e == nil {
			t.Fatal(name)
		}
	}
	if _, e := Resolve("root://docs/link", map[string]string{"docs": d}); e == nil {
		t.Fatal("root escape")
	}
}
