package application

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/gitcli"
	"github.com/procris/ProjectHub/internal/portfolio"
)

type Discovery struct {
	Schema      int               `json:"schema"`
	Complete    bool              `json:"complete"`
	Lines       []string          `json:"-"`
	Candidates  []Candidate       `json:"candidates"`
	Diagnostics []string          `json:"diagnostics"`
	Hashes      map[string]string `json:"hashes"`
	catalog     domain.Catalog
	inputs      map[string]discoveryInput
}

type Candidate struct {
	ID          string   `json:"id"`
	Path        string   `json:"path"`
	Title       string   `json:"title"`
	Selectable  bool     `json:"selectable"`
	Nested      bool     `json:"nested"`
	Kind        string   `json:"kind"`
	Disposition string   `json:"disposition"`
	Reason      string   `json:"reason"`
	Owner       string   `json:"owner,omitempty"`
	Common      string   `json:"common,omitempty"`
	Ref         string   `json:"ref,omitempty"`
	Modules     []string `json:"modules,omitempty"`
	Languages   []string `json:"languages,omitempty"`
	Evidence    []string `json:"evidence,omitempty"`
	Problems    []string `json:"problems,omitempty"`
}

type discoveryInput struct {
	Candidate
	dir, common, admin string
	info, marker       os.FileInfo
}

func discoveryID(s string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(s)))[:24] }

func (d *Discovery) problem(code string) {
	d.Complete = false
	if len(d.Diagnostics) < 100 {
		d.Diagnostics = append(d.Diagnostics, code)
	}
}

