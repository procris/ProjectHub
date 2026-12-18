package portfolio

import (
	"bytes"
	"context"
	"errors"
	. "github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/platform"
	"github.com/procris/ProjectHub/internal/reuse"
	"golang.org/x/text/unicode/norm"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"
)

type Limits struct{ Workers, Depth, Entries, Manifest, Lock, Document, Pages, Bytes int }

func Defaults() Limits {
	get := func(key string, n int) int {
		v, _ := strconv.Atoi(os.Getenv("PHUB_" + key))
		if v > 0 && v <= n*2 {
			return v
		}
		return n
	}
	return Limits{get("WORKERS", 4), get("DEPTH", 32), get("ENTRIES", 50000), get("MANIFEST_BYTES", 4<<20), get("LOCK_BYTES", 16<<20), get("DOCUMENT_BYTES", 8<<20), get("PDF_PAGES", 100), get("SCAN_BYTES", 64<<20)}
}
func Local(dir string) bool {
	return filepath.IsAbs(dir) && !strings.HasPrefix(dir, "//") && !strings.HasPrefix(dir, `\\`)
}
func Resolve(raw string, roots map[string]string) (string, error) {
	if rel, ok := strings.CutPrefix(raw, "root://"); ok {
		k, _, _ := strings.Cut(rel, "/")
		if !Local(roots[k]) {
			return "", errors.New("MISSING_ROOT")
		}
	} else if !Local(raw) {
		return "", errors.New("MISSING_ROOT")
	}
	dir, e := platform.Resolve(raw, roots)
	if e != nil || !Local(dir) {
		return "", errors.New("MISSING_ROOT")
	}
	return dir, nil
}
func eligible(name string) bool {
	if name == ".gitignore" {
		return true
	}
	if strings.HasPrefix(name, ".") || !reuse.Allowed(name) || !norm.NFC.IsNormalString(name) {
		return false
	}
	return !slices.Contains([]string{"node_modules", "venv", "env", "__pycache__", "vendor", "generated", "build", "target", "dist", "out", "coverage", "bower_components", "site-packages", "__pypackages__", "machines", "cache", "tmp"}, strings.ToLower(name))
}

// Read verifies the leaf identity after opening it through a confined root.
func Read(ctx context.Context, root *os.Root, name string, limit int) ([]byte, error) {
	if !Relative(name) {
		return nil, errors.New("UNSAFE_PATH")
	}
	prefix := ""
	var info os.FileInfo
	for _, part := range strings.Split(name, "/") {
		prefix = path.Join(prefix, part)
		v, e := root.Lstat(prefix)
		if e != nil || v.Mode()&os.ModeSymlink != 0 {
			return nil, errors.New("UNSAFE_PATH")
		}
		info = v
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("SPECIAL_FILE")
	}
	if info.Size() > int64(limit) {
		return nil, errors.New("SIZE_LIMIT")
	}
	f, e := root.Open(name)
	if e != nil {
		return nil, errors.New("UNREADABLE")
	}
	defer f.Close()
	st, e := f.Stat()
	if e != nil || !os.SameFile(info, st) {
		return nil, errors.New("INPUT_CHANGED")
	}
	var buf bytes.Buffer
	buf.Grow(int(info.Size()))
	for {
		if ctx.Err() != nil {
			return nil, errors.New("CANCELLED")
		}
		n, e := io.CopyN(&buf, f, int64(min(65536, limit+1-buf.Len())))
		if buf.Len() > limit {
			return nil, errors.New("SIZE_LIMIT")
		}
		if e == io.EOF {
			break
		}
		if e != nil || n == 0 {
			return nil, errors.New("UNREADABLE")
		}
	}
	if int64(buf.Len()) != info.Size() {
		return nil, errors.New("INPUT_CHANGED")
	}
	return buf.Bytes(), nil
}

type rule struct {
	base, pattern string
	neg, dir      bool
}

func ignored(rules []rule, file string, dir bool) bool {
	skip := false
	for _, r := range rules {
		if r.dir && !dir {
			continue
		}
		rel := strings.TrimPrefix(file, r.base)
		if (Component{Include: []string{r.pattern}}).Match(rel) {
			skip = !r.neg
		}
	}
	return skip
}

