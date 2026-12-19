package tui

import (
	"maps"
	"regexp"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/procris/ProjectHub/internal/command"
	"github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/i18n"
	"github.com/procris/ProjectHub/internal/storage/markdown"
)

var shortcutPattern = regexp.MustCompile(`^[a-bd-zA-BD-Z]{2}$`)

func shortcutOwner(key string) (string, bool) {
	parts := strings.Split(key, "/")
	for _, part := range parts[1:] {
		if !domain.ID(part) {
			return "", false
		}
	}
	switch {
	case key == command.Builtin, parts[0] == "workspace" && len(parts) == 2:
		return "", true
	case parts[0] == "project" && len(parts) == 3, parts[0] == "repo" && len(parts) == 4:
		return parts[1], true
	}
	return "", false
}

type shortcutIndex struct {
	pairs   map[string]string
	keys    map[string][]string
	entries map[string]command.Entry
	warning string
}

func (m *Model) shortcutIndex(p *domain.Project, entries []command.Entry) shortcutIndex {
	return m.paletteIndex(p, entries, false)
}
func (m *Model) paletteIndex(p *domain.Project, entries []command.Entry, workspace bool) shortcutIndex {
	var s shortcutIndex
	if p == nil {
		return s
	}
	data, err := m.app.Commands.Store.Shortcuts()
	if err != nil {
		s.warning = domain.Safe("command-shortcuts.md: " + err.Error())
		return s
	}
	s.pairs = map[string]string{}
	s.keys = map[string][]string{}
	s.entries = map[string]command.Entry{}
	for _, e := range entries {
		s.entries[e.Key] = e
	}
	for _, key := range slices.Sorted(maps.Keys(data.Bindings)) {
		if workspace && !strings.HasPrefix(key, "workspace/") {
			continue
		}
		owner, valid := shortcutOwner(key)
		if valid && owner != "" && owner != p.ID && m.C.Find(owner) != nil {
			continue
		}
		pair := data.Bindings[key]
		s.pairs[key] = pair
		_, found := s.entries[key]
		switch {
		case !valid || !found:
			s.warning = i18n.T("Stale shortcut · F1") + ": " + domain.Safe(key)
		case !shortcutPattern.MatchString(pair) || strings.ToUpper(pair) != pair:
			s.warning = i18n.T("Invalid shortcut · F1") + ": " + key
		default:
			s.keys[pair] = append(s.keys[pair], key)
			if len(s.keys[pair]) > 1 {
				s.warning = i18n.T("Shortcut conflict · F1") + " ^" + pair + ": " + strings.Join(s.keys[pair], ", ")
			}
		}
	}
	return s
}

func (s shortcutIndex) row(e command.Entry) string {
	pair, ok := s.pairs[e.Key]
	if !ok {
		return entryText(e)
	}
	label := "^" + domain.Safe(pair)
	if len(s.keys[pair]) != 1 {
		label += " ⚠"
	}
	return label + " · " + entryText(e)
}

func (m *Model) shortcutHelp(p *domain.Project, s shortcutIndex) {
	prev := m.modal
	keys := slices.Sorted(maps.Keys(s.pairs))
	var lines []string
	for _, key := range keys {
		e, ok := s.entries[key]
		if !ok {
			e = command.Entry{Key: domain.Safe(key), Problem: i18n.T("Stale shortcut")}
		}
		lines = append(lines, s.row(e))
	}
	m.menu(i18n.T("Shortcuts"), lines, func(i int) tea.Cmd {
		key := keys[i]
		m.modal = prev
		m.editShortcut(p, command.Entry{Key: key})
		return nil
	})
	m.modal.hint = i18n.T("Ctrl+letter twice in palette · K Set shortcut on Commands page")
	m.modal.prev = prev
	m.modal.err = s.warning
}

func ctrlLetter(k string) string {
	if code, ok := strings.CutPrefix(k, "ctrl+"); ok && len(code) == 1 && code[0] >= 'a' && code[0] <= 'z' && code != "c" {
		return strings.ToUpper(code)
	}
	return ""
}

func (m *Model) editShortcut(p *domain.Project, e command.Entry) {
	prev := m.modal
	store := m.app.Commands.Store
	data, err := store.Shortcuts()
	if err != nil {
		m.details("command-shortcuts.md", domain.Safe(err.Error()))
		m.modal.prev = prev
		return
	}
	m.form(i18n.T("Set shortcut")+" · "+domain.Safe(e.Key), []string{i18n.T("Shortcut · blank clears")}, []string{data.Bindings[e.Key]}, func(values []string) tea.Cmd {
		raw := strings.TrimSpace(values[0])
		pair := strings.TrimPrefix(raw, "^")
		_, valid := shortcutOwner(e.Key)
		if raw != "" && (!valid || !shortcutPattern.MatchString(pair)) {
			m.modal.err = i18n.T("Use two Latin letters, e.g. ^GP · Ctrl+C reserved")
			return nil
		}
		pair = strings.ToUpper(pair)
		next := markdown.Shortcuts{Hash: data.Hash, Bindings: maps.Clone(data.Bindings)}
		delete(next.Bindings, e.Key)
		var conflicts []string
		if pair != "" {
			owner, _ := shortcutOwner(e.Key)
			for key, v := range next.Bindings {
				other, ok := shortcutOwner(key)
				if ok && strings.EqualFold(pair, v) && (owner == "" || other == "" || owner == other) {
					conflicts = append(conflicts, key)
					delete(next.Bindings, key)
				}
			}
			next.Bindings[e.Key] = pair
		}
		save := func() tea.Cmd {
			return m.async(func() error { return store.SaveShortcuts(next) }, func() tea.Cmd {
				m.modal = prev
				if prev != nil && prev.palette != nil {
					m.modal = nil
				}
				if m.page == "6" {
					m.shortcuts = m.shortcutIndex(p, m.entries)
				}
				return m.notify(i18n.T("Saved"))
			})
		}
		if len(conflicts) > 0 {
			slices.Sort(conflicts)
			m.confirm(i18n.T("Reassign shortcut?"), "^"+pair+" · "+strings.Join(conflicts, ", ")+" → "+e.Key, save)
			return nil
		}
		return save()
	})
	d := m.modal
	d.prev = prev
	d.hint = i18n.T("F2 Record / check · H/I/J/M may alias Backspace/Tab/Enter")
	var recorded string
	d.onKey = func(k string, msg tea.Msg) bool {
		if k == "f2" {
			d.capture = true
			recorded = ""
			d.err = i18n.T("Press two Ctrl letters · Esc Cancel")
			return true
		}
		if !d.capture {
			return false
		}
		if key, ok := msg.(tea.KeyPressMsg); ok && key.IsRepeat {
			return true
		}
		if k == "esc" || k == "ctrl+c" {
			d.capture = false
			d.err = ""
			return true
		}
		letter := ctrlLetter(k)
		if letter == "" {
			d.err = i18n.T("Unsupported or aliased key") + ": " + domain.Safe(k)
			return true
		}
		recorded += letter
		d.err = "^" + recorded + "_"
		if len(recorded) == 2 {
			d.fields[0].input.SetValue(recorded)
			d.err = ""
			d.capture = false
		}
		return true
	}
}
