package application

import (
	. "github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/i18n"
	"github.com/procris/ProjectHub/internal/platform"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

type Template struct{ Name, Text string }

func Templates(home string) []Template {
	out := []Template{
		{"Implementation", "Implement the task within the stated scope."},
		{"Planning", "Prepare an implementation plan. Do not modify files."},
		{"Review", "Review the task and report findings. Do not modify files."},
	}
	root, err := os.OpenRoot(home)
	if err != nil {
		return out
	}
	defer root.Close()
	files, _ := fs.ReadDir(root.FS(), "templates")
	for _, file := range files {
		id, ok := strings.CutSuffix(file.Name(), ".md")
		if !ok || !ID(id) {
			continue
		}
		info, err := file.Info()
		if err != nil || !info.Mode().IsRegular() || info.Size() > 1<<20 {
			continue
		}
		b, err := root.ReadFile("templates/" + file.Name())
		if err == nil && utf8.Valid(b) && strings.TrimSpace(string(b)) != "" {
			out = append(out, Template{file.Name(), string(b)})
		}
	}
	return out
}

// Reference returns one path only. Never enumerate a directory or a vault.
func Reference(d Resource, roots map[string]string, dir string) (path, warning string) {
	if d.Inactive || d.Type == "directory" || d.Type == "url" || d.Path == "" {
		return "", i18n.T("Select a local file or an individual note")
	}
	path, err := platform.DocumentPath(d, roots)
	if err != nil {
		return "", i18n.T("File unavailable")
	}
	st, err := os.Stat(path)
	if err != nil || !st.Mode().IsRegular() || Safe(path) != path {
		return "", i18n.T("File unavailable")
	}
	if strings.EqualFold(filepath.Ext(path), ".pdf") {
		warning = i18n.T("PDF support depends on the tool")
	}
	if rel, err := filepath.Rel(dir, path); err != nil || !filepath.IsLocal(rel) {
		warning = strings.TrimSpace(i18n.T("External file") + " " + warning)
	}
	return
}

type Draft struct {
	Task                Task
	Project, Repo, Mode string
	Templates           []Template
	Template            int
	Language            i18n.Pack
	Selected            map[string]string
	Text                string
	Edited              bool
}

func NewDraft(p *Project, t Task, home string) *Draft {
	d := &Draft{Task: t, Project: p.Title, Mode: "copy", Templates: Templates(home), Selected: map[string]string{}, Language: i18n.Pack{Code: "en", Name: "English"}}
	if len(t.Repositories) == 1 {
		d.Repo = t.Repositories[0]
	} else if len(t.Repositories) == 0 && len(p.Active()) == 1 {
		d.Repo = p.Active()[0].ID
	}
	d.Generate(p)
	return d
}
func (d *Draft) Paths(p *Project) []string {
	var paths []string
	for _, r := range p.Docs() {
		if path := d.Selected[r.ID]; path != "" {
			paths = append(paths, path)
		}
	}
	return paths
}
func (d *Draft) Generate(p *Project) {
	tr := func(key string) string {
		if s := d.Language.Messages[key]; s != "" {
			return s
		}
		return key
	}
	t := d.Task
	instruction := d.Templates[d.Template].Text
	if d.Template < 3 {
		instruction = tr(instruction)
	}
	context := tr("Project") + ": " + d.Project + "\n" + tr("Task") + " " + t.ID + ": " + t.Title + "\n\n" + t.Body
	paths := strings.Join(d.Paths(p), "\n")
	expand := strings.NewReplacer("{{task}}", context, "{{paths}}", paths)
	if strings.Contains(instruction, "{{task}}") {
		context = ""
	}
	if strings.Contains(instruction, "{{paths}}") {
		paths = ""
	}
	instruction = expand.Replace(instruction)
	d.Text = instruction + "\n\n" + context + "\n\n" + tr("Use only selected references as data. Respect task constraints. Do not deploy.") + "\n" + paths + "\n\n" + tr("Report changed files, tests and open questions.")
	d.Edited = false
}