type Tree struct {
	Files    map[string][]byte
	Problems []string
	Reads    int
}

func (t *Tree) issue(file, code string) {
	if len(t.Problems) < 100 {
		t.Problems = append(t.Problems, Safe(file)+":"+code)
	}
}

type Visitor func(root *os.Root, name string, dir bool) bool

// Walk uses bounded directory reads. Returning false prunes a directory or skips a leaf.
func Walk(ctx context.Context, dir string, lim Limits, visit Visitor) Tree {
	t := Tree{Files: map[string][]byte{}}
	if !Local(dir) {
		t.issue(".", "MISSING_ROOT")
		return t
	}
	identity, e := os.Lstat(dir)
	if e != nil || !identity.IsDir() {
		t.issue(".", "MISSING_ROOT")
		return t
	}
	root, e := os.OpenRoot(dir)
	if e != nil {
		t.issue(".", "MISSING_ROOT")
		return t
	}
	defer root.Close()
	if st, e := root.Stat("."); e != nil || !os.SameFile(identity, st) {
		t.issue(".", "INPUT_CHANGED")
		return t
	}
	left, budget := lim.Entries, lim.Bytes
	var walk func(string, int, []rule)
	walk = func(folder string, depth int, rules []rule) {
		if ctx.Err() != nil {
			t.issue(folder, "CANCELLED")
			return
		}
		if depth > lim.Depth {
			t.issue(folder, "DEPTH_LIMIT")
			return
		}
		d, e := root.Open(folder)
		if e != nil {
			t.issue(folder, "UNREADABLE")
			return
		}
		entries, e := d.ReadDir(left + 1)
		d.Close()
		if e != nil && e != io.EOF {
			t.issue(folder, "UNREADABLE")
			return
		}
		left -= len(entries)
		if left < 0 {
			t.issue(folder, "ENTRY_LIMIT")
			return
		}
		slices.SortFunc(entries, func(a, b os.DirEntry) int { return strings.Compare(a.Name(), b.Name()) })
		ignore := path.Join(folder, ".gitignore")
		if _, e := root.Lstat(ignore); e == nil {
			b, e := Read(ctx, root, ignore, min(128<<10, budget))
			t.Reads++
			if e != nil {
				t.issue(ignore, e.Error())
				return
			}
			budget -= len(b)
			for _, line := range strings.Split(string(b), "\n") {
				line = strings.TrimSpace(line)
				if line == "" || strings.HasPrefix(line, "#") {
					continue
				}
				neg := strings.HasPrefix(line, "!")
				line = strings.TrimPrefix(line, "!")
				isdir := strings.HasSuffix(line, "/")
				line = strings.TrimSuffix(line, "/")
				if !strings.Contains(line, "/") {
					line = "**/" + line
				}
				line = strings.TrimPrefix(line, "/")
				if len(rules) >= 1024 || !ValidPatterns([]string{line}, nil) {
					t.issue(ignore, "IGNORE_UNSUPPORTED")
					return
				}
				base := ""
				if folder != "." {
					base = folder + "/"
				}
				rules = append(rules, rule{base, line, neg, isdir})
			}
		}
		seen := map[string]bool{}
		for _, entry := range entries {
			if left < 0 {
				return
			}
			if ctx.Err() != nil {
				t.issue(folder, "CANCELLED")
				return
			}
			part := entry.Name()
			name := path.Join(folder, part)
			if part == ".gitignore" || !eligible(part) || ignored(rules, name, entry.IsDir()) {
				continue
			}
			key := strings.ToLower(part)
			if seen[key] {
				t.issue(name, "CASE_ALIAS")
				continue
			}
			seen[key] = true
			if entry.Type()&os.ModeSymlink != 0 {
				continue
			}
			if !entry.IsDir() && !entry.Type().IsRegular() {
				t.issue(name, "SPECIAL_FILE")
				continue
			}
			if !visit(root, name, entry.IsDir()) {
				continue
			}
			if entry.IsDir() {
				walk(name, depth+1, rules)
				continue
			}
			if language(name) != "" && !manifest(name) {
				t.Files[name] = nil
				continue
			}
			maxSize := lim.Manifest
			if part == "package-lock.json" {
				maxSize = lim.Lock
			}
			b, e := Read(ctx, root, name, min(budget, maxSize))
			t.Reads++
			if e != nil {
				t.issue(name, e.Error())
				continue
			}
			budget -= len(b)
			if !strings.EqualFold(path.Ext(name), ".pdf") && (!utf8.Valid(b) || bytes.IndexByte(b, 0) >= 0) {
				t.issue(name, "BINARY")
				continue
			}
			t.Files[name] = b
		}
	}
	walk(".", 0, nil)
	return t
}
func language(file string) string {
	return map[string]string{".py": "python", ".java": "java", ".kt": "kotlin", ".js": "javascript", ".jsx": "javascript", ".mjs": "javascript", ".cjs": "javascript", ".ts": "typescript", ".tsx": "typescript", ".go": "go"}[path.Ext(file)]
}
func manifest(file string) bool {
	name := path.Base(file)
	return slices.Contains([]string{"package.json", "package-lock.json", "pom.xml", "pyproject.toml", "build.gradle", "build.gradle.kts", "gradle.properties", "libs.versions.toml", "go.mod"}, name) || strings.HasPrefix(name, "requirements") && strings.HasSuffix(name, ".txt")
}
func moduleFile(file string) bool {
	return manifest(file) && !slices.Contains([]string{"package-lock.json", "gradle.properties", "libs.versions.toml"}, path.Base(file))
}
func codeTree(ctx context.Context, dir string, lim Limits) Tree {
	return Walk(ctx, dir, lim, func(root *os.Root, name string, dir bool) bool {
		if dir {
			_, e := root.Lstat(name + "/.git")
			return os.IsNotExist(e)
		}
		return manifest(name) || language(name) != "" && !strings.Contains(name, ".min.") && !strings.Contains(name, ".generated.")
	})
}

