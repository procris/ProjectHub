package tui

import (
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/procris/ProjectHub/internal/command"
	"github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/i18n"
	"github.com/procris/ProjectHub/internal/storage/markdown"
	"go.yaml.in/yaml/v3"
)

type commandDraft struct {
	workspaceOnly   bool
	def, baseline   command.Definition
	raw, repo, body string
	original        command.Entry
	editor          sourceEditor
}

var commandSeparators = regexp.MustCompile(`[^a-z0-9]+`)

func commandID(title string) string {
	id := strings.Trim(commandSeparators.ReplaceAllString(strings.ToLower(title), "-"), "-")
	if id == "" {
		return "command"
	}
	if len(id) > 64 {
		id = id[:64]
	}
	if !domain.ID(id) {
		return "cmd-" + id
	}
	return id
}

// Keep the portable program: Decode resolves a host-specific override into
// Entry.Def, which must never become the new default when editing the title.
func (b *commandDraft) parse(raw, repo string) (command.Definition, error) {
	var d command.Definition
	head, _, err := markdown.SplitDocument([]byte(raw))
	if err != nil {
		return d, fmt.Errorf("Markdown: %w", err)
	}
	dec := yaml.NewDecoder(strings.NewReader("\n" + head))
	dec.KnownFields(true)
	if err := dec.Decode(&d); err != nil {
		return d, fmt.Errorf("%s", strings.TrimSpace(strings.TrimPrefix(err.Error(), "yaml: unmarshal errors:")))
	}
	key := d.Scope + "/" + d.ID
	if b.original.Key != "" {
		key = b.original.Key
	}
	e := command.Entry{Key: key, Text: raw}
	code := command.Decode(&e)
	fail := func(field, msg string) error {
		line := 1
		for i, s := range strings.Split(head, "\n") {
			if strings.HasPrefix(s, field+":") {
				line = i + 2
				break
			}
		}
		return fmt.Errorf("%s %d · %s: %s", i18n.T("Line"), line, field, msg)
	}
	if d.Schema != 1 {
		return d, fail("schema", "INVALID_SCHEMA")
	}
	if d.Kind != "command" {
		return d, fail("kind", "INVALID_KIND")
	}
	if !domain.ID(d.ID) {
		return d, fail("id", "INVALID_ID")
	}
	if b.workspaceOnly && d.Scope != "workspace" || !slices.Contains([]string{"workspace", "project", "repo"}, d.Scope) {
		return d, fail("scope", "INVALID_SCOPE")
	}
	if b.original.Key != "" {
		parts := strings.Split(key, "/")
		hint := i18n.T("Create a new command to change its ID, scope or owner")
		if d.ID != parts[len(parts)-1] {
			return d, fail("id", hint)
		}
		if d.Scope != parts[0] || d.Scope == "repo" && repo != b.original.Repo {
			return d, fail("scope", hint)
		}
	}
	if code != "" && code != "DISABLED" {
		field := map[string]string{"INVALID_SCOPE": "title", "INVALID_ENV": "env_allow", "INVALID_PROGRAM": "program", "INVALID_PLATFORM": "platforms", "INVALID_PROCESS": "cwd", "INVALID_WORKFLOW": "select", "INVALID_STEP": "steps"}[code]
		if code == "INVALID_PROCESS" && (d.Timeout < 1 || d.Timeout > 86400) {
			field = "timeout_seconds"
		}
		if code == "INVALID_PROGRAM" && d.Program.Program != "" {
			field = "args"
		}
		switch code {
		case "INVALID_ACTION":
			field = "action"
		case "INVALID_ARGUMENTS":
			field = "arguments"
		case "INVALID_PROMPT":
			if strings.TrimSpace(command.Body(raw)) == "" {
				return d, fmt.Errorf("%s: %s", i18n.T("Prompt"), i18n.T("Prompt is required"))
			}
			field = "cwd"
			if d.Terminal != "separate" {
				field = "terminal"
			}
		}
		if strings.Contains(code, "PLACEHOLDER") || code == "INVALID_TEMPLATE" {
			if d.Executor == "prompt" {
				return d, fmt.Errorf("%s: %s", i18n.T("Prompt"), code)
			}
			field = "arguments"
		}
		if field == "" {
			field = "executor"
		}
		return d, fail(field, code)
	}
	return d, nil
}

