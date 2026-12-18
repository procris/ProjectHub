package portfolio

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/pelletier/go-toml/v2"
	. "github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/reuse"
	"maps"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

type module struct {
	dir, hash string
	tree      Tree
	files     []string
	rows      []Evidence
	problems  []string
}

func extract(ctx context.Context, t Tree, old map[string][]Evidence) ([]Evidence, []string, map[string][]Evidence) {
	problems := slices.Clone(t.Problems)
	cache := map[string][]Evidence{}
	var rows []Evidence
	modules := map[string]*module{}
	hashes := map[string]string{}
	for file, b := range t.Files {
		if moduleFile(file) {
			modules[path.Dir(file)] = &module{dir: path.Dir(file), tree: t}
		}
		if b != nil {
			hashes[file] = reuse.Digest(b)
		}
	}
	if modules["."] == nil {
		modules["."] = &module{dir: ".", tree: t}
	}
	for _, name := range slices.Sorted(maps.Keys(t.Files)) {
		dir := path.Dir(name)
		for modules[dir] == nil {
			dir = path.Dir(dir)
		}
		modules[dir].files = append(modules[dir].files, name)
	}
	for _, dir := range slices.Sorted(maps.Keys(modules)) {
		if ctx.Err() != nil {
			return nil, []string{"CANCELLED"}, cache
		}
		m := modules[dir]
		if len(m.files) == 0 {
			continue
		}
		inputs := map[string]string{}
		for _, file := range m.files {
			inputs[file] = hashes[file]
		}
		for d := dir; ; d = path.Dir(d) {
			for _, name := range []string{"gradle.properties", "gradle/libs.versions.toml"} {
				f := path.Join(d, name)
				inputs[f] = hashes[f]
			}
			if d == "." {
				break
			}
		}
		pom := path.Join(dir, "pom.xml")
		for range 16 {
			if _, ok := hashes[pom]; !ok {
				break
			}
			inputs[pom] = hashes[pom]
			next := relativeParent(pom, t.Files[pom])
			if next == "" || next == pom {
				break
			}
			pom = next
		}
		m.hash = Seal([]any{"extract-1", dir, inputs})
		if cached, ok := old[m.hash]; ok {
			cache[m.hash] = cached
			rows = append(rows, cached...)
			continue
		}
		for _, file := range m.files {
			if ctx.Err() != nil {
				return nil, []string{"CANCELLED"}, cache
			}
			b := t.Files[file]
			switch path.Base(file) {
			case "package.json":
				m.npm(file, b)
			case "pyproject.toml":
				m.python(file, b)
			case "pom.xml":
				m.maven(file)
			case "build.gradle", "build.gradle.kts":
				m.gradle(file, b)
			case "go.mod":
				if strings.HasPrefix(strings.TrimSpace(string(b)), "module ") {
					m.lang(file, "go", "manifest")
				}
			default:
				if strings.HasPrefix(path.Base(file), "requirements") && path.Ext(file) == ".txt" {
					m.python(file, b)
				} else if lang := language(file); lang != "" {
					m.lang(file, lang, "source")
				}
			}
		}
		versions := map[string]string{}
		for _, e := range m.rows {
			if e.Version != "" {
				k := e.Kind + ":" + e.Name
				if prior := versions[k]; prior != "" && prior != e.Version {
					versions[k] = "!"
				} else {
					versions[k] = e.Version
				}
			}
		}
		for i, e := range m.rows {
			if versions[e.Kind+":"+e.Name] == "!" {
				m.rows[i].Version = ""
				m.rows[i].Reason = "CONFLICT"
				m.rows[i].Confidence = "low"
			}
		}
		if len(m.problems) == 0 {
			cache[m.hash] = m.rows
		}
		rows = append(rows, m.rows...)
		problems = append(problems, m.problems...)
	}
	return rows, problems, cache
}
func (m *module) problem(file, reason string) { m.problems = append(m.problems, file+":"+reason) }
func (m *module) lang(file, name, basis string) {
	m.rows = append(m.rows, Evidence{Module: m.dir, Ecosystem: name, Name: name, Kind: "language", Path: file, Locator: basis, Basis: basis, Hash: m.hash, Confidence: "high", Reason: "PRESENT", Freshness: "current"})
}

