package tui

import (
	tea "charm.land/bubbletea/v2"
	"github.com/procris/ProjectHub/internal/i18n"
	"slices"
	"strings"
)

type choice struct{ id, caption, disabled, help string }

func (d *dialog) multiChoices(index int, ids []string) {
	d.choices(index, ids...)
	for j, id := range ids {
		d.fields[index].options[j].caption = id
	}
	d.fields[index].multiple = true
}
func choiceLabel(id string) string {
	switch id {
	case "":
		return i18n.T("Unset")
	case "true", "yes":
		return i18n.T("Yes")
	case "false", "no":
		return i18n.T("No")
	}
	if _, ok := labels[id]; ok {
		return label(id)
	}
	return i18n.T(id)
}
func batchCaption(id string) string {
	switch id {
	case "agent":
		return i18n.T("Agent")
	case "tasks":
		return i18n.T("Tasks")
	case "command":
		return i18n.T("Commands")
	}
	return choiceLabel(id)
}
func (d *dialog) choices(i int, ids ...string) {
	d.fields[i].options = nil
	for _, id := range ids {
		d.fields[i].options = append(d.fields[i].options, choice{id: id, caption: choiceLabel(id)})
	}
}
func (d *dialog) visible(i int) bool { return i >= len(d.fields) || d.hidden == nil || !d.hidden(i) }
func (m *Model) pick(title, current string, items []choice, commit func(string) tea.Cmd) {
	parent := m.modal
	var shown []choice
	var filter string
	m.menu(title, []string{""}, func(i int) tea.Cmd {
		if i >= len(shown) {
			return nil
		}
		if shown[i].disabled != "" {
			m.modal.err = shown[i].disabled
			return nil
		}
		m.modal = parent
		return commit(shown[i].id)
	})
	d := m.modal
	d.prev = parent
	d.picker = true
	rebuild := func() {
		shown = nil
		d.lines = nil
		d.idx = 0
		d.err = ""
		d.title = title + " " + filter
		for _, c := range items {
			if !strings.Contains(strings.ToLower(c.caption+" "+c.id), strings.ToLower(filter)) {
				continue
			}
			if c.id == current {
				d.idx = len(shown)
			}
			line := c.caption
			if c.disabled != "" {
				line += " · " + c.disabled
			}
			shown = append(shown, c)
			d.lines = append(d.lines, line)
		}
		if len(shown) == 0 {
			d.lines = []string{i18n.T("No records")}
		}
	}
	rebuild()
	d.describe = func(i int) string {
		if i < len(shown) {
			return shown[i].help
		}
		return ""
	}
	d.onKey = func(k string, msg tea.Msg) bool {
		if k == "backspace" {
			r := []rune(filter)
			if len(r) > 0 {
				filter = string(r[:len(r)-1])
			}
		} else if key, ok := msg.(tea.KeyPressMsg); ok && key.Text != "" && k != "enter" {
			filter += key.Text
		} else {
			return false
		}
		rebuild()
		return true
	}
}
func (m *Model) choiceKey(d *dialog, k string, msg tea.Msg) tea.Cmd {
	i := d.idx
	field := &d.fields[i]
	current := field.input.Value()
	if field.multiple {
		selected := csv(current)
		var open func(int)
		open = func(row int) {
			var lines []string
			for _, opt := range field.options {
				box := "[ ] "
				if slices.Contains(selected, opt.id) {
					box = "[✓] "
				}
				lines = append(lines, box+opt.caption)
			}
			m.menu(field.label, lines, func(j int) tea.Cmd {
				id := field.options[j].id
				if idx := slices.Index(selected, id); idx >= 0 {
					selected = slices.Delete(selected, idx, idx+1)
				} else {
					selected = append(selected, id)
				}
				open(j)
				return nil
			})
			menu := m.modal
			menu.prev = d
			menu.idx = row
			menu.picker = true
			menu.hint = i18n.T("Enter Toggle · Ctrl+S Apply")
			menu.actions["ctrl+s"] = func() tea.Cmd { field.input.SetValue(strings.Join(selected, ", ")); m.modal = d; return nil }
		}
		open(0)
		return nil
	}
	set := func(id string) tea.Cmd {
		field.input.SetValue(id)
		if d.changed != nil {
			return d.changed(i)
		}
		return nil
	}
	if k == "left" || k == "right" {
		j := slices.IndexFunc(field.options, func(c choice) bool { return c.id == current })
		if j >= 0 {
			n := len(field.options)
			step := 1
			if k == "left" {
				step = -1
			}
			for range n {
				j = (j + n + step) % n
				if field.options[j].disabled == "" {
					return set(field.options[j].id)
				}
			}
		}
	}
	m.pick(field.label, current, field.options, set)
	if k != "enter" && k != "space" && k != " " {
		m.modal.onKey(k, msg)
	}
	return nil
}
func (d *dialog) defaultChoices() {
	for i, field := range d.fields {
		switch field.label {
		case i18n.T("Stage: idea research active paused maintenance archived"), i18n.T("Stage"), "stage":
			ids := []string{"idea", "research", "active", "paused", "maintenance", "archived"}
			if field.label == "stage" {
				ids = append([]string{""}, ids...)
			}
			d.choices(i, ids...)
		case i18n.T("Status: idea todo doing review done archived"):
			d.choices(i, "idea", "todo", "doing", "review", "done", "archived")
		case i18n.T("Priority: low normal high"):
			d.choices(i, "low", "normal", "high")
		case i18n.T("Type: file directory obsidian url"):
			d.choices(i, "file", "directory", "obsidian", "url")
		case i18n.T("Desktop (true/false)"), i18n.T("Mute in-app alerts (true/false)"):
			d.choices(i, "false", "true")
		case i18n.T("replace / remap / omit / manual / keep"):
			d.choices(i, "replace", "remap", "omit", "manual", "keep")
		}
	}
}
