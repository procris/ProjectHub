package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/i18n"
	"github.com/rivo/uniseg"
)

type sourceEditor struct {
	context               builderContext
	prompt                bool
	nl                    string
	source, original, err string
	pos, top              int // byte offset at a grapheme boundary, first visual row
	apply                 func(string) error
}

type sourceRow struct {
	start, end int
}

func sourceNL(s string) string {
	if strings.HasPrefix(s, "---\r\n") {
		return "\r\n"
	}
	return "\n"
}

// Wrap and locate the caret in the same pass. Reserve the final cell for
// the insertion point, including when a line exactly fills the viewport.
func (e *sourceEditor) layout(w, h int) ([]sourceRow, int, int) {
	e.pos = min(e.pos, len(e.source))
	var rows []sourceRow
	start, col, x, y := 0, 0, 0, 0
	g := uniseg.NewGraphemes(e.source)
	for g.Next() {
		a, b := g.Positions()
		if g.Str() == "\n" || g.Str() == "\r\n" {
			rows = append(rows, sourceRow{start, a})
			start, col = b, 0
			continue
		}
		n := g.Width()
		if n == 0 {
			n = width(domain.Safe(g.Str()))
		}
		if col+n >= w {
			rows = append(rows, sourceRow{start, a})
			start, col = a, 0
		}
		if e.pos > a && e.pos < b {
			e.pos = b
		}
		col += n
	}
	rows = append(rows, sourceRow{start, len(e.source)})
	for y+1 < len(rows) && rows[y+1].start <= e.pos {
		y++
	}
	x = width(domain.Safe(e.source[rows[y].start:e.pos]))
	e.top = max(0, min(e.top, y, len(rows)-h), y-h+1)
	return rows, min(w-1, x), y
}

func sourceHints(w int) []string {
	return hintLines(insertHint()+" · "+i18n.T("Ctrl+S Apply to draft · Esc Back"), w-8)
}
func (e *sourceEditor) viewport(w, h int) ([]string, int) {
	lines := errorLines(e.err, w-8, h/3)
	if len(lines) == 0 {
		lines = []string{""}
	}
	return lines, h - 2 - len(sourceHints(w)) - len(lines)
}

func (v *canvas) drawEditor() {
	e := v.modal.editor
	clear(v.lines)
	clear(v.styles)
	errors, h := e.viewport(v.W, v.H)
	v.mouseBounds(4, 1+len(errors), v.w-4, h)
	rows, x, y := e.layout(v.w-4, h)
	body := make([]string, v.H-2)
	copy(body, errors)
	for i, r := range rows[e.top:min(len(rows), e.top+h)] {
		body[i+len(errors)] = e.source[r.start:r.end]
	}
	hints := sourceHints(v.W)
	copy(body[len(body)-len(hints):], hints)
	title := "Markdown"
	if e.prompt {
		title = i18n.T("Prompt")
	}
	v.frame(0, 1, v.w, f("%s · %d/%d", title, y+1, len(rows)), body, accent)
	v.action(v.H-len(hints), "F2 "+i18n.T("Insert placeholder"), "f2")
	for i, line := range hints {
		v.hotkeys(v.H-len(hints)+i, 2, line)
	}
	for i := range errors {
		v.paint(2+i, 2, v.w-4, failure, background, true)
	}
	v.cursor = tea.NewCursor(4+x, 1+len(errors)+y-e.top)
}

func (m *Model) editorKey(k string, msg tea.Msg) tea.Cmd {
	if m.W < 80 || m.H < 24 {
		return nil
	}
	d := m.modal
	e := d.editor
	_, h := e.viewport(m.W, m.H)
	switch k {
	case "ctrl+space", "f2":
		e.layout(m.W-8, h)
		process, ok := e.templateField()
		if !ok || e.context == nil {
			e.err = i18n.T("Select a text argument or prompt body")
			return nil
		}
		m.pickPlaceholder(e.context(), process, func(token string) {
			e.source = e.source[:e.pos] + token + e.source[e.pos:]
			e.pos += len(token)
			e.err = ""
		})
		return nil
	case "esc":
		closeEditor := func() tea.Cmd { m.modal = d; d.editor = nil; return nil }
		if e.source == e.original {
			return closeEditor()
		}
		title := i18n.T("Discard Markdown changes?")
		if e.prompt {
			title = i18n.T("Discard prompt changes?")
		}
		m.confirm(title, i18n.T("Unsaved changes will be lost"), closeEditor)
		return nil
	case "ctrl+s":
		if err := e.apply(e.source); err != nil {
			e.err = err.Error()
			return nil
		}
		d.editor = nil
		return nil
	case "ctrl+home":
		e.pos = 0
		return nil
	case "ctrl+end":
		e.pos = len(e.source)
		return nil
	}
	rows, x, y := e.layout(m.W-8, h)
	left, right := e.pos, e.pos
	insert := ""
	nl := sourceNL(e.source)
	if e.prompt {
		nl = e.nl
	}
	switch k {
	case "home":
		e.pos = rows[y].start
		return nil
	case "end":
		e.pos = rows[y].end
		return nil
	case "up", "down", "pgup", "pgdown":
		step := map[string]int{"up": -1, "down": 1, "pgup": -h, "pgdown": h}[k]
		r := rows[max(0, min(len(rows)-1, y+step))]
		e.pos = r.start
		g := uniseg.NewGraphemes(e.source[r.start:r.end])
		for g.Next() {
			x -= width(domain.Safe(g.Str()))
			if x < 0 {
				break
			}
			e.pos += len(g.Str())
		}
		return nil
	case "left", "backspace":
		g := uniseg.NewGraphemes(e.source[:e.pos])
		for g.Next() {
			left, _ = g.Positions()
		}
		if k == "left" {
			e.pos = left
			return nil
		}
	case "right", "delete":
		g := uniseg.NewGraphemes(e.source[e.pos:])
		if g.Next() {
			right += len(g.Str())
		}
		if k == "right" {
			e.pos = right
			return nil
		}
	case "enter":
		insert = nl
	case "tab":
		insert = "  "
	default:
		switch t := msg.(type) {
		case tea.PasteMsg:
			text := strings.ReplaceAll(strings.ReplaceAll(t.Content, "\r\n", "\n"), "\r", "\n")
			insert = strings.ReplaceAll(text, "\n", nl)
		case tea.KeyPressMsg:
			insert = t.Text
		}
		if insert == "" {
			return nil
		}
	}
	e.source = e.source[:left] + insert + e.source[right:]
	e.pos = left + len(insert)
	e.err = ""
	return nil
}
