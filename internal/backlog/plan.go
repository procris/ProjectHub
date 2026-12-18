// Package backlog imports a local Backlog.md collection into a separate home.
package backlog

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/procris/ProjectHub/internal/domain"
	"go.yaml.in/yaml/v3"
)

const (
	manifestFile = "backlog-manifest.md"
	reportFile   = "backlog-report.md"
	countFile    = "backlog-counts.json"
	journalFile  = ".backlog-pending"
)

type Plan struct {
	Schema      int                          `json:"schema"`
	Complete    bool                         `json:"complete"`
	Project     string                       `json:"project_id"`
	Counts      map[string]int               `json:"counts"`
	Fields      map[string]map[string]string `json:"fields"`
	Records     []Record                     `json:"records"`
	Diagnostics []string                     `json:"diagnostics"`
	Lines       []string                     `json:"-"`

	roots    roots
	options  map[string]string
	files    map[string][]byte
	op       operation
	approved bool
}

type Record struct {
	File     string `json:"file"`
	Native   string `json:"native_id,omitempty"`
	Result   string `json:"result"`
	Previous string `json:"previous_hash,omitempty"`
	Input    string `json:"input_hash,omitempty"`
	Status   string `json:"status,omitempty"`
	Priority string `json:"priority,omitempty"`
}

type provenance struct {
	File, Lifecycle, Input, Target, Native, Status, Priority string
	Created                                                  time.Time
	Metadata                                                 fields
	Links                                                    []string
}
type manifest struct {
	Schema, MappingVersion        int
	Namespace, Project, Workspace string
	Tasks                         map[string]provenance
	Exclusions                    []string
	Diagnostics                   []string
	Timezone                      string
	Config                        fields
	ConfigHash                    string
}

const header = "# Backlog.md import\n\n```json\n"
const footer = "\n```\n"

func identity(namespace, kind, id string) string {
	return kind + "-" + seal([]string{namespace, kind, id})[:32]
}
func taskPath(project, id string) string { return "projects/" + project + "/tasks/" + id + ".md" }
func projectPath(project string) string  { return "projects/" + project + "/project.md" }

func load(ns string, t tree) (manifest, error) {
	project := identity(ns, "project", "")
	w := identity(ns, "workspace", "")
	m := manifest{Schema: 1, MappingVersion: 1, Namespace: ns, Project: project, Workspace: w, Tasks: map[string]provenance{}}
	if len(t.hash) == 0 {
		return m, nil
	}
	data := string(t.data[manifestFile])
	body, ok := strings.CutPrefix(data, header)
	if !ok {
		return m, foreign
	}
	body, ok = strings.CutSuffix(body, footer)
	m = manifest{}
	if !ok || json.Unmarshal([]byte(body), &m) != nil || m.Schema != 1 || m.MappingVersion != 1 || m.Namespace != ns ||
		m.Project != project || m.Workspace != w || m.Tasks == nil || len(m.Tasks) > 10000 {
		return m, foreign
	}
	for id, v := range m.Tasks {
		if v.Native != identity(ns, "task", id) || !domain.Relative(v.File) || !domain.SHA(v.Input) || !domain.SHA(v.Target) {
			return m, foreign
		}
	}
	for file, id := range map[string]string{"workspace.md": w, projectPath(project): project} {
		f, _, e := parse(t.data[file])
		if e != nil || f.text("id") != id || f.text("kind") != strings.Split(id, "-")[0] || f.text("schema") != "1" {
			return m, foreign
		}
	}
	return m, nil
}

func (p *Plan) native(file string, d domain.Doc, v any) error {
	if e := domain.Validate(d, v); e != nil {
		return e
	}
	b, e := yaml.Marshal(v)
	if e != nil {
		return e
	}
	p.files[file] = []byte("---\n" + string(b) + "---\n" + d.Body)
	return nil
}
func (p *Plan) warn(file, key, code string) {
	p.Counts["field_warnings"]++
	p.Diagnostics = append(p.Diagnostics, file+": "+key+" "+code)
}
func (p *Plan) add(r Record, reason string, blocked bool) {
	p.Counts[r.Result]++
	p.Records = append(p.Records, r)
	if reason != "" {
		p.Diagnostics = append(p.Diagnostics, r.File+": "+reason)
	}
	if blocked {
		p.Complete = false
	}
}

type input struct {
	file, life, body string
	f                fields
}

