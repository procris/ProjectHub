package markdown

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"github.com/google/uuid"
	. "github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/i18n"
	"go.yaml.in/yaml/v3"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

type Store struct{ Home, Machine string }

func Fresh(kind string) Doc { return Doc{Kind: kind, Schema: 1, ID: uuid.NewString()} }
func hash(b []byte) string  { return fmt.Sprintf("%x", sha256.Sum256(b)) }
func parse(data []byte) (*yaml.Node, string, string, error) {
	s := string(data)
	nl := "\n"
	if strings.HasPrefix(s, "---\r\n") {
		nl = "\r\n"
	}
	bad := errors.New(i18n.T("Expected UTF-8 Markdown with YAML between --- delimiters"))
	if !utf8.Valid(data) || !strings.HasPrefix(s, "---"+nl) {
		return nil, "", "", bad
	}
	head, body, ok := strings.Cut(s[3+len(nl):], nl+"---"+nl)
	if !ok {
		head, ok = strings.CutSuffix(s[3+len(nl):], nl+"---")
		body = ""
	}
	if !ok {
		return nil, "", "", bad
	}
	var node yaml.Node
	if err := yaml.Unmarshal([]byte(head), &node); err != nil {
		return nil, "", "", err
	}
	if len(node.Content) != 1 || node.Content[0].Kind != yaml.MappingNode {
		return nil, "", "", bad
	}
	var all map[string]any
	if err := node.Decode(&all); err != nil {
		return nil, "", "", err
	}
	return node.Content[0], body, nl, nil
}
func read(root *os.Root, path, id string, d *Doc, value any) error {
	b, err := root.ReadFile(path)
	if err != nil {
		return err
	}
	node, body, _, err := parse(b)
	if err != nil {
		return err
	}
	if err = node.Decode(value); err != nil {
		return err
	}
	if id != "" && id != d.ID {
		return errors.New(i18n.T("ID does not match path"))
	}
	d.Hash = hash(b)
	d.Body = body
	if p, ok := value.(*Project); ok {
		for i := range p.Repos {
			r := &p.Repos[i]
			if r.Release.Criterion == "" {
				r.Release.Criterion = "deploy"
			}
			if r.Release.Target == "" {
				r.Release.Target = "production"
			}
		}
	}
	return Validate(*d, value)
}