func commandFields(d command.Definition) ([]*yaml.Node, error) {
	var node yaml.Node
	if err := node.Encode(d); err != nil {
		return nil, err
	}
	var fields []*yaml.Node
	for i := 0; i < len(node.Content); i += 2 {
		k := node.Content[i].Value
		switch k {
		case "select", "steps", "on_error":
			if d.Executor != "workflow" {
				continue
			}
		case "cwd", "cwd_path":
			if d.Executor != "process" && d.Executor != "prompt" {
				continue
			}
		case "terminal":
			if d.Executor != "prompt" {
				continue
			}
		case "action", "arguments":
			if d.Executor != "internal" || k == "arguments" && len(d.Arguments) == 0 {
				continue
			}
		case "program", "args", "timeout_seconds", "env_allow":
			if d.Executor != "process" {
				continue
			}
		case "platforms":
			if d.Executor != "process" || len(d.Platforms) == 0 {
				continue
			}
		case "disabled":
			if !d.Disabled {
				continue
			}
		case "metadata":
			if len(d.Metadata) == 0 {
				continue
			}
		}
		fields = append(fields, node.Content[i:i+2]...)
	}
	return fields, nil
}

func commandValue(fields []*yaml.Node, key string) *yaml.Node {
	for i := 0; i < len(fields); i += 2 {
		if fields[i].Value == key {
			return fields[i+1]
		}
	}
	return nil
}

func mergeArguments(old, next *yaml.Node) {
	if old.Kind != yaml.MappingNode || next.Kind != yaml.MappingNode {
		return
	}
	var kept []*yaml.Node
	for i := 0; i < len(old.Content); i += 2 {
		key, value := old.Content[i], old.Content[i+1]
		if replacement := commandValue(next.Content, key.Value); replacement != nil {
			if replacement.Value != value.Value {
				replacement.HeadComment, replacement.LineComment, replacement.FootComment = value.HeadComment, value.LineComment, value.FootComment
				value = replacement
			}
			kept = append(kept, key, value)
		}
	}
	for i := 0; i < len(next.Content); i += 2 {
		if commandValue(old.Content, next.Content[i].Value) == nil {
			kept = append(kept, next.Content[i:i+2]...)
		}
	}
	next.Content = kept
}

// Reuse untouched YAML nodes (including comments and scalar styles), and
// append the original body byte-for-byte, even if it has mixed line endings.
func (b *commandDraft) source(d command.Definition) (string, error) {
	if b.raw != "" && reflect.DeepEqual(d, b.baseline) {
		return strings.TrimSuffix(b.raw, command.Body(b.raw)) + b.body, nil
	}
	fields, err := commandFields(d)
	if err != nil {
		return "", err
	}
	root := &yaml.Node{Kind: yaml.MappingNode}
	if b.raw != "" {
		head, _, err := markdown.SplitDocument([]byte(b.raw))
		if err != nil {
			return "", err
		}
		var doc yaml.Node
		if err := yaml.Unmarshal([]byte(head), &doc); err != nil {
			return "", err
		}
		root = doc.Content[0]
		before, err := commandFields(b.baseline)
		if err != nil {
			return "", err
		}
		var kept []*yaml.Node
		for i := 0; i < len(root.Content); i += 2 {
			key, old := root.Content[i], root.Content[i+1]
			next, prev := commandValue(fields, key.Value), commandValue(before, key.Value)
			if next == nil && prev != nil {
				continue
			}
			if next != nil && !reflect.DeepEqual(next, prev) {
				if key.Value == "arguments" {
					mergeArguments(old, next)
				}
				next.HeadComment, next.LineComment, next.FootComment = old.HeadComment, old.LineComment, old.FootComment
				old = next
			}
			kept = append(kept, key, old)
		}
		root.Content = kept
	}
	for i := 0; i < len(fields); i += 2 {
		if commandValue(root.Content, fields[i].Value) == nil {
			root.Content = append(root.Content, fields[i], fields[i+1])
		}
	}
	out, err := yaml.Marshal(root)
	if err != nil {
		return "", err
	}
	return strings.ReplaceAll("---\n"+string(out)+"---\n", "\n", sourceNL(b.raw)) + b.body, nil
}

func (b *commandDraft) definition(s []string) (command.Definition, error) {
	d := b.def
	d.ID, d.Title, d.Scope, d.Executor = s[cmdID], s[cmdTitle], s[cmdScope], s[cmdExecutor]
	if d.ID == "" && b.original.Key == "" {
		d.ID = commandID(d.Title)
	}
	switch d.Executor {
	case "workflow":
		d.Select, d.OnError = s[cmdSelect], s[cmdError]
	case "prompt", "process":
		d.Cwd, d.CwdPath = s[cmdCwd], ""
		if d.Cwd == "custom" {
			d.CwdPath = s[cmdPath]
		}
		if d.Executor == "prompt" {
			d.Terminal = s[cmdTerminal]
			break
		}
		d.Program.Program = s[cmdProgram]
		if d.Program.Program == "custom" {
			d.Program.Program = s[cmdCustom]
		}
		n, err := strconv.Atoi(s[cmdTimeout])
		if err != nil {
			return d, fmt.Errorf("timeout_seconds: %w", err)
		}
		d.Timeout = n
		if strings.Join(d.Env, ", ") != s[cmdEnv] {
			d.Env = csv(s[cmdEnv])
		}
	}
	return d, nil
}