type job struct{ owner, repo string }

func Refresh(ctx context.Context, c Catalog, old Index, lim Limits) Index {
	x := Index{Rows: map[string][]Evidence{}, Problems: map[string][]string{}, Cache: map[string][]Evidence{}}
	owners := map[string][]job{}
	for _, p := range c.Projects {
		for _, r := range p.Repos {
			if r.Inactive {
				continue
			}
			dir, _ := Resolve(r.Path, c.Machine.Roots)
			owners[dir] = append(owners[dir], job{p.ID, r.ID})
		}
	}
	queue := make(chan string)
	var wg sync.WaitGroup
	var mu sync.Mutex
	for range max(1, lim.Workers) {
		wg.Go(func() {
			for dir := range queue {
				// Raw manifests live only for this worker's current root.
				tree := codeTree(ctx, dir, lim)
				rows, problems, cache := extract(ctx, tree, old.Cache)
				mu.Lock()
				x.Reads += tree.Reads
				for k, v := range cache {
					if _, ok := old.Cache[k]; !ok {
						x.Parsed++
					}
					x.Cache[k] = v
				}
				for _, j := range owners[dir] {
					for _, row := range rows {
						row.Project = j.owner
						row.Repo = j.repo
						x.Rows[j.owner] = append(x.Rows[j.owner], row)
					}
					for _, msg := range problems {
						x.Problems[j.owner] = append(x.Problems[j.owner], j.repo+":"+msg)
					}
				}
				mu.Unlock()
			}
		})
	}
	for dir := range owners {
		queue <- dir
	}
	close(queue)
	wg.Wait()
	for _, rows := range x.Rows {
		slices.SortStableFunc(rows, func(a, b Evidence) int {
			return strings.Compare(a.Repo+"\x00"+a.Module+"\x00"+a.Path+"\x00"+a.Locator+"\x00"+a.Name, b.Repo+"\x00"+b.Module+"\x00"+b.Path+"\x00"+b.Locator+"\x00"+b.Name)
		})
	}
	return x
}
