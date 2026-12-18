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
	def, baseline command.Definition
	raw, repo     string
	original      command.Entry
	editor        sourceEditor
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
	if !slices.Contains([]string{"workspace", "project", "repo"}, d.Scope) {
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
		case "cwd", "program", "args", "timeout_seconds", "env_allow":
			if d.Executor == "workflow" {
				continue
			}
		case "platforms":
			if len(d.Platforms) == 0 {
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

// Reuse untouched YAML nodes (including comments and scalar styles), and
// append the original body byte-for-byte, even if it has mixed line endings.
func (b *commandDraft) source(d command.Definition) (string, error) {
	if b.raw != "" && reflect.DeepEqual(d, b.baseline) {
		return b.raw, nil
	}
	fields, err := commandFields(d)
	if err != nil {
		return "", err
	}
	root := &yaml.Node{Kind: yaml.MappingNode}
	body := ""
	if b.raw != "" {
		head, prose, err := markdown.SplitDocument([]byte(b.raw))
		if err != nil {
			return "", err
		}
		body = prose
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
	return strings.ReplaceAll("---\n"+string(out)+"---\n", "\n", sourceNL(b.raw)) + body, nil
}

func (b *commandDraft) definition(s []string) (command.Definition, error) {
	d := b.def
	d.ID, d.Title, d.Scope, d.Executor = s[cmdID], s[cmdTitle], s[cmdScope], s[cmdExecutor]
	if d.ID == "" && b.original.Key == "" {
		d.ID = commandID(d.Title)
	}
	if d.Executor == "workflow" {
		d.Select, d.OnError = s[cmdSelect], s[cmdError]
		d.Program = command.Program{}
		d.Cwd, d.CwdPath, d.Timeout, d.Env, d.Platforms = "", "", 0, nil, nil
	} else {
		d.Select, d.OnError, d.Steps = "", "", nil
		d.Cwd, d.CwdPath = s[cmdCwd], ""
		if d.Cwd == "custom" {
			d.CwdPath = s[cmdPath]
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