func location(file string) string {
	if !strings.HasSuffix(strings.ToLower(file), ".md") {
		return ""
	}
	switch {
	case strings.HasPrefix(file, "archive/tasks/"):
		return "archived"
	case strings.HasPrefix(file, "completed/"):
		return "completed"
	case strings.HasPrefix(file, "tasks/"):
		return "active"
	}
	return ""
}

func (p *Plan) inventory(src tree, m *manifest) (fields, map[string]input) {
	cfg := fields{}
	m.Config = nil
	m.ConfigHash = ""
	p.Fields = map[string]map[string]string{}
	tasks := map[string]input{}
	duplicates := map[string]bool{}
	for _, file := range slices.Sorted(maps.Keys(src.hash)) {
		h := src.hash[file]
		if h == "dir" {
			continue
		}
		r := Record{File: file, Input: h}
		if p.options["file:"+file] == "exclude" {
			m.Exclusions = append(m.Exclusions, file)
			r.Result = "excluded"
			p.add(r, "EXCLUDED", false)
			continue
		}
		if h == "unsafe" {
			r.Result = "invalid"
			p.add(r, "UNSAFE_LINK_OR_SPECIAL_FILE", true)
			continue
		}
		if file == "config.yml" {
			v, e := decode(src.data[file])
			if e != nil {
				r.Result = "invalid"
				p.add(r, e.Error(), true)
				continue
			}
			if _, ok := v["project_name"]; ok && (v.text("project_name") == "" || domain.Safe(v.text("project_name")) != v.text("project_name")) {
				r.Result = "invalid"
				p.add(r, "INVALID_PROJECT_NAME", true)
				continue
			}
			if raw, ok := v["statuses"]; ok {
				values, ok := raw.([]any)
				if !ok || len(values) != len(v.list("statuses")) {
					r.Result = "invalid"
					p.add(r, "INVALID_STATUSES", true)
					continue
				}
			}
			cfg = v
			p.describeFields(file, v)
			m.Config = p.metadata(file, cfg)
			m.ConfigHash = h
			continue
		}
		life := location(file)
		if life == "" {
			r.Result = "unsupported"
			p.add(r, "UNSUPPORTED_LAYOUT", false)
			continue
		}
		f, body, e := parse(src.data[file])
		if e != nil {
			r.Result = "invalid"
			p.add(r, e.Error(), true)
			continue
		}
		id := f.text("id")
		p.describeFields(file, f)
		if prev, ok := tasks[id]; ok || duplicates[id] {
			if ok {
				p.add(Record{File: prev.file, Result: "invalid"}, "DUPLICATE_ID", true)
			}
			delete(tasks, id)
			duplicates[id] = true
			r.Result = "invalid"
			p.add(r, "DUPLICATE_ID", true)
			continue
		}
		tasks[id] = input{file, life, body, f}
	}
	return cfg, tasks
}

// Record dispositions without exporting any YAML values to the CLI.
func (p *Plan) describeFields(file string, f fields) {
	dispositions := map[string]string{}
	for k, v := range f {
		decision := "inert"
		switch k {
		case "id":
			decision = "namespaced"
		case "project_name", "statuses", "title", "status", "priority":
			decision = "mapped"
		case "created_date", "updated_date":
			decision = "raw_or_converted"
		case "parent", "parent_task_id", "dependencies", "references":
			decision = "provenance_links"
		}
		if secret.MatchString(k) || sensitive(v) {
			decision = "unsafe_omitted"
		}
		dispositions[k] = decision
	}
	p.Fields[file] = dispositions
}

func (p *Plan) statuses(cfg fields, tasks map[string]input) map[string]string {
	status := map[string]string{"To Do": "todo", "In Progress": "doing", "Review": "review", "Done": "done"}
	for _, s := range cfg.list("statuses") {
		if _, ok := status[s]; !ok {
			status[s] = ""
		}
	}
	for _, v := range tasks {
		s := v.f.text("status")
		if s != "" && status[s] == "" {
			status[s] = ""
		}
	}
	for _, s := range slices.Sorted(maps.Keys(status)) {
		v := status[s]
		if x, ok := p.options[s]; ok {
			v = x
		}
		if x, ok := p.options["status:"+s]; ok {
			v = x
		}
		if !slices.Contains(domain.Columns, v) && v != "archived" && v != "exclude" {
			v = ""
		}
		status[s] = v
		if v == "" {
			p.Complete = false
			p.warn("config.yml", "statuses", "UNMAPPED_STATUS")
		}
		p.Lines = append(p.Lines, fmt.Sprintf("status %q → %s", domain.Safe(s), v))
	}
	return status
}