var safeDecl = regexp.MustCompile(`^[\w.{}$*+^~<>=,! -]{1,160}$`)

func (m *module) record(file, eco, kind, name, raw, version, basis, locator string, support ...string) {
	if name == "" || strings.HasPrefix(name, "/") || strings.Contains(name, "..") || strings.ContainsAny(name, ":\\ \n\r") || len(name) > 200 || Safe(name) != name {
		return
	}
	if raw != "" && !safeDecl.MatchString(raw) {
		raw = "[redacted]"
	}
	reason, confidence := "EXACT", "high"
	if version != "" && !stable.MatchString(version) && !nonstable.MatchString(version) {
		version = ""
	}
	if version == "" {
		reason = "UNKNOWN"
		confidence = "low"
		if strings.ContainsAny(raw, "^*~<>,") {
			reason = "CONSTRAINED"
		}
		if basis == "conflict" {
			reason = "CONFLICT"
		}
	} else if !stable.MatchString(version) {
		reason = "NONSTABLE"
	} else if basis == "lock" {
		reason = "RESOLVED"
	}
	m.rows = append(m.rows, Evidence{Module: m.dir, Ecosystem: eco, Kind: kind, Name: name, Declared: raw, Version: version, Basis: basis, Locator: locator, Path: file, Supporting: support, Hash: m.hash, Freshness: "current", Reason: reason, Confidence: confidence})
}
func (m *module) dep(file, eco, name, raw, v, basis, loc string, support ...string) {
	m.record(file, eco, "dependency", name, raw, v, basis, loc, support...)
	framework := map[string]string{"npm:react": "react", "npm:vue": "vue", "npm:next": "next", "npm:@angular/core": "angular", "python:django": "django", "python:flask": "flask", "python:fastapi": "fastapi"}[eco+":"+name]
	if framework != "" {
		m.record(file, eco, "framework", framework, raw, v, basis, loc, support...)
	}
}

var requirement = regexp.MustCompile(`^([A-Za-z0-9][A-Za-z0-9_.-]*)(?:\[[^\]]+\])?\s*(.*)$`)

func (m *module) python(file string, b []byte) {
	parse := func(line, loc string) {
		line = strings.TrimSpace(strings.SplitN(line, "#", 2)[0])
		if line == "" {
			return
		}
		match := requirement.FindStringSubmatch(line)
		if match == nil || strings.Contains(line, "://") && !strings.Contains(line, " @ ") {
			m.problem(file, "UNSUPPORTED_REQUIREMENT")
			return
		}
		v := ""
		if strings.HasPrefix(match[2], "==") {
			v = strings.TrimSpace(match[2][2:])
		}
		m.dep(file, "python", pythonName(match[1]), match[2], v, "declaration", loc)
	}
	start := len(m.rows)
	if path.Base(file) == "pyproject.toml" {
		var doc struct {
			Project struct {
				Name                  string
				Dependencies, Dynamic []string
			}
			Tool struct {
				Poetry struct {
					Name         string
					Dependencies map[string]any
				}
			}
		}
		if toml.Unmarshal(b, &doc) != nil {
			m.problem(file, "INVALID_TOML")
			return
		}
		for i, d := range doc.Project.Dependencies {
			parse(d, fmt.Sprintf("project.dependencies[%d]", i))
		}
		if slices.Contains(doc.Project.Dynamic, "dependencies") {
			m.problem(file, "DYNAMIC_DEPENDENCIES")
		}
		for _, k := range slices.Sorted(maps.Keys(doc.Tool.Poetry.Dependencies)) {
			raw, _ := doc.Tool.Poetry.Dependencies[k].(string)
			if k != "python" {
				m.dep(file, "python", pythonName(k), raw, strings.TrimPrefix(raw, "=="), "poetry", "tool.poetry.dependencies."+k)
			}
		}
		if doc.Project.Name != "" || doc.Tool.Poetry.Name != "" || len(doc.Tool.Poetry.Dependencies) > 0 {
			m.lang(file, "python", "manifest")
			return
		}
	} else {
		for i, line := range strings.Split(string(b), "\n") {
			parse(line, strconv.Itoa(i+1))
		}
	}
	if len(m.rows) > start {
		m.lang(file, "python", "manifest")
	}
}