func (s Store) Load() Catalog {
	c := Catalog{Projects: []*Project{}, Diagnostics: []string{}}
	c.Machine = Machine{Doc: Doc{ID: s.Machine, Schema: 1, Kind: "machine"}, Roots: map[string]string{}}
	diag := func(path string, e error) { c.Diagnostics = append(c.Diagnostics, Safe(path+": "+e.Error())) }
	root, e := os.OpenRoot(s.Home)
	if e != nil {
		if errors.Is(e, fs.ErrNotExist) {
			c.Missing = true
		} else {
			diag(s.Home, e)
		}
		return c
	}
	defer root.Close()
	if _, err := root.Lstat(".backlog-pending"); !errors.Is(err, fs.ErrNotExist) {
		c.Diagnostics = append(c.Diagnostics, i18n.T("Import interrupted: repeat the original preview and confirm recovery"))
		return c
	}
	if e = read(root, "workspace.md", "", &c.Workspace.Doc, &c.Workspace); e != nil {
		if errors.Is(e, fs.ErrNotExist) {
			c.Missing = true
		} else {
			diag("workspace.md", e)
		}
		return c
	}
	if !ID(s.Machine) {
		diag("PHUB_MACHINE", errors.New(i18n.T("Invalid ID")))
		return c
	}
	machine := "machines/" + s.Machine + ".md"
	warnings := "warnings/" + s.Machine + ".md"
	c.Warnings.Doc = Doc{Schema: 1, ID: s.Machine, Kind: "warning_preferences"}
	if err := read(root, warnings, s.Machine, &c.Warnings.Doc, &c.Warnings); err != nil && !errors.Is(err, fs.ErrNotExist) {
		diag(warnings, err)
		c.Warnings = WarningPreferences{}
	}
	if e = read(root, machine, s.Machine, &c.Machine.Doc, &c.Machine); e != nil && !errors.Is(e, fs.ErrNotExist) {
		diag(machine, e)
		c.Machine = Machine{}
	}
	list := func(dir string) []fs.DirEntry {
		a, err := fs.ReadDir(root.FS(), dir)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			diag(dir, err)
		}
		return a
	}
	for _, entry := range list("inbox") {
		key, ok := strings.CutSuffix(entry.Name(), ".md")
		if !ok {
			continue
		}
		path := "inbox/" + entry.Name()
		var v Idea
		if !ID(key) {
			diag(path, errors.New(i18n.T("Invalid ID")))
			continue
		}
		if err := read(root, path, key, &v.Doc, &v); err != nil {
			diag(path, err)
			continue
		}
		c.Inbox = append(c.Inbox, v)
	}
	slices.SortStableFunc(c.Inbox, func(x, y Idea) int { return y.Created.Compare(x.Created) })
	for _, entry := range list("projects") {
		id := entry.Name()
		base := "projects/" + id + "/"
		p := &Project{}
		if !entry.IsDir() || !ID(id) {
			diag(base, errors.New(i18n.T("Invalid project directory")))
			continue
		}
		if e = read(root, base+"project.md", id, &p.Doc, p); e != nil {
			diag(base+"project.md", e)
			continue
		}
		c.Projects = append(c.Projects, p)
		p.Activity = p.Updated
		for _, kind := range []string{"tasks", "releases", "events", "decisions"} {
			dir := base + kind
			before := len(c.Diagnostics)
			for _, file := range list(dir) {
				if !strings.HasSuffix(file.Name(), ".md") {
					continue
				}
				name := dir + "/" + file.Name()
				key := strings.TrimSuffix(file.Name(), ".md")
				if !ID(key) {
					diag(name, errors.New(i18n.T("Invalid ID")))
					continue
				}
				if kind == "decisions" {
					var d Decision
					if err := read(root, name, key, &d.Doc, &d); err != nil {
						diag(name, err)
						continue
					}
					if d.Project != id {
						diag(name, errors.New(i18n.T("Invalid project_id")))
						continue
					}
					p.Decisions = append(p.Decisions, d)
					if d.Recorded.After(p.Activity) {
						p.Activity = d.Recorded
					}
				} else if kind == "events" {
					if strings.HasPrefix(key, "run-") {
						var r AgentRun
						if err := read(root, name, key, &r.Doc, &r); err != nil {
							diag(name, err)
							continue
						}
						if r.Project != id {
							diag(name, errors.New(i18n.T("Invalid project_id")))
							continue
						}
						if p.Task(r.Task) == nil || p.Repo(r.Repo) == nil {
							diag(name, errors.New(i18n.T("Invalid project or repository reference")))
						}
						p.Runs = append(p.Runs, r)
						if r.Start.After(p.Activity) {
							p.Activity = r.Start
						}
						if r.End.After(p.Activity) {
							p.Activity = r.End
						}
						continue
					}
					var change Change
					if err := read(root, name, key, &change.Doc, &change); err != nil {
						diag(name, err)
						continue
					}
					if change.Project != id || p.Task(change.Task) == nil {
						diag(name, errors.New(i18n.T("Broken task link")))
						continue
					}
					p.Changes = append(p.Changes, change)
				} else if kind == "tasks" {
					var t Task
					if err := read(root, name, key, &t.Doc, &t); err != nil {
						diag(name, err)
						continue
					}
					if t.Project != id {
						diag(name, errors.New(i18n.T("Invalid project_id")))
						continue
					}
					p.Tasks = append(p.Tasks, t)
					if t.Updated.After(p.Activity) {
						p.Activity = t.Updated
					}
					if err := Links(p, t); err != nil {
						diag(name, err)
					}
				} else {
					var ev Event
					if err := read(root, name, key, &ev.Doc, &ev); err != nil {
						diag(name, err)
						continue
					}
					if ev.Project != id || ev.Kind == "release" && p.Repo(ev.Repo) == nil {
						diag(name, errors.New(i18n.T("Invalid project or repository reference")))
						continue
					}
					p.Events = append(p.Events, ev)
					if ev.Recorded.After(p.Activity) {
						p.Activity = ev.Recorded
					}
				}
			}
			if kind == "releases" {
				for _, v := range p.Events {
					if v.Kind == "release_void" && !hasRelease(p, v.ReleaseID) {
						diag(dir+"/"+v.ID, errors.New(i18n.T("Unknown release_id")))
					}
				}
				p.Invalid = len(c.Diagnostics) > before
			}
		}
		for _, d := range p.Decisions {
			if err := decisionLinks(p, d); err != nil {
				diag(base+"decisions/"+d.ID, err)
			}
		}
	}
	loadRelationships(root, &c)
	for _, v := range c.Inbox {
		if v.State == "converted" {
			if _, err := destination(c, v); err != nil {
				diag("inbox/"+v.ID, err)
			}
		}
	}
	return c
}
func decisionLinks(p *Project, d Decision) error {
	if p == nil {
		return errors.New(i18n.T("Project not found"))
	}
	if d.Task != "" && p.Task(d.Task) == nil {
		return errors.New(i18n.T("Broken task link"))
	}
	var t Task
	if d.Repo != "" {
		t.Repositories = []string{d.Repo}
	}
	if d.Resource != "" {
		t.Resources = []string{d.Resource}
	}
	seen := map[string]bool{d.ID: true}
	for id := d.Supersedes; id != ""; {
		if seen[id] || p.Decision(id) == nil {
			return fmt.Errorf(i18n.T("Missing or circular decision link: %s"), id)
		}
		seen[id] = true
		id = p.Decision(id).Supersedes
	}
	return Links(p, t)
}
func hasRelease(p *Project, id string) bool {
	for _, e := range p.Events {
		if e.Kind == "release" && e.ID == id {
			return true
		}
	}
	return false
}
func Links(p *Project, t Task) error {
	for _, id := range t.Repositories {
		if p.Repo(id) == nil {
			return fmt.Errorf(i18n.T("Repository %s not found"), id)
		}
	}
	for _, id := range t.Resources {
		found := false
		for _, d := range p.Resources {
			if d.ID == id {
				found = true
			}
		}
		if !found {
			return fmt.Errorf(i18n.T("Resource %s not found"), id)
		}
	}
	return nil
}