func (p *Plan) reconcile(m *manifest, src, dst tree, tasks map[string]input, status map[string]string) error {
	for _, id := range slices.Sorted(maps.Keys(tasks)) {
		in := tasks[id]
		f, file := in.f, in.file
		old, exists := m.Tasks[id]
		s := f.text("status")
		mapped := status[s]
		if s == "" {
			mapped = "todo"
			p.warn(file, "status", "DEFAULT_TODO")
		}
		r := Record{File: file, Native: identity(m.Namespace, "task", id), Previous: old.Input, Input: src.hash[file]}
		if mapped == "" {
			r.Result = "invalid"
			p.add(r, "UNMAPPED_STATUS", true)
			continue
		}
		if mapped == "exclude" || p.options["task:"+id] == "skip" {
			m.Exclusions = append(m.Exclusions, file)
			r.Result = "excluded"
			p.add(r, "EXCLUDED", false)
			continue
		}
		if in.life == "completed" {
			mapped = "done"
		} else if in.life == "archived" {
			mapped = "archived"
		}
		r.Status = mapped
		r.Priority = map[string]string{"high": "high", "medium": "normal", "low": "low"}[strings.ToLower(f.text("priority"))]
		if r.Priority == "" {
			r.Priority = "normal"
			code := "UNKNOWN_DEFAULT_NORMAL"
			if f.text("priority") == "" {
				code = "DEFAULT_NORMAL"
			} else {
				p.Lines = append(p.Lines, fmt.Sprintf("%s priority %q → normal", file, f.text("priority")))
			}
			p.warn(file, "priority", code)
		}
		target := taskPath(m.Project, r.Native)
		current := dst.hash[target]
		created := old.Created
		if created.IsZero() {
			created = p.op.At
		}
		created = p.date(file, "created_date", f.text("created_date"), created)
		updated := p.date(file, "updated_date", f.text("updated_date"), p.op.At)
		meta := p.metadata(file, f)
		if unsafeLink.MatchString(in.body) {
			p.warn(file, "body", "INERT_LINK")
		}
		switch {
		case exists && current == "":
			r.Result = "missing"
			p.add(r, "TARGET_DELETED", true)
			continue
		case !exists && current != "":
			r.Result = "conflicts"
			p.add(r, "TARGET_OCCUPIED", true)
			continue
		case !exists:
			r.Result = "new"
		case old.Input == r.Input && old.Lifecycle == in.life && old.Status == mapped && old.Priority == r.Priority && m.Timezone == p.options["timezone"]:
			r.Result = "unchanged"
			if current != old.Target {
				r.Result = "local_edits"
			}
			old.File = file
			m.Tasks[id] = old
			p.add(r, "", false)
			continue
		case current != old.Target:
			r.Result = "conflicts"
			p.add(r, "BOTH_CHANGED", true)
			continue
		default:
			r.Result = "source_changed"
		}
		t := domain.Task{Meta: domain.Meta{Doc: domain.Doc{Schema: 1, Kind: "task", ID: r.Native, Body: in.body}, Title: f.text("title"), Created: created, Updated: updated}, Project: m.Project, Status: mapped, Priority: r.Priority}
		if e := p.native(target, t.Doc, &t); e != nil {
			return e
		}
		m.Tasks[id] = provenance{File: file, Lifecycle: in.life, Input: r.Input, Target: digest(p.files[target]), Native: r.Native, Status: mapped, Priority: r.Priority, Created: created, Metadata: meta}
		p.add(r, "", false)
	}
	for _, id := range slices.Sorted(maps.Keys(m.Tasks)) {
		if _, ok := tasks[id]; ok {
			continue
		}
		v := m.Tasks[id]
		skip := p.options["task:"+id] == "skip" || p.options["file:"+v.File] == "exclude"
		if skip {
			m.Exclusions = append(m.Exclusions, v.File)
		}
		p.add(Record{File: v.File, Native: v.Native, Previous: v.Input, Result: "missing"}, "SOURCE_MISSING", !skip)
	}
	return nil
}

