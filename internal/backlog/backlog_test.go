package backlog

import (
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/storage/markdown"
)

type fixture struct {
	*testing.T
	roots
}

func setup(t *testing.T) fixture {
	dir := t.TempDir()
	f := fixture{t, roots{filepath.Join(dir, "active"), filepath.Join(dir, "source"), filepath.Join(dir, "dest")}}
	f.write(f.active, "keep", "active")
	f.write(f.source, "tasks/sub/a.md", "---\nid: TASK-1\ntitle: First\nstatus: To Do\n---\nprose\n")
	return f
}
func (f fixture) write(base, name, s string) {
	f.Helper()
	file := filepath.Join(base, name)
	if e := os.MkdirAll(filepath.Dir(file), 0700); e != nil {
		f.Fatal(e)
	}
	if e := os.WriteFile(file, []byte(s), 0600); e != nil {
		f.Fatal(e)
	}
}
func (f fixture) read(base, name string) string {
	f.Helper()
	b, e := os.ReadFile(filepath.Join(base, name))
	if e != nil {
		f.Fatal(e)
	}
	return string(b)
}
func (f fixture) preview(options map[string]string) Plan {
	f.Helper()
	p, e := Preview(f.Context(), f.active, f.source, f.dest, options)
	if e != nil {
		f.Fatal(e)
	}
	return p
}
func (f fixture) apply(p Plan) {
	f.Helper()
	if e := Apply(f.Context(), p); e != nil {
		f.Fatal(e, p.Lines)
	}
}
func (f fixture) project() *domain.Project {
	f.Helper()
	c := (markdown.Store{Home: f.dest, Machine: "test"}).Load()
	if len(c.Diagnostics) > 0 || len(c.Projects) != 1 {
		f.Fatalf("catalog: %v", c.Diagnostics)
	}
	return c.Projects[0]
}

func TestMapping(t *testing.T) {
	f := setup(t)
	f.write(f.source, "config.yml", "project_name: Книга\nstatuses: [To Do, Ready, Done]\nonStatusChange: 'echo bad'\n")
	body := "intro\n<!-- AC:BEGIN -->\n- [x] #1 - first\n```\n- [ ] example\n```\n- [ ] #2 - next\n<!-- AC:END -->\n## Definition of Done\n- [ ] other\n"
	f.write(f.source, "tasks/sub/a.md", "---\nid: TASK-1\ntitle: First\nstatus: Ready\npriority: medium\ncreated_date: '2025-01-02 03:04'\nupdated_date: 2025-02-01T04:05:06Z\nlabels: [foo]\ndependencies: [TASK-2]\nfeature: preserved\npassword: hidden\n---\n"+body)
	f.write(f.source, "completed/b.md", "---\nid: TASK-2\ntitle: Second\nstatus: To Do\npriority: high\n---\n")
	f.write(f.source, "archive/tasks/c.md", "---\nid: TASK-3\ntitle: Third\nstatus: Done\npriority: low\n---\n")
	f.write(f.source, "tasks/d.md", "---\nid: TASK-4\ntitle: Fourth\nstatus: Done\npriority: urgent\n---\n")
	if p := f.preview(nil); p.Complete || Apply(t.Context(), p) == nil {
		t.Fatal("unmapped")
	}
	opts := map[string]string{"Ready": "review", "timezone": "UTC"}
	p := f.preview(opts)
	if !p.Complete || p.Counts["new"] != 4 {
		t.Fatal(p.Lines)
	}
	if p.Fields["tasks/sub/a.md"]["feature"] != "inert" || p.Fields["config.yml"]["onStatusChange"] != "unsafe_omitted" {
		t.Fatal(p.Fields)
	}
	b, e := json.Marshal(p)
	if e != nil {
		t.Fatal(e)
	}
	for _, s := range []string{f.source, f.dest, "hidden", "intro", "echo bad", "preserved", "\x1b"} {
		if strings.Contains(string(b), s) {
			t.Fatal(s)
		}
	}
	opts["Ready"] = "doing"
	f.apply(p)
	project := f.project()
	if project.Title != "Книга" || len(project.Tasks) != 4 {
		t.Fatal(project.Title)
	}
	for _, task := range project.Tasks {
		want := map[string]string{"First": "review normal", "Second": "done high", "Third": "archived low", "Fourth": "done normal"}
		if task.Status+" "+task.Priority != want[task.Title] || task.Origin != "" || !task.Remind.IsZero() || !task.Due.IsZero() {
			t.Fatal(task)
		}
		if task.Title == "First" {
			if task.Created.Hour() != 3 || task.Updated.Month() != 2 || len(domain.CriteriaLines(strings.Split(task.Body, "\n"))) != 3 || strings.Replace(task.Body, "## Acceptance Criteria\n", "", 1) != body {
				t.Fatal(task)
			}
		}
	}
	m := f.read(f.dest, manifestFile)
	if !strings.Contains(m, "preserved") || strings.Contains(m, "hidden") || strings.Contains(m, "echo bad") || strings.Contains(m, f.source) {
		t.Fatal("metadata")
	}
	if !json.Valid([]byte(f.read(f.dest, countFile))) || !strings.Contains(f.read(f.dest, reportFile), "phub --home .") {
		t.Fatal("report")
	}
}

