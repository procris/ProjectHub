package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/procris/ProjectHub/internal/actions"
	"github.com/procris/ProjectHub/internal/command"
	"github.com/procris/ProjectHub/internal/i18n"
	"github.com/procris/ProjectHub/internal/storage/markdown"
	"go.yaml.in/yaml/v3"
)

type builderContext func() map[string]string

func (m *Model) internalArguments(def *command.Definition, update func(), context builderContext) {
	parent := m.modal
	a, ok := actions.Lookup(def.Action)
	if !ok || !a.Saved || len(a.Args) == 0 {
		return
	}
	var labels, initial []string
	for _, arg := range a.Args {
		label := arg.Name + " · " + arg.Kind
		if arg.Required || arg.Name == "title" {
			label += " (✱)"
		}
		if arg.Name == "body" {
			label = "*" + label
		}
		value, found := def.Arguments[arg.Name]
		if !found {
			value = arg.Default
		}
		labels, initial = append(labels, label), append(initial, value)
	}
	m.form(a.Phrase, labels, initial, func(values []string) tea.Cmd {
		args := make(map[string]string)
		for i, arg := range a.Args {
			if arg.Name == "title" && strings.TrimSpace(values[i]) == "" {
				m.modal.err = i18n.T("Title is required")
				m.modal.focus(i)
				return nil
			}
			if values[i] != "" {
				args[arg.Name] = values[i]
			}
		}
		if err := actions.Validate(a, args, false); err != nil {
			m.modal.err = err.Error()
			return nil
		}
		def.Arguments = args
		m.modal = parent
		update()
		return nil
	})
	m.modal.prev = parent
	for i, arg := range a.Args {
		m.modal.choices(i, arg.Values...)
	}
	m.insertAction(context, false)
}

func insertHint() string {
	return "F2 " + i18n.T("Insert placeholder") + " · Ctrl+Space"
}

func (m *Model) insertAction(context builderContext, process bool) {
	d := m.modal
	d.hint = insertHint()
	insert := func() tea.Cmd {
		if d.idx >= len(d.fields) || len(d.fields[d.idx].options) != 0 {
			d.err = i18n.T("Select a text argument")
			return nil
		}
		d.err = ""
		m.pickPlaceholder(context(), process, d.fields[d.idx].input.InsertString)
		return nil
	}
	d.actions["ctrl+space"], d.actions["f2"] = insert, insert
}

func (m *Model) pickPlaceholder(values map[string]string, process bool, insert func(string)) {
	var items []choice
	for _, ph := range command.Placeholders {
		if process && !ph.Process || ph.Context == "release" || ph.Context == "version" {
			continue
		}
		token := "${" + ph.Name + "}"
		opt := choice{id: token, caption: token, help: i18n.T(ph.Description) + " · " + ph.Context + " · " + ph.Example}
		if values[ph.Name] == "" {
			opt.disabled = i18n.T("Missing context") + ": " + ph.Context
		}
		items = append(items, opt)
	}
	m.pick(i18n.T("Insert placeholder"), "", items, func(token string) tea.Cmd {
		insert(token)
		return nil
	})
}

// Probe the actual scalar under the caret, including quoted, flow-style and
// multiline YAML. Never apply the probe or require a complete valid command.
func (e *sourceEditor) templateField() (process, allowed bool) {
	if e.prompt {
		return false, true
	}
	marker := "PH_INSERT"
	for strings.Contains(e.source, marker) {
		marker += marker
	}
	head, body, err := markdown.SplitDocument([]byte(e.source[:e.pos] + marker + e.source[e.pos:]))
	var def command.Definition
	if err != nil || yaml.Unmarshal([]byte(head), &def) != nil {
		return false, false
	}
	switch def.Executor {
	case "prompt":
		return false, strings.Contains(body, marker)
	case "internal":
		a, ok := actions.Lookup(def.Action)
		if ok && a.Saved {
			for _, arg := range a.Args {
				if len(arg.Values) == 0 && strings.Contains(def.Arguments[arg.Name], marker) {
					return false, true
				}
			}
		}
	case "process":
		contains := func(p command.Program) bool {
			for _, arg := range p.Args {
				if strings.Contains(arg, marker) {
					return true
				}
			}
			return false
		}
		if contains(def.Program) {
			return true, true
		}
		for _, p := range def.Platforms {
			if contains(p) {
				return true, true
			}
		}
	}
	return false, false
}
