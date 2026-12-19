package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/procris/ProjectHub/internal/command"
	"github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/i18n"
)

type commandPalette struct {
	project             *domain.Project
	targets             []domain.BatchTarget
	task                *command.TaskRef
	entries, visible    []command.Entry
	index               shortcutIndex
	page, query, prefix string
	row, prior, scroll  int
}

func (s *commandPalette) update(d *dialog) {
	text := s.query
	if s.prefix != "" {
		text = "^" + s.prefix + "_"
	}
	d.title = text + " · " + i18n.T("Commands") + " · " + s.project.Title
	if len(s.targets) > 0 {
		d.title = text + " · workspace · " + i18n.Count(len(s.targets), "project", "projects")
	}
	d.hint = i18n.T("F1 Shortcuts")
	d.err = s.index.warning
	s.visible = nil
	d.lines = nil
	d.idx, d.scroll = 0, 0
	for _, e := range s.entries {
		line := s.index.row(e)
		if s.prefix != "" {
			pair := s.index.pairs[e.Key]
			if !strings.HasPrefix(pair, s.prefix) || len(s.index.keys[pair]) == 0 {
				continue
			}
		} else if !strings.Contains(strings.ToLower(line+" "+e.Description), strings.ToLower(s.query)) {
			continue
		}
		s.visible = append(s.visible, e)
		d.lines = append(d.lines, line)
	}
	if len(d.lines) == 0 {
		d.lines = []string{i18n.T("No records")}
	}
}

func (s *commandPalette) restore(d *dialog) {
	if s.prefix != "" {
		s.prefix = ""
		s.update(d)
		d.idx, d.scroll = s.prior, s.scroll
	}
}

func (s *commandPalette) activate(m *Model, i int) {
	d := m.modal
	if d == nil || d.palette != s || i < 0 || i >= len(s.visible) {
		return
	}
	e := s.visible[i]
	if e.Key == "5/relationships" {
		m.modal = nil
		m.goPage(s.project, "5", 0)
		return
	}
	if e.Problem != "" || e.Key == "" {
		d.err = e.Problem
		return
	}
	// Recheck both the exact definition and the pair against external edits.
	fresh := m.app.Commands.List(s.project)
	if s.prefix != "" {
		pair := s.index.pairs[e.Key]
		keys := m.paletteIndex(s.project, fresh, len(s.targets) > 0).keys[pair]
		if len(s.index.keys[pair]) != 1 || len(keys) != 1 || keys[0] != e.Key {
			d.err = i18n.T("Shortcut changed or ambiguous · reopen palette")
			return
		}
	}
	for _, current := range fresh {
		if current.Key == e.Key && current.Hash == e.Hash && current.Problem == "" {
			s.restore(d)
			if len(s.targets) > 0 {
				if e.Def.Executor == "internal" || e.Def.Executor == "prompt" {
					m.interactiveTargets(e, s.targets, d)
					return
				}
				m.workspaceBatch(e.Key, s.targets)
				return
			}
			m.preview(command.Request{Project: s.project.ID, Name: e.Key, Task: s.task}, d)
			return
		}
	}
	d.err = i18n.T("Command changed · reopen palette")
}

func (s *commandPalette) key(m *Model, k string, msg tea.Msg) bool {
	d := m.modal
	if m.page != s.page || m.project != "" && m.project != s.project.ID {
		m.modal = nil
		return true
	}
	if m.row != s.row {
		s.row = m.row
		if s.prefix != "" {
			s.restore(d)
			return true
		}
	}
	key, _ := msg.(tea.KeyPressMsg)
	if key.IsRepeat && (strings.HasPrefix(k, "ctrl+") || k == "enter") {
		return true
	}
	if k == "ctrl+c" {
		m.modal = nil
		return true
	}
	if k == "f1" {
		s.restore(d)
		m.shortcutHelp(s.project, s.index)
		return true
	}
	if s.prefix != "" && (k == "esc" || k == "backspace") {
		s.restore(d)
		return true
	}
	if strings.HasPrefix(k, "ctrl+") {
		letter := ctrlLetter(k)
		if letter == "" {
			d.err = i18n.T("Unsupported or aliased key") + ": " + domain.Safe(k)
			return true
		}
		if s.prefix == "" {
			for pair := range s.index.keys {
				if strings.HasPrefix(pair, letter) {
					s.prior, s.scroll = d.idx, d.scroll
					s.prefix = letter
					s.update(d)
					return true
				}
			}
		} else {
			pair := s.prefix + letter
			for i, e := range s.visible {
				if s.index.pairs[e.Key] == pair {
					s.activate(m, i)
					return true
				}
			}
		}
		d.err = i18n.T("No shortcut") + ": ^" + s.prefix + letter
		return true
	}
	if k == "backspace" && s.query != "" {
		r := []rune(s.query)
		s.query = string(r[:len(r)-1])
	} else if paste, ok := msg.(tea.PasteMsg); ok {
		s.query += domain.Safe(paste.Content)
	} else if key.Text != "" {
		s.query += domain.Safe(key.Text)
	} else {
		return false
	}
	s.prefix = ""
	s.update(d)
	return true
}