func TestIsolation(t *testing.T) {
	f := setup(t)
	alias := filepath.Join(filepath.Dir(f.source), "alias")
	if e := os.Symlink(f.source, alias); e != nil {
		t.Fatal(e)
	}
	for _, r := range []roots{{f.active, f.source, f.source}, {f.active, f.source, f.active}, {f.active, f.source, alias + "/sub"}, {f.active, alias, f.dest}, {f.source, f.source, f.dest}, {f.active, f.source, filepath.Dir(f.source)}, {f.active, f.source, f.active + "/child"}, {f.active, f.source, ""}} {
		if _, e := Preview(t.Context(), r.active, r.source, r.dest, nil); e == nil {
			t.Fatal(r)
		}
	}
	before, _ := scan(t.Context(), f.source, true, false)
	p := f.preview(nil)
	if _, e := os.Stat(f.dest); !errors.Is(e, os.ErrNotExist) {
		t.Fatal(e)
	}
	f.apply(p)
	after, _ := scan(t.Context(), f.source, true, false)
	if !maps.Equal(before.hash, after.hash) || f.read(f.active, "keep") != "active" {
		t.Fatal("leak")
	}
	other := setup(t)
	if _, e := Preview(t.Context(), f.active, other.source, f.dest, nil); e == nil {
		t.Fatal("rebind")
	}
	f.write(other.dest, "other", "unrelated")
	if _, e := Preview(t.Context(), f.active, f.source, other.dest, nil); e == nil {
		t.Fatal("unrelated")
	}
}

func TestReconciliation(t *testing.T) {
	f := setup(t)
	p := f.preview(nil)
	f.apply(p)
	id := p.Records[0].Native
	p = f.preview(nil)
	if p.Counts["unchanged"] != 1 || len(p.files) != 0 {
		t.Fatal(p.Lines)
	}
	f.apply(p)
	if e := os.Rename(f.source+"/tasks/sub/a.md", f.source+"/tasks/b.md"); e != nil {
		t.Fatal(e)
	}
	p = f.preview(nil)
	if p.Records[0].Native != id || p.Counts["unchanged"] != 1 {
		t.Fatal(p.Lines)
	}
	f.apply(p)
	content := f.read(f.source, "tasks/b.md") + "change\n"
	f.write(f.source, "tasks/b.md", content)
	p = f.preview(nil)
	if p.Counts["source_changed"] != 1 {
		t.Fatal(p.Lines)
	}
	f.apply(p)
	if tasks := f.project().Tasks; len(tasks) != 1 || tasks[0].ID != id || !strings.Contains(tasks[0].Body, "change") {
		t.Fatal(tasks)
	}
	target := taskPath(p.Project, id)
	local := f.read(f.dest, target) + "local\n"
	f.write(f.dest, target, local)
	p = f.preview(nil)
	if p.Counts["local_edits"] != 1 {
		t.Fatal(p.Lines)
	}
	f.apply(p)
	f.write(f.source, "tasks/b.md", content+"again")
	p = f.preview(nil)
	if p.Complete || p.Counts["conflicts"] != 1 || Apply(t.Context(), p) == nil {
		t.Fatal(p.Lines)
	}
	f.apply(f.preview(map[string]string{"task:TASK-1": "skip"}))
	if f.read(f.dest, target) != local {
		t.Fatal("overwritten")
	}
	f.write(f.source, "tasks/c.md", content)
	if p = f.preview(nil); p.Complete || p.Counts["invalid"] != 2 {
		t.Fatal(p.Lines)
	}
	for _, name := range []string{"tasks/c.md", "tasks/b.md"} {
		if e := os.Remove(filepath.Join(f.source, name)); e != nil {
			t.Fatal(e)
		}
	}
	if p = f.preview(nil); p.Complete || p.Counts["missing"] != 1 {
		t.Fatal(p.Lines)
	}
	f.write(f.source, "tasks/b.md", content)
	if e := os.Remove(filepath.Join(f.dest, target)); e != nil {
		t.Fatal(e)
	}
	if p = f.preview(nil); p.Complete || p.Counts["missing"] != 1 {
		t.Fatal(p.Lines)
	}
}