func (a App) Discover(ctx context.Context, roots []string, depth int, exclude []string) (Discovery, error) {
	lim := portfolio.Defaults()
	if len(roots) == 0 || depth < 0 || depth > lim.Depth || !domain.ValidPatterns(exclude, nil) {
		return Discovery{}, errors.New("INVALID_DISCOVERY")
	}
	c, err := a.ReadOnly()
	if err != nil {
		return Discovery{}, err
	}
	d := Discovery{Schema: 1, Complete: true, Candidates: []Candidate{}, Diagnostics: []string{}, Hashes: map[string]string{}, catalog: c, inputs: map[string]discoveryInput{}}
	if len(c.Diagnostics) > 0 {
		d.problem("CATALOG_INCOMPLETE")
	}
	owners := map[string]string{}
	for _, p := range c.Projects {
		d.Hashes[p.ID] = p.Hash
		record := func(raw string) {
			if dir, e := portfolio.Resolve(raw, c.Machine.Roots); e == nil {
				key := strings.ToLower(dir)
				if owners[key] != "" && owners[key] != p.ID {
					d.problem("MULTIPLE_OWNERS")
				}
				owners[key] = p.ID
			}
		}
		for _, r := range p.Repos {
			record(r.Path)
		}
		for _, r := range p.Resources {
			if r.Type == "directory" {
				record(r.Path)
			}
		}
	}
	type scope struct{ key, dir string }
	var scopes []scope
	roots = slices.Clone(roots)
	slices.Sort(roots)
	for _, key := range slices.Compact(roots) {
		if !domain.ID(key) || c.Machine.Roots[key] == "" {
			return Discovery{}, errors.New("UNKNOWN_ROOT")
		}
		dir, e := portfolio.Resolve("root://"+key, c.Machine.Roots)
		if e != nil {
			d.problem(key + ":MISSING_ROOT")
			continue
		}
		scopes = append(scopes, scope{key, dir})
	}
	// Prefer the outer mapping regardless of selection order.
	slices.SortStableFunc(scopes, func(a, b scope) int { return len(a.dir) - len(b.dir) })
	repos := map[string]string{}
	manifests := map[string]map[string]bool{}
	languages := map[string]map[string]bool{}
	names := map[string]string{}
	add := func(m map[string]map[string]bool, dir, value string) {
		if m[dir] == nil {
			m[dir] = map[string]bool{}
		}
		m[dir][value] = true
	}
	filter := domain.Component{Exclude: exclude}
	for _, s := range scopes {
		if err := ctx.Err(); err != nil {
			return Discovery{}, err
		}
		visitDir := func(dir, rel string, err error) {
			if names[dir] == "" {
				names[dir] = strings.TrimSuffix("root://"+s.key+"/"+rel, "/")
			}
			if !os.IsNotExist(err) {
				repos[dir] = names[dir]
			}
		}
		_, err := os.Lstat(filepath.Join(s.dir, ".git"))
		visitDir(s.dir, "", err)
		tree := portfolio.Walk(ctx, s.dir, lim, func(root *os.Root, name string, isDir bool) bool {
			if !filter.Match(name) || domain.Safe(name) != name || strings.ContainsAny(name, `:\`) {
				return false
			}
			if isDir {
				if strings.Count(name, "/") >= depth {
					return false
				}
				_, err := root.Lstat(name + "/.git")
				visitDir(filepath.Join(s.dir, name), name, err)
				return true
			}
			dir := filepath.Join(s.dir, path.Dir(name))
			base := path.Base(name)
			if discoveryManifest(base) {
				add(manifests, dir, base)
			}
			if lang := discoveryLanguages[path.Ext(base)]; lang != "" && !strings.Contains(base, ".min.") && !strings.Contains(base, ".generated.") {
				add(languages, dir, lang)
			}
			return false
		})
		for _, problem := range tree.Problems {
			code := problem[strings.LastIndex(problem, ":")+1:]
			d.problem(s.key + ":" + code)
		}
	}
	if err := ctx.Err(); err != nil {
		return Discovery{}, err
	}
	dirs := map[string]*discoveryInput{}
	nearest := func(dir string, gitOnly bool) *discoveryInput {
		for {
			if v := dirs[dir]; v != nil && (!gitOnly || repos[dir] != "") {
				return v
			}
			if dir == filepath.Dir(dir) {
				return nil
			}
			dir = filepath.Dir(dir)
		}
	}
	newInput := func(dir string) *discoveryInput {
		raw := names[dir]
		v := &discoveryInput{dir: dir, Candidate: Candidate{ID: discoveryID(raw), Path: raw, Title: path.Base(raw), Selectable: true, Kind: "unversioned", Disposition: "suggested", Reason: "MANIFEST"}}
		dirs[dir] = v
		return v
	}
	for dir := range repos {
		newInput(dir)
	}
	for dir, files := range manifests {
		v := nearest(dir, true)
		if v == nil {
			v = newInput(dir)
		}
		rel, _ := filepath.Rel(v.dir, dir)
		rel = filepath.ToSlash(rel)
		v.Modules = append(v.Modules, rel)
		for file := range files {
			v.Evidence = append(v.Evidence, path.Join(rel, file))
		}
	}
	for dir, langs := range languages {
		if v := nearest(dir, false); v != nil {
			for l := range langs {
				v.Languages = append(v.Languages, l)
			}
		}
	}
	var ordered []string
	for dir := range dirs {
		ordered = append(ordered, dir)
	}
	slices.Sort(ordered)
	seen := map[string]bool{}
	for _, dir := range ordered {
		if err := ctx.Err(); err != nil {
			return Discovery{}, err
		}
		v := dirs[dir]
		slices.Sort(v.Modules)
		slices.Sort(v.Evidence)
		slices.Sort(v.Languages)
		v.Languages = slices.Compact(v.Languages)
		key := strings.ToLower(dir)
		if seen[key] {
			d.problem("CASE_ALIAS")
			continue
		}
		seen[key] = true
		v.Nested = filepath.Dir(dir) != dir && nearest(filepath.Dir(dir), true) != nil
		if err := v.inspect(ctx, c.Machine.Roots, repos[dir] != ""); err != nil {
			v.Selectable = false
			v.Disposition = "blocked"
			v.Reason = err.Error()
			v.Problems = []string{v.Reason}
			d.problem(v.Path + ":" + v.Reason)
		} else if v.Nested {
			v.Disposition = "excluded"
			if v.Kind == "repository" {
				v.Reason = "NESTED_REPOSITORY"
			}
		}
		if owner := owners[key]; owner != "" {
			v.Owner = owner
			v.Disposition = "registered"
			v.Reason = "ALREADY_REGISTERED"
			v.Selectable = false
		}
		input := *v
		input.Evidence = slices.Clone(v.Evidence)
		d.inputs[v.Path] = input
		d.Candidates = append(d.Candidates, v.Candidate)
		fields := []string{v.Path, v.Title, v.Kind, v.Disposition, v.Reason, v.Owner, v.Ref, v.Common, strings.Join(v.Languages, ","), strings.Join(v.Modules, ","), strings.Join(v.Evidence, ",")}
		d.Lines = append(d.Lines, strings.Join(slices.DeleteFunc(fields, func(s string) bool { return s == "" }), " · "))
	}
	d.Lines = append(d.Lines, d.Diagnostics...)
	return d, ctx.Err()
}

var discoveryLanguages = map[string]string{".py": "python", ".java": "java", ".kt": "kotlin", ".js": "javascript", ".jsx": "javascript", ".mjs": "javascript", ".cjs": "javascript", ".ts": "typescript", ".tsx": "typescript", ".go": "go"}

func discoveryManifest(base string) bool {
	switch base {
	case "pom.xml", "package.json", "build.gradle", "build.gradle.kts", "pyproject.toml", "go.mod":
		return true
	}
	return strings.HasPrefix(base, "requirements") && strings.HasSuffix(base, ".txt")
}

func (v *discoveryInput) inspect(ctx context.Context, roots map[string]string, git bool) error {
	dir, err := portfolio.Resolve(v.Path, roots)
	if err != nil || dir != v.dir {
		return errors.New("INPUT_CHANGED")
	}
	v.info, err = os.Stat(dir)
	if err != nil || !v.info.IsDir() {
		return errors.New("MISSING_ROOT")
	}
	v.marker, err = os.Lstat(filepath.Join(dir, ".git"))
	if !git {
		if !os.IsNotExist(err) {
			return errors.New("INPUT_CHANGED")
		}
		for _, f := range v.Evidence {
			st, e := os.Lstat(filepath.Join(dir, f))
			if e != nil || !st.Mode().IsRegular() {
				return errors.New("INVALID_MANIFEST")
			}
		}
		return nil
	}
	v.Kind = "repository"
	v.Reason = "GIT_ROOT"
	if err != nil || (!v.marker.IsDir() && !v.marker.Mode().IsRegular()) || v.marker.Size() > 65536 && !v.marker.IsDir() {
		return errors.New("INVALID_GIT_MARKER")
	}
	if _, err = gitcli.Evidence(ctx, dir, "root"); err != nil {
		return errors.New("INVALID_GIT_ROOT")
	}
	canonical := func(op string) string {
		raw, e := gitcli.Evidence(ctx, dir, op)
		if e != nil || !portfolio.Local(raw) {
			return ""
		}
		p, _ := filepath.EvalSymlinks(raw)
		return p
	}
	v.admin = canonical("dir")
	v.common = canonical("common")
	if v.admin == "" || v.common == "" {
		return errors.New("INVALID_GIT_DIRECTORY")
	}
	v.Common = discoveryID(v.common)
	if v.admin != v.common {
		v.Kind = "worktree"
		v.Reason = "LINKED_WORKTREE"
	} else if strings.Contains(filepath.ToSlash(v.common), "/.git/modules/") {
		v.Kind = "submodule"
		v.Reason = "SUBMODULE"
		v.Nested = true
	}
	ref, e := gitcli.Evidence(ctx, dir, "branch")
	if e != nil || !domain.Ref(ref) {
		if head, err := gitcli.Evidence(ctx, dir, "head", "HEAD"); err == nil && domain.SHA(head) {
			v.Selectable = false
			v.Disposition = "excluded"
			v.Reason = "DETACHED_HEAD"
			v.Problems = []string{v.Reason}
			return nil
		}
		return errors.New("NO_LOCAL_BRANCH")
	}
	v.Ref = ref
	return nil
}