func (p *Plan) links(m *manifest) {
	state := map[string]int{}
	var visit func(string)
	visit = func(id string) {
		state[id] = 1
		v := m.Tasks[id]
		v.Links = nil
		for _, k := range []string{"parent", "parent_task_id", "dependencies", "references"} {
			for _, ref := range v.Metadata.list(k) {
				to, ok := m.Tasks[ref]
				if !ok {
					p.warn(v.File, k, "UNRESOLVED_REFERENCE")
					continue
				}
				v.Links = append(v.Links, to.Native)
				if state[ref] == 1 {
					p.warn(v.File, k, "CYCLE")
				}
				if state[ref] == 0 {
					visit(ref)
				}
			}
		}
		m.Tasks[id] = v
		state[id] = 2
	}
	for _, id := range slices.Sorted(maps.Keys(m.Tasks)) {
		if state[id] == 0 {
			visit(id)
		}
	}
}

func (p *Plan) build(src, dst tree) error {
	m, e := load(seal(p.roots.source), dst)
	if e != nil {
		return e
	}
	p.Project = m.Project
	m.Exclusions = nil
	cfg, tasks := p.inventory(src, &m)
	title := cfg.text("project_name")
	if title == "" {
		title = "Backlog"
	}
	p.Lines = []string{"Project: " + domain.Safe(title) + " · " + m.Project, "priority high → high, medium → normal, low → low"}
	if p.options["timezone"] == "UTC" {
		p.Lines = append(p.Lines, "timezone: UTC")
	} else {
		p.Lines = append(p.Lines, "timezone: preserve raw naive dates")
	}
	if len(dst.hash) == 0 {
		w := domain.Workspace{Doc: domain.Doc{Schema: 1, Kind: "workspace", ID: m.Workspace}, Title: title}
		project := domain.Project{Meta: domain.Meta{Doc: domain.Doc{Schema: 1, Kind: "project", ID: m.Project}, Title: title, Created: p.op.At, Updated: p.op.At}, Stage: "active"}
		if e = p.native("workspace.md", w.Doc, &w); e != nil {
			return e
		}
		if e = p.native(projectPath(m.Project), project.Doc, &project); e != nil {
			return e
		}
	}
	if e = p.reconcile(&m, src, dst, tasks, p.statuses(cfg, tasks)); e != nil {
		return e
	}
	p.links(&m)
	m.Diagnostics = p.Diagnostics
	m.Timezone = p.options["timezone"]
	for _, r := range p.Records {
		p.Lines = append(p.Lines, fmt.Sprintf("%s %s %s %s %s %s → %s", r.Result, r.File, r.Native, r.Status, r.Priority, r.Previous, r.Input))
	}
	for _, file := range slices.Sorted(maps.Keys(p.Fields)) {
		values := p.Fields[file]
		var line []string
		for _, k := range slices.Sorted(maps.Keys(values)) {
			line = append(line, k+"="+values[k])
		}
		p.Lines = append(p.Lines, file+": "+strings.Join(line, ", "))
	}
	p.Lines = append(p.Lines, p.Diagnostics...)
	counts, _ := json.Marshal(p.Counts)
	p.Lines = append(p.Lines, string(counts))
	b, e := json.MarshalIndent(m, "", "  ")
	if e != nil {
		return e
	}
	p.files[manifestFile] = []byte(header + string(b) + footer)
	if digest(p.files[manifestFile]) == dst.hash[manifestFile] && len(p.files) == 1 {
		delete(p.files, manifestFile)
	} else {
		p.files[countFile] = counts
		p.files[reportFile] = []byte("# Backlog.md\n\n" + strings.Join(p.Lines, "\n") + "\n\nFrom this directory: phub --home .\n")
	}
	p.Lines = append(p.Lines, "phub --home '"+strings.ReplaceAll(p.roots.dest, "'", "'\\''")+"'")
	return nil
}

// Preview takes source status → native column (or "exclude"), file:<relative>
// → exclude, task:<source ID> → skip, and optional timezone → UTC.
func Preview(ctx context.Context, active, source, dest string, mapping map[string]string) (Plan, error) {
	if len(mapping) == 0 {
		mapping = nil
	}
	r, e := resolve(active, source, dest)
	if e != nil {
		return Plan{}, e
	}
	if zone := mapping["timezone"]; zone != "" && zone != "UTC" {
		return Plan{}, errors.New("BACKLOG_INVALID_TIMEZONE")
	}
	return prepare(ctx, r, maps.Clone(mapping), time.Now().UTC(), false)
}