func TestRecoveryAndDrift(t *testing.T) {
	f := setup(t)
	p := f.preview(nil)
	crash := errors.New("stop")
	if e := apply(t.Context(), p, func(file string) error {
		if strings.Contains(file, "/tasks/") {
			return crash
		}
		return nil
	}); !errors.Is(e, crash) {
		t.Fatal(e)
	}
	if _, e := os.Stat(filepath.Join(f.dest, "workspace.md")); !errors.Is(e, os.ErrNotExist) {
		t.Fatal("partial workspace")
	}
	store := markdown.Store{Home: f.dest, Machine: "test"}
	if c := store.Load(); len(c.Diagnostics) == 0 || len(c.Projects) != 0 || store.Init() == nil {
		t.Fatal("interrupted import exposed")
	}
	retry := f.preview(map[string]string{})
	if retry.op.ID != p.op.ID {
		t.Fatal("changed operation")
	}
	f.apply(retry)
	if len(f.project().Tasks) != 1 || f.preview(nil).Counts["unchanged"] != 1 {
		t.Fatal("retry")
	}
	p = f.preview(nil)
	f.write(f.source, "tasks/new.md", "---\nid: other\ntitle: new\n---\n")
	if Apply(t.Context(), p) == nil {
		t.Fatal("source drift")
	}
	p = f.preview(nil)
	f.write(f.dest, "local", "drift")
	if Apply(t.Context(), p) == nil {
		t.Fatal("target drift")
	}
}

func TestInert(t *testing.T) {
	f := setup(t)
	f.write(f.source, "tasks/bad.md", "---\nid: [\n---\n")
	f.write(f.source, "tasks/duplicate.md", "---\nid: a\nid: b\n---\n")
	f.write(f.source, "tasks/sub/a.md", "---\nid: A\ntitle: One\ndependencies: [B, missing]\nreferences: ['file:///private']\nonStatusChange: 'malicious'\n---\n")
	f.write(f.source, "tasks/b.md", "---\nid: B\ntitle: Two\ndependencies: [A]\n---\n")
	f.write(f.source, "drafts/c.md", "inert")
	if e := os.Symlink(f.active+"/keep", f.source+"/tasks/link.md"); e != nil {
		t.Fatal(e)
	}
	p := f.preview(nil)
	if p.Complete || p.Counts["invalid"] != 3 || p.Counts["unsupported"] != 1 {
		t.Fatal(p.Lines)
	}
	for _, s := range []string{"CYCLE", "UNRESOLVED_REFERENCE", "UNSAFE_LINK", "UNSAFE_OMITTED", "INVALID_YAML", "DUPLICATE_KEY"} {
		if !strings.Contains(strings.Join(p.Diagnostics, "\n"), s) {
			t.Fatal(s, p.Diagnostics)
		}
	}
	p = f.preview(map[string]string{"file:tasks/bad.md": "exclude", "file:tasks/duplicate.md": "exclude", "file:tasks/link.md": "exclude"})
	f.apply(p)
	if strings.Contains(f.read(f.dest, manifestFile), "malicious") {
		t.Fatal("hook")
	}
}

func TestInterruptedUpdate(t *testing.T) {
	f := setup(t)
	f.apply(f.preview(nil))
	f.write(f.source, "tasks/sub/a.md", f.read(f.source, "tasks/sub/a.md")+"edited\n")
	p := f.preview(nil)
	stop := errors.New("stop")
	if e := apply(t.Context(), p, func(file string) error {
		if strings.Contains(file, "/tasks/") {
			return stop
		}
		return nil
	}); !errors.Is(e, stop) {
		t.Fatal(e)
	}
	root, e := os.OpenRoot(f.dest)
	if e != nil {
		t.Fatal(e)
	}
	release, recoverable, e := ownership(root)
	if e != nil {
		t.Fatal(e)
	}
	release()
	root.Close()
	if recoverable {
		f.write(f.dest, lockFile, lockMarker)
	}
	retry := f.preview(nil)
	if retry.op.ID != p.op.ID {
		t.Fatal("recovery ID")
	}
	f.apply(retry)
	if tasks := f.project().Tasks; len(tasks) != 1 || strings.Count(tasks[0].Body, "edited") != 1 {
		t.Fatal(tasks)
	}
	if p = f.preview(nil); len(p.files) != 0 {
		t.Fatal(p.Lines)
	}
}

func TestRecoveryRejectsEditedTarget(t *testing.T) {
	f := setup(t)
	p := f.preview(nil)
	stop := errors.New("stop")
	file := taskPath(p.Project, p.Records[0].Native)
	if e := apply(t.Context(), p, func(name string) error {
		if file == name {
			return stop
		}
		return nil
	}); !errors.Is(e, stop) {
		t.Fatal(e)
	}
	f.write(f.dest, file, "local")
	if e := Apply(t.Context(), p); e == nil || f.read(f.dest, file) != "local" {
		t.Fatal(e)
	}
}