func find(n *yaml.Node, k string) *yaml.Node {
	if n != nil && n.Kind == yaml.MappingNode {
		for i := 0; i < len(n.Content); i += 2 {
			if n.Content[i].Value == k {
				return n.Content[i+1]
			}
		}
	}
	return nil
}

// Preserve extension keys recursively; sequence identity is the embedded ID.
func merge(dst, old *yaml.Node, key string) {
	if old == nil || dst.Kind != old.Kind || key == "roots" {
		return
	}
	switch dst.Kind {
	case yaml.MappingNode:
		for i := 0; i < len(old.Content); i += 2 {
			k, v := old.Content[i], old.Content[i+1]
			// These are complete machine-owned settings. Merging missing keys
			// from the prior file would restore revoked document permissions.
			if key == "" && (k.Value == "document_grants" || k.Value == "resume_days") && find(dst, "kind") != nil && find(dst, "kind").Value == "machine" {
				continue
			}
			if key == "repositories" && (k.Value == "components" || k.Value == "unversioned") && find(dst, k.Value) == nil {
				continue
			}
			// Command policy extension fields are preserved by inline maps.
			// Only merge unknown policy fields when the entire policy was cleared.
			if key == "repositories" && k.Value == "commands" {
				var policy CommandPolicy
				if v.Decode(&policy) == nil {
					remaining := CommandPolicy{Extra: policy.Extra, Version: VersionPolicy{Extra: policy.Version.Extra}}
					if len(remaining.Extra)+len(remaining.Version.Extra) > 0 {
						var extra yaml.Node
						if extra.Encode(remaining) == nil {
							if d := find(dst, k.Value); d != nil {
								merge(d, &extra, "commands")
							} else {
								dst.Content = append(dst.Content, k, &extra)
							}
						}
					}
				}
				continue
			}
			if key == "" && find(dst, "kind") != nil && find(dst, "kind").Value == "task" {
				switch k.Value {
				case "rank", "due_at", "remind_at", "dismissed_at", "snooze_until", "due_dismissed_at", "due_snooze_until":
					continue
				}
			}
			if d := find(dst, k.Value); d != nil {
				merge(d, v, k.Value)
			} else if !(key == "release" && k.Value == "initial" || (key == "repositories" || key == "resources") && k.Value == "inactive" || key == "resources" && (k.Value == "note" || k.Value == "vault" || k.Value == "url" || k.Value == "path")) {
				dst.Content = append(dst.Content, k, v)
			}
		}
	case yaml.SequenceNode:
		for _, a := range dst.Content {
			if id := find(a, "id"); id != nil {
				for _, b := range old.Content {
					if j := find(b, "id"); j != nil && id.Value == j.Value {
						merge(a, b, key)
						break
					}
				}
			}
		}
	}
}
func (s Store) locked(fn func(*os.Root) error) error {
	root, e := os.OpenRoot(s.Home)
	if e != nil {
		return e
	}
	defer root.Close()
	for i := 0; ; i++ {
		e = root.Mkdir(".phub-lock", 0700)
		if e == nil {
			break
		}
		if !errors.Is(e, fs.ErrExist) || i >= 100 {
			return fmt.Errorf(i18n.T("Workspace lock: %w"), e)
		}
		time.Sleep(20 * time.Millisecond)
	}
	defer root.Remove(".phub-lock")
	if _, err := root.Lstat(".backlog-pending"); !errors.Is(err, fs.ErrNotExist) {
		return errors.New(i18n.T("Import interrupted: repeat the original preview and confirm recovery"))
	}
	if err := recoverPending(root); err != nil {
		return err
	}
	return fn(root)
}
func write(root *os.Root, path string, d Doc, value any) error {
	var ops batch
	if err := ops.prepare(root, path, d, value); err != nil {
		return err
	}
	return ops[0].apply(root)
}
func (ops *batch) prepare(root *os.Root, path string, d Doc, value any) error {
	if err := Validate(d, value); err != nil {
		return err
	}
	old, e := root.ReadFile(path)
	exists := e == nil
	if e != nil && !errors.Is(e, fs.ErrNotExist) {
		return e
	}
	if exists && hash(old) != d.Hash || !exists && d.Hash != "" {
		return errors.New(i18n.T("Write conflict: press Esc and reload with R"))
	}
	var node yaml.Node
	if e = node.Encode(value); e != nil {
		return e
	}
	nl := "\n"
	body := d.Body
	unchanged := false
	if exists {
		prev, previousBody, sep, err := parse(old)
		unchanged = previousBody == body
		if err != nil {
			return err
		}
		nl = sep
		merge(&node, prev, "")
	}
	head, e := yaml.Marshal(&node)
	if e != nil {
		return e
	}
	if nl == "\r\n" && !unchanged {
		body = strings.ReplaceAll(strings.ReplaceAll(body, "\r\n", "\n"), "\n", nl)
	}
	data := "---" + nl + strings.ReplaceAll(string(head), "\n", nl) + "---" + nl + body
	*ops = append(*ops, mutation{path, d.Hash, data})
	return nil
}
func (op mutation) apply(root *os.Root) error {
	path, data := op.Path, op.Data
	dir := filepath.Dir(path)
	if e := root.MkdirAll(dir, 0700); e != nil {
		return e
	}
	tmp := filepath.Join(dir, uuid.NewString()+".tmp")
	file, e := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		return e
	}
	defer root.Remove(tmp)
	_, e = file.WriteString(data)
	if e == nil {
		e = file.Sync()
	}
	ce := file.Close()
	if e != nil {
		return e
	}
	if ce != nil {
		return ce
	}
	// A non-cooperating editor may have written while we encoded or synced.
	current, err := root.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if (err == nil) != (op.Before != "") || err == nil && hash(current) != op.Before {
		return errors.New(i18n.T("Write conflict: reload the workspace with Ctrl+R"))
	}
	return root.Rename(tmp, path)
}
func (s Store) Init() error {
	if !ID(s.Machine) {
		return errors.New(i18n.T("Invalid PHUB_MACHINE"))
	}
	if e := os.MkdirAll(s.Home, 0700); e != nil {
		return e
	}
	return s.locked(func(root *os.Root) error {
		if _, e := root.Stat("workspace.md"); e == nil {
			var w Workspace
			return read(root, "workspace.md", "", &w.Doc, &w)
		}
		w := Workspace{Doc: Doc{Schema: 1, Kind: "workspace", ID: "personal"}, Title: "Personal projects"}
		return write(root, "workspace.md", w.Doc, &w)
	})
}
func (s Store) Settings() (Settings, error) {
	cfg := DefaultSettings()
	root, err := os.OpenRoot(s.Home)
	if errors.Is(err, fs.ErrNotExist) {
		return cfg, nil
	}
	if err != nil {
		return cfg, err
	}
	defer root.Close()
	err = read(root, "settings.md", "app", &cfg.Doc, &cfg)
	if errors.Is(err, fs.ErrNotExist) {
		return DefaultSettings(), nil
	}
	if err != nil {
		return DefaultSettings(), fmt.Errorf("settings.md: %w", err)
	}
	return cfg, nil
}
func (s Store) Save(value any) error {
	return s.locked(func(root *os.Root) error {
		var w Workspace
		if err := read(root, "workspace.md", "", &w.Doc, &w); err != nil {
			return err
		}
		switch v := value.(type) {
		case *AgentRun:
			if err := Validate(v.Doc, v); err != nil {
				return err
			}
			if !strings.HasPrefix(v.ID, "run-") {
				break
			}
			path := "projects/" + v.Project + "/events/" + v.ID + ".md"
			if v.Hash == "" && v.Status != "unverified" {
				return conflict()
			}
			if err := write(root, path, v.Doc, v); err != nil {
				return err
			}
			return read(root, path, v.ID, &v.Doc, v)
		case *Decision:
			if v.Hash != "" {
				return conflict()
			}
			if err := decisionLinks(s.Load().Find(v.Project), *v); err != nil {
				return err
			}
			return write(root, "projects/"+v.Project+"/decisions/"+v.ID+".md", v.Doc, v)
		case *Idea:
			if v.State == "converted" {
				break
			}
			return write(root, "inbox/"+v.ID+".md", v.Doc, v)
		case *Settings:
			return write(root, "settings.md", v.Doc, v)
		case *WarningPreferences:
			if v.ID == s.Machine {
				return write(root, "warnings/"+v.ID+".md", v.Doc, v)
			}
		case *Machine:
			if v.ID == s.Machine {
				return write(root, "machines/"+v.ID+".md", v.Doc, v)
			}
		case *Project:
			return write(root, "projects/"+v.ID+"/project.md", v.Doc, v)
		case *Task:
			return s.task(root, *v, 0)
		}
		return errors.New(i18n.T("Invalid document"))
	})
}
func (s Store) Append(ev Event, projectHash string) (string, error) {
	if ev.Source == "verified" || ev.Campaign != "" {
		return "", errors.New("CONFIRMATION_REQUIRED")
	}
	id := ev.ID
	e := s.locked(func(root *os.Root) error {
		p := s.Load().Find(ev.Project)
		if p == nil || p.Invalid || p.Hash != projectHash {
			return errors.New(i18n.T("Project changed or history corrupted; reload the workspace"))
		}
		if ev.Kind == "release_void" && !hasRelease(p, ev.ReleaseID) {
			return errors.New(i18n.T("Release not found"))
		}
		for _, a := range p.Events {
			if ev.Kind == "release_void" && a.ReleaseID == ev.ReleaseID || ev.Kind == "release" && a.Kind == "release" && DefaultComponent(a.Component) == DefaultComponent(ev.Component) && a.Artifact == ev.Artifact && a.Repo == ev.Repo && a.Target == ev.Target && a.Criterion == ev.Criterion && a.SHA == ev.SHA && a.Released.Equal(ev.Released) && a.Version == ev.Version && !p.Voided(a.ID) {
				id = a.ID
				return nil
			}
		}
		return write(root, "projects/"+ev.Project+"/releases/"+ev.ID+".md", ev.Doc, &ev)
	})
	return id, e
}
