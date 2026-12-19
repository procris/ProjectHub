package tui

import (
	"os"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/procris/ProjectHub/internal/actions"
	. "github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/i18n"
)

func actionUsage(a actions.Action) string {
	var parts []string
	for _, arg := range a.Args {
		value := arg.Kind
		if len(arg.Values) > 0 {
			value = strings.Join(arg.Values, "|")
		}
		s := "--" + arg.Name + " <" + value + ">"
		if arg.Default != "" {
			s += "=" + arg.Default
		}
		if !arg.Required {
			s = "[" + s + "]"
		}
		parts = append(parts, s)
	}
	return strings.Join(parts, " ")
}

func actionExample(a actions.Action) string {
	for _, arg := range a.Args {
		if arg.Kind == "text" {
			return a.Phrase + " --" + arg.Name + ` "Update dependencies"`
		}
		if len(arg.Values) > 0 {
			return a.Phrase + " --" + arg.Name + " " + arg.Values[0]
		}
	}
	return a.Phrase
}

func (v *canvas) actionDetails(a actions.Action, id string) []string {
	status := i18n.T("Available")
	if reason := v.actionReason(a, id); reason != "" {
		status = "× " + reason
	}
	return []string{status, i18n.T(a.Help), i18n.T(a.Page) + " · " + a.Keys, actionUsage(a), i18n.T("Example") + ": " + actionExample(a)}
}

func (v *canvas) drawActionInput(d *dialog) {
	in := d.actionInput
	id := in.target()
	target := id
	if p := v.C.Find(id); p != nil {
		target = p.Title + " · " + id
	} else if target == "" {
		target = i18n.T("No project")
	}
	field := &in.actionLine
	title, help := i18n.T("Actions"), i18n.T("↑↓ Select   Tab / → Complete   Enter Open   Esc Cancel")
	ghost := in.ghost(d.idx)
	options := in.options
	w := min(v.w, 100)
	n := w - 4
	var details []string
	if in.reference != nil {
		field, ghost = in.reference, ""
		title, help = i18n.T("All commands"), i18n.T("↑↓ Select   Ctrl+↑↓ Details   Enter Insert   Esc Back")
		options = nil
		for _, a := range in.matches {
			options = append(options, pair(a.Phrase+" · "+i18n.T(a.Label), a.Keys, n-2))
		}
		if len(in.matches) > 0 {
			details = v.actionDetails(in.matches[d.idx], id)
		} else {
			details = []string{i18n.T("No matches")}
		}
	} else if a, _, ok := actionPhrase(in.tokens); ok {
		details = v.actionDetails(a, id)
	}
	if d.err != "" {
		details = append([]string{"× " + d.err}, details...)
	}
	if d.wait {
		details = []string{i18n.T("Working…")}
	}
	details = wrapped(details, n)
	limit := min(len(details), v.H-16)
	d.scroll = min(d.scroll, len(details)-limit)
	details = details[d.scroll : d.scroll+limit]
	size := min(v.H-12-len(details), max(4, len(options)))
	start := window(d.idx, len(options), size)
	x, y := (v.w-w)/2, 4
	left := Safe(string(field.text[:field.cursor]))
	right := Safe(string(field.text[field.cursor:]))
	left = ansi.TruncateLeft(left, max(0, width(left)-(n-4)), "")
	caret := width(left)
	if _, plain := os.LookupEnv("NO_COLOR"); ghost != "" && (plain || v.theme == 2 || os.Getenv("TERM") == "dumb") {
		ghost = "[" + ghost + "]"
	}
	header := target
	if in.reference == nil {
		header = pair(target, "? "+i18n.T("All commands"), n)
	} else {
		header = pair(i18n.T("Search"), target, n)
	}
	lines := []string{header, "> " + left + ghost + right, dash(n)}
	for i := start; i < start+size; i++ {
		if i >= len(options) {
			lines = append(lines, "")
			continue
		}
		lines = append(lines, mark(i == d.idx)+options[i])
		v.click(x+2, y+4+i-start, n, 1, "option", i, 0)
	}
	lines = append(lines, dash(n))
	lines = append(lines, details...)
	for j := y; j <= y+len(lines)+1; j++ {
		v.styles[j-1] = nil
	}
	v.frame(x, y, w, title, lines, accent)
	if len(options) > 0 {
		v.paint(y+4+d.idx-start, x+2, n, accent, selection, true)
	}
	v.cursor = tea.NewCursor(x+6+caret, y+1)
	// Keep the ghost outside the selectable part of the input row.
	v.mouseBounds(x+6, y+1, min(n-2, width(left+right)), 1)
	if ghost != "" {
		v.paint(y+2, x+4+caret, min(width(ghost), n-2-caret), muted, background, false)
	}
	v.styles[v.H-2] = nil
	for i, line := range hintLines(help, v.w) {
		v.put(v.H-1+i, 0, fit(line, v.w))
		v.hotkeys(v.H-1+i, 0, line)
	}
	if in.reference == nil {
		v.action(y+1, "? "+i18n.T("All commands"), "?")
	}
}
