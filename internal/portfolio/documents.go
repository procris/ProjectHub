package portfolio

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	. "github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/platform"
	"github.com/procris/ProjectHub/internal/reuse"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"
)

func GrantKey(project, id string) string { return project + "/" + id }
func Scope(d Resource, roots map[string]string) (string, string, error) {
	bad := errors.New("UNSAFE_DOCUMENT")
	if d.Inactive || !slices.Contains([]string{"file", "directory", "obsidian"}, d.Type) {
		return "", "", bad
	}
	base, e := Resolve(d.Path, roots)
	if e != nil {
		return "", "", bad
	}
	raw := d.Path
	if rel, ok := strings.CutPrefix(raw, "root://"); ok {
		k, tail, _ := strings.Cut(rel, "/")
		raw = filepath.Join(roots[k], tail)
	}
	if filepath.Clean(raw) != base {
		return "", "", bad
	}
	name, e := platform.DocumentPath(d, roots)
	if e != nil || !Local(name) {
		return "", "", bad
	}
	if name != base {
		note := d.Note
		if !strings.HasSuffix(strings.ToLower(note), ".md") {
			note += ".md"
		}
		if !Relative(filepath.ToSlash(note)) || filepath.Join(base, note) != name {
			return "", "", bad
		}
	}
	st, e := os.Lstat(name)
	if e != nil || st.IsDir() != (d.Type == "directory") || !st.IsDir() && !st.Mode().IsRegular() {
		return "", "", bad
	}
	if filepath.Dir(name) == name || !eligible(filepath.Base(name)) || !st.IsDir() && !docExt(name) {
		return "", "", bad
	}
	for _, part := range strings.Split(filepath.ToSlash(strings.TrimPrefix(name, filepath.VolumeName(name))), "/") {
		if part != "" && (!reuse.Allowed(part) || strings.HasPrefix(part, ".") || strings.EqualFold(part, "machines")) {
			return "", "", bad
		}
	}
	return name, Seal([]string{d.ID, d.Type, d.Path, d.Note, name}), nil
}
func docExt(name string) bool {
	return slices.Contains([]string{".txt", ".md", ".markdown", ".pdf"}, strings.ToLower(filepath.Ext(name)))
}
func DocumentHit(p *Project, m Machine, e Evidence) (string, error) {
	for _, d := range p.Docs() {
		if d.ID == e.Resource {
			name, key, err := Scope(d, m.Roots)
			if err != nil || key != m.DocumentGrants[GrantKey(p.ID, d.ID)] {
				break
			}
			if d.Type == "directory" {
				if !Relative(e.Path) || !docExt(e.Path) {
					break
				}
				expected := filepath.Join(name, e.Path)
				actual, err := filepath.EvalSymlinks(expected)
				if err != nil || actual != expected {
					break
				}
				return actual, nil
			}
			return name, nil
		}
	}
	return "", errors.New("PERMISSION_CHANGED")
}
func (x *Index) ReadDocuments(ctx context.Context, c Catalog, lim Limits) {
	if x.Problems == nil {
		x.Problems = map[string][]string{}
	}
	for id, list := range x.Problems {
		x.Problems[id] = slices.DeleteFunc(list, func(s string) bool { return strings.HasPrefix(s, "doc:") })
	}
	x.Documents = map[string][]Document{}
	for _, p := range c.Projects {
		for _, d := range p.Docs() {
			grant := c.Machine.DocumentGrants[GrantKey(p.ID, d.ID)]
			if grant == "" {
				continue
			}
			problem := func(code string) { x.Problems[p.ID] = append(x.Problems[p.ID], "doc:"+d.ID+":"+code) }
			if ctx.Err() != nil {
				problem("CANCELLED")
				return
			}
			name, key, e := Scope(d, c.Machine.Roots)
			if e != nil || grant != key {
				problem("PERMISSION_CHANGED")
				continue
			}
			var tree Tree
			if d.Type == "directory" {
				lim.Manifest = lim.Document
				tree = Walk(ctx, name, lim, func(_ *os.Root, n string, isdir bool) bool { return isdir || docExt(n) })
			} else {
				root, e := os.OpenRoot(filepath.Dir(name))
				if e != nil {
					problem("UNREADABLE")
					continue
				}
				b, e := Read(ctx, root, filepath.Base(name), lim.Document)
				root.Close()
				x.Reads++
				if e != nil {
					problem(e.Error())
					continue
				}
				tree.Files = map[string][]byte{filepath.Base(name): b}
			}
			x.Reads += tree.Reads
			for _, msg := range tree.Problems {
				problem(msg)
			}
			for _, file := range slices.Sorted(maps.Keys(tree.Files)) {
				b := tree.Files[file]
				hash := reuse.Digest(b)
				add := func(text, locator string) {
					if text = normalize(text); text != "" {
						x.Documents[p.ID] = append(x.Documents[p.ID], Document{Evidence{Project: p.ID, Resource: d.ID, Kind: "document", Name: d.ID, Path: file, Locator: locator, Hash: hash, Basis: "approved", Reason: "TEXT", Confidence: "high", Freshness: "current"}, text})
					}
				}
				if strings.EqualFold(filepath.Ext(file), ".pdf") {
					pages, e := pdfPages(ctx, b, lim)
					if e != nil {
						problem(file + ":" + e.Error())
						continue
					}
					for i, page := range pages {
						add(page, fmt.Sprintf("page:%d", i+1))
					}
					continue
				}
				if !utf8.Valid(b) || bytes.IndexByte(b, 0) >= 0 {
					problem(file + ":BINARY")
					continue
				}
				if bytes.Count(b, []byte("\n")) > 100000 {
					problem(file + ":LINE_LIMIT")
					continue
				}
				lines := strings.Split(string(b), "\n")
				start := 0
				for i := 0; i <= len(lines); i++ {
					if i == len(lines) || strings.TrimSpace(lines[i]) == "" {
						if i > start {
							add(strings.Join(lines[start:i], " "), fmt.Sprintf("line:%d", start+1))
						}
						start = i + 1
					}
				}
			}
		}
	}
}
