package command

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/procris/ProjectHub/internal/actions"
	"github.com/procris/ProjectHub/internal/domain"
)

func TestH40DocumentedCommands(t *testing.T) {
	raw, err := os.ReadFile("../../docs/commands.md")
	if err != nil {
		t.Fatal(err)
	}
	_, section, ok := strings.Cut(string(raw), "## Interactive commands")
	if !ok {
		t.Fatal("missing examples")
	}
	section, _, _ = strings.Cut(section, "### Placeholder insertion")
	blocks := strings.Split(section, "```yaml\n")
	if len(blocks) != 3 {
		t.Fatal("expected both examples")
	}
	for i, key := range []string{"workspace/dependency-review", "project/demo/audit-tests"} {
		text, _, ok := strings.Cut(blocks[i+1], "```")
		e := Entry{Key: key, Text: text}
		if code := Decode(&e); !ok || code != "" {
			t.Fatal(key, code)
		}
	}
}

func TestTemplateDefinitions(t *testing.T) {
	const prompt = "Review test coverage in `${project.title}`.\r\nFocus on `${repo.id}` and suggest three missing tests.\r\n"
	raw := "---\r\nschema: 1\r\nkind: command\r\nid: audit-tests\r\ntitle: Review test coverage\r\nscope: project\r\nexecutor: prompt\r\ncwd: repo\r\nterminal: separate\r\n---\r\n" + prompt
	e := Entry{Key: "project/demo/audit-tests", Text: raw}
	if code := Decode(&e); code != "" || e.Text != raw || Body(raw) != prompt || e.Description != prompt {
		t.Fatalf("prompt: %s %q", code, e.Description)
	}
	const internal = `---
schema: 1
kind: command
id: dependency-review
title: Create dependency review
scope: workspace
executor: internal
action: create task # keep this comment
arguments:
  title: "Review dependencies in ${project.title}"
  priority: high
  status: todo
  body: |
    Check direct dependencies for project ${project.id}.
    Include upgrade risks and a rollback plan.
---
Creates one project task for the highlighted project.
`
	e = Entry{Key: "workspace/dependency-review", Text: internal}
	if code := Decode(&e); code != "" || e.Text != internal || e.Def.Action != "create task" ||
		e.Def.Arguments["body"] != "Check direct dependencies for project ${project.id}.\nInclude upgrade risks and a rollback plan.\n" ||
		Body(internal) != "Creates one project task for the highlighted project.\n" {
		t.Fatalf("internal: %s %#v", code, e)
	}
	for _, change := range [][2]string{
		{"create task", "run command"}, {"create task", "create task; echo bad"},
		{"priority: high", "priority: bogus"}, {"status: todo", "status: null"},
		{"priority: high", "bad: value"}, {"${project.title}", "${env.HOME}"},
		{"arguments:", "args: []\narguments:"}, {"arguments:", "cwd: repo\narguments:"},
		{"arguments:", "steps: []\narguments:"}, {"arguments:", "terminal: separate\narguments:"},
	} {
		e.Text = strings.Replace(internal, change[0], change[1], 1)
		if Decode(&e) == "" {
			t.Errorf("accepted %q", change)
		}
	}
}