type npmPackage struct {
	Name, Version                                   string
	Dependencies, DevDependencies, PeerDependencies map[string]string
}

func compatible(spec, v string) bool {
	if spec == v {
		return true
	}
	if !stable.MatchString(v) {
		return false
	}
	if spec == "*" {
		return true
	}
	if wildcard.MatchString(spec) {
		return strings.HasPrefix(v, strings.TrimSuffix(spec, "x"))
	}
	if !strings.HasPrefix(spec, "^") && !strings.HasPrefix(spec, "~") || !stable.MatchString(spec[1:]) {
		return false
	}
	a, b := strings.Split(spec[1:], "."), strings.Split(v, ".")
	for i := range a {
		if a[i] == b[i] {
			continue
		}
		if i == 0 || i == 1 && (spec[0] == '~' || a[0] == "0") || i == 2 && a[0] == "0" && a[1] == "0" && spec[0] == '^' {
			return false
		}
		return len(b[i]) > len(a[i]) || len(b[i]) == len(a[i]) && b[i] > a[i]
	}
	return true
}
func (m *module) npm(file string, b []byte) {
	var pkg npmPackage
	if json.Unmarshal(b, &pkg) != nil || !strings.HasPrefix(strings.TrimSpace(string(b)), "{") {
		m.problem(file, "INVALID_PACKAGE")
		return
	}
	if pkg.Name != "" || len(pkg.Dependencies)+len(pkg.DevDependencies) > 0 {
		m.lang(file, "javascript", "manifest")
	}
	var lock struct {
		LockfileVersion int
		Packages        map[string]npmPackage
	}
	lf := path.Join(m.dir, "package-lock.json")
	if data, ok := m.tree.Files[lf]; ok {
		if json.Unmarshal(data, &lock) != nil || lock.LockfileVersion != 2 && lock.LockfileVersion != 3 || lock.Packages == nil {
			m.problem(lf, "UNSUPPORTED_LOCK")
			lock.Packages = nil
		}
	}
	root := lock.Packages[""]
	for i, deps := range []map[string]string{pkg.Dependencies, pkg.DevDependencies, pkg.PeerDependencies} {
		for _, name := range slices.Sorted(maps.Keys(deps)) {
			raw := deps[name]
			loc := []string{"dependencies.", "devDependencies.", "peerDependencies."}[i] + name
			if i == 2 {
				m.record(file, "npm", "peer", name, raw, "", "peer", loc)
				continue
			}
			v, basis := raw, "declaration"
			var support []string
			if lock.Packages != nil {
				spec := []map[string]string{root.Dependencies, root.DevDependencies}[i][name]
				p, ok := lock.Packages["node_modules/"+name]
				support = []string{lf}
				if !ok || spec != raw || p.Name != "" && p.Name != name || !compatible(raw, p.Version) {
					v = ""
					basis = "conflict"
				} else {
					v = p.Version
					basis = "lock"
				}
			}
			m.dep(file, "npm", name, raw, v, basis, loc, support...)
		}
	}
	for _, key := range slices.Sorted(maps.Keys(lock.Packages)) {
		if name, ok := strings.CutPrefix(key, "node_modules/"); ok && pkg.Dependencies[name] == "" && pkg.DevDependencies[name] == "" {
			m.record(lf, "npm", "indirect", name, "", "", "detached", "packages."+key)
		}
	}
}
