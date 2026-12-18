package command

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/storage/markdown"
)

type Placeholder struct {
	Name, Description, Example, Context string
	Process                             bool // Eligible in legacy process argv.
}

// Placeholders describes text substitutions. Version and release context is
// supplied exclusively by the process planner.
var Placeholders = []Placeholder{
	{"project.id", "Project ID", "demo", "project", true},
	{"project.title", "Project title", "Demo project", "project", true},
	{"project.stage", "Project stage", "active", "project", false},
	{"project.next_step", "Next project step", "Review dependencies", "project", false},
	{"project.tags", "Sorted project tags", "api, web", "project", false},
	{"repo.id", "Repository ID", "api", "repo", true},
	{"repo.path", "Resolved local repository path; review before sharing", "/work/api", "repo", true},
	{"repo.title", "Repository title", "Demo API", "repo", false},
	{"task.id", "Current task ID", "review", "task", true},
	{"task.title", "Current task title", "Review tests", "task", false},
	{"version.current", "Current version", "1.0.0", "version", true},
	{"version.next", "Next version", "1.0.1", "version", true},
	{"release.campaign_id", "Release campaign ID", "spring", "release", true},
	{"release.item_id", "Release item ID", "api", "release", true},
	{"release.attempt_id", "Release attempt ID", "attempt-1", "release", true},
	{"release.component_id", "Release component ID", "server", "release", true},
	{"release.target", "Release target", "staging", "release", true},
	{"release.criterion", "Release criterion", "deployed", "release", true},
	{"release.expected_sha", "Expected commit SHA", "0123456789abcdef0123456789abcdef01234567", "release", true},
}

func placeholder(name string) (Placeholder, bool) {
	for _, ph := range Placeholders {
		if ph.Name == name {
			return ph, true
		}
	}
	return Placeholder{}, false
}

// Body returns the exact Markdown after the command front matter.
func Body(raw string) string {
	_, body, _ := markdown.SplitDocument([]byte(raw))
	return body
}

// Values uses only explicitly supplied context. The caller must bind r.Path
// to the approved local directory before exposing it as a repository path.
func Values(p *domain.Project, r *domain.Repo, t *TaskRef) map[string]string {
	v := map[string]string{}
	if p != nil {
		v["project.id"], v["project.title"] = p.ID, p.Title
		v["project.stage"], v["project.next_step"] = p.Stage, p.Next
		tags := slices.Clone(p.Tags)
		slices.Sort(tags)
		v["project.tags"] = strings.Join(tags, ", ")
		if t != nil && t.Scope == "project" && t.Owner == p.ID && t.ID != "" {
			if task := p.Task(t.ID); task != nil {
				v["task.id"], v["task.title"] = task.ID, task.Title
			}
		}
	}
	if r != nil && !r.Inactive {
		v["repo.id"], v["repo.title"] = r.ID, r.Title
		if !strings.HasPrefix(r.Path, "root://") {
			v["repo.path"] = r.Path
		}
	}
	return v
}

// Render expands prompt and internal text once. $${name} emits literal ${name}.
func Render(text string, values map[string]string) (string, error) {
	return render(text, values, false)
}

func render(text string, values map[string]string, validateOnly bool) (string, error) {
	if strings.ContainsRune(text, 0) {
		return "", errors.New("INVALID_TEMPLATE")
	}
	var out strings.Builder
	for {
		before, tail, found := strings.Cut(text, "${")
		if !found {
			out.WriteString(text)
			return out.String(), nil
		}
		name, rest, closed := strings.Cut(tail, "}")
		if !closed || strings.Contains(name, "{") {
			return "", errors.New("INVALID_PLACEHOLDER")
		}
		text = rest
		if literal, escaped := strings.CutSuffix(before, "$"); escaped {
			out.WriteString(literal + "${" + name + "}")
			continue
		}
		ph, ok := placeholder(name)
		if !ok {
			return "", errors.New("UNKNOWN_PLACEHOLDER")
		}
		if ph.Context == "release" || ph.Context == "version" {
			return "", fmt.Errorf("PROCESS_ONLY_PLACEHOLDER: %s", name)
		}
		if validateOnly {
			continue
		}
		value := values[name]
		if value == "" || strings.ContainsRune(value, 0) {
			return "", fmt.Errorf("MISSING_CONTEXT: %s", name)
		}
		out.WriteString(before)
		out.WriteString(value)
	}
}