func TestTemplateExecutorFields(t *testing.T) {
	const head = "---\nschema: 1\nkind: command\nid: demo\ntitle: Demo\nscope: project\nexecutor: "
	const process = "process\ncwd: repo\nprogram: demo\ntimeout_seconds: 30\nargs: ['${release.target}']"
	const workflow = "workflow\nselect: explicit\non_error: stop\nsteps:\n  - use: preflight"
	const prompt = "prompt\nterminal: separate\ncwd: repo"
	for _, tc := range []struct {
		fields, body string
		valid        bool
	}{
		{process, "", true}, {workflow, "", true},
		{process + "\naction: ''", "", false}, {workflow + "\narguments: {}", "", false},
		{prompt, " \n", false}, {prompt, "${release.target}", false},
		{prompt, "$${release.target}", true}, {prompt, "${task.id}", true},
		{prompt + "\nprogram: ''", "Test", false}, {prompt + "\narguments: {}", "Test", false},
		{"prompt\ncwd: workspace\nterminal: separate", "Test", false},
		{"prompt\ncwd: repo\nterminal: current", "Test", false},
		{"prompt\ncwd: custom\ncwd_path: root://demo/api\nterminal: separate", "Test", true},
	} {
		e := Entry{Key: "project/p/demo", Text: head + tc.fields + "\n---\n" + tc.body}
		if code := Decode(&e); (code == "") != tc.valid {
			t.Errorf("%+v: %q", tc, code)
		}
	}
	e := Entry{Key: "project/p/demo", Text: head + "prompt\ndisabled: true\n---\n"}
	if code := Decode(&e); code != "DISABLED" {
		t.Errorf("disabled: %s", code)
	}
	b, err := json.Marshal(Definition{})
	if err != nil || strings.Contains(string(b), "Action") || strings.Contains(string(b), "Terminal") || strings.Contains(string(b), "Arguments") {
		t.Fatalf("legacy JSON changed: %s %v", b, err)
	}
}

func TestTemplateActionEligibility(t *testing.T) {
	for _, a := range actions.All {
		want := "INVALID_ACTION"
		args := ""
		if a.Saved {
			want = ""
			switch a.Phrase {
			case "create task", "create workspace-task":
				args = "arguments:\n  title: Review\n"
			case "search projects":
				args = "arguments:\n  query: demo\n"
			}
		}
		for _, action := range []string{a.ID, a.Phrase} {
			e := Entry{Key: "workspace/demo", Text: "---\nschema: 1\nkind: command\nid: demo\ntitle: Demo\nscope: workspace\nexecutor: internal\naction: " + action + "\n" + args + "---\n"}
			if code := Decode(&e); code != want {
				t.Errorf("%s: %q, want %q", action, code, want)
			}
		}
	}
}

func TestTemplateRender(t *testing.T) {
	p := &domain.Project{Tags: []string{"web", "api"}, Tasks: make([]domain.Task, 1)}
	p.ID, p.Title = "p", `"${task.id}" $HOME`
	p.Tasks[0].ID, p.Tasks[0].Title = "t", "Review"
	r := &domain.Repo{ID: "api", Title: "Demo API"}
	ref := &TaskRef{Scope: "project", Owner: "p", ID: "t"}
	values := Values(p, r, ref)
	got, err := Render("${project.title}\n${project.tags}: ${task.title} ${repo.title} $${env.HOME}", values)
	if err != nil || got != p.Title+"\napi, web: Review Demo API ${env.HOME}" || p.Tags[0] != "web" {
		t.Fatalf("render: %q %v", got, err)
	}
	ref.Owner = "other"
	if Values(p, nil, ref)["task.id"] != "" {
		t.Error("exposed unbound task")
	}
	for _, text := range []string{"${repo.id}", "${task.id}", "${}", "${project.id", "${${project.id}}", "${env.HOME}", "${version.next}", "${release.target}", "x\x00"} {
		got, err := Render(text, map[string]string{"env.HOME": "fake", "version.next": "1", "release.target": "x"})
		if err == nil || got != "" {
			t.Errorf("accepted %q", text)
		}
	}
}

func TestTemplateProcessCompatibility(t *testing.T) {
	const legacy = "project.id project.title repo.id repo.path task.id version.current version.next release.campaign_id release.item_id release.attempt_id release.component_id release.target release.criterion release.expected_sha"
	seen := map[string]bool{}
	for _, ph := range Placeholders {
		if seen[ph.Name] || ph.Description == "" || ph.Context == "" || ph.Example == "" {
			t.Errorf("invalid catalog entry: %+v", ph)
		}
		seen[ph.Name] = true
		if validProgram(Program{"demo", []string{"${" + ph.Name + "}"}}) != strings.Contains(" "+legacy+" ", " "+ph.Name+" ") {
			t.Errorf("process eligibility changed: %s", ph.Name)
		}
	}
	for _, name := range strings.Fields(legacy) {
		if !seen[name] {
			t.Errorf("missing %s", name)
		}
	}
}
