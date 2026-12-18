package tui

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"github.com/procris/ProjectHub/internal/actions"
	. "github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/i18n"
)

type actionLine struct {
	text   []rune
	cursor int
}

type actionInput struct {
	actionLine
	projectID  string
	projects   []string
	selection  selectionUI
	tokens     []actionToken
	options    []string
	prefix     string
	reference  *actionLine
	matches    []actions.Action
	savedIndex int
}

func (m *Model) openActionInput(p *Project) {
	in := &actionInput{selection: selectionUI{selecting: m.selecting, picks: slices.Clone(m.picks)}}
	if p != nil {
		in.projectID = p.ID
	}
	for _, project := range m.C.Projects {
		if project.Stage != "archived" && !project.Invalid {
			in.projects = append(in.projects, project.ID)
		}
	}
	in.refresh()
	m.modal = &dialog{kind: "action", actionInput: in, original: m.position}
}

func (l *actionLine) edit(k string, msg tea.Msg) {
	switch k {
	case "home", "ctrl+a":
		l.cursor = 0
	case "end", "ctrl+e":
		l.cursor = len(l.text)
	case "left":
		l.cursor = max(0, l.cursor-1)
	case "right":
		l.cursor = min(len(l.text), l.cursor+1)
	case "backspace":
		if l.cursor > 0 {
			l.cursor--
			l.text = slices.Delete(l.text, l.cursor, l.cursor+1)
		}
	case "delete":
		if l.cursor < len(l.text) {
			l.text = slices.Delete(l.text, l.cursor, l.cursor+1)
		}
	case "ctrl+u":
		l.text = l.text[l.cursor:]
		l.cursor = 0
	default:
		var s string
		switch key := msg.(type) {
		case tea.PasteMsg:
			s = key.Content
		case tea.KeyPressMsg:
			s = key.Text
		case nil:
			if utf8.RuneCountInString(k) == 1 {
				s = k
			}
		}
		l.text = slices.Insert(l.text, l.cursor, []rune(s)...)
		l.cursor += utf8.RuneCountInString(s)
	}
}

func (in *actionInput) refresh() {
	tokens, err := lexAction(in.text)
	in.tokens = tokens
	in.prefix, in.options = "", nil
	if in.cursor < len(in.text) && !unicode.IsSpace(in.text[in.cursor]) {
		return
	}
	before := tokens
	if in.cursor < len(in.text) {
		before, err = lexAction(in.text[:in.cursor])
	}
	if err != nil {
		return
	}
	if n := len(before); n > 0 && before[n-1].end == in.cursor {
		if before[n-1].quoted {
			return
		}
		in.prefix = before[n-1].value
		before = before[:n-1]
	}
	in.options = actionOptions(before, in.prefix, in.projects)
}

func (in *actionInput) ghost(index int) string {
	if index < 0 || index >= len(in.options) || in.cursor < len(in.text) {
		return ""
	}
	word := in.options[index]
	if in.prefix == "" && strings.HasPrefix(word, "--") {
		return ""
	}
	return string([]rune(word)[utf8.RuneCountInString(in.prefix):])
}

func (in *actionInput) complete(index int) {
	if in.cursor < len(in.text) && !unicode.IsSpace(in.text[in.cursor]) {
		in.cursor++
		return
	}
	if _, err := lexAction(in.text[:in.cursor]); err != nil {
		in.cursor = min(in.cursor+1, len(in.text))
		return
	}
	if index >= 0 && index < len(in.options) {
		start := in.cursor - utf8.RuneCountInString(in.prefix)
		word := []rune(in.options[index])
		in.text = slices.Replace(in.text, start, in.cursor, word...)
		in.cursor = start + len(word)
	} else if in.cursor == 0 || unicode.IsSpace(in.text[in.cursor-1]) {
		in.cursor = min(in.cursor+1, len(in.text))
		return
	}
	if in.cursor == len(in.text) {
		in.text = append(in.text, ' ')
	}
	in.cursor++
}

func (in *actionInput) target() string {
	if _, n, ok := actionPhrase(in.tokens); ok {
		for i := n; i+1 < len(in.tokens); i += 2 {
			if strings.EqualFold(in.tokens[i].value, "--project") {
				return in.tokens[i+1].value
			}
		}
	}
	return in.projectID
}

func (m *Model) actionInputKey(d *dialog, k string, msg tea.Msg) tea.Cmd {
	in := d.actionInput
	d.err = ""
	if in.reference != nil {
		in.referenceKey(d, k, msg)
		return nil
	}
	switch k {
	case "esc":
		m.position, m.selectionUI, m.modal = d.original, in.selection, d.prev
		return nil
	case "?":
		if _, err := lexAction(in.text[:in.cursor]); err == nil {
			in.reference = &actionLine{}
			in.savedIndex, d.idx = d.idx, 0
			in.filterReference()
			return nil
		}
		in.edit(k, msg)
	case "up", "down":
		if n := len(in.options); n > 0 {
			step := 1
			if k == "up" {
				step = -1
			}
			d.idx = (d.idx + step + n) % n
		}
		return nil
	case "tab", "right":
		in.complete(d.idx)
	case "enter":
		a, args, err := parseAction(in.text)
		if err != nil {
			d.err = err.Error()
			return nil
		}
		return m.dispatchAction(a, args, in.projectID)
	default:
		in.edit(k, msg)
	}
	d.idx = 0
	in.refresh()
	return nil
}

func (in *actionInput) filterReference() {
	query := strings.ToLower(strings.TrimSpace(string(in.reference.text)))
	in.matches = nil
	for _, a := range actions.All {
		fields := []string{a.Phrase, a.ID, a.Page, a.Keys, i18n.T(a.Label), i18n.T(a.Help), strings.Join(a.Aliases, " "), actionUsage(a)}
		if strings.Contains(strings.ToLower(strings.Join(fields, " ")), query) {
			in.matches = append(in.matches, a)
		}
	}
}

func (in *actionInput) referenceKey(d *dialog, k string, msg tea.Msg) {
	switch k {
	case "esc":
		in.reference, d.idx, d.scroll = nil, in.savedIndex, 0
	case "enter":
		if len(in.matches) == 0 {
			return
		}
		a := in.matches[d.idx]
		line := a.Phrase + " "
		for _, arg := range a.Args {
			if arg.Required && arg.Default == "" {
				line += "--" + arg.Name + " "
				break
			}
		}
		in.text = []rune(line)
		in.cursor = len(in.text)
		in.reference, d.idx, d.scroll = nil, 0, 0
		in.refresh()
	case "ctrl+down":
		d.scroll++
	case "ctrl+up":
		d.scroll = max(0, d.scroll-1)
	case "up", "down", "pgup", "pgdown":
		step := map[string]int{"up": -1, "down": 1, "pgup": -8, "pgdown": 8}[k]
		d.idx = max(0, min(len(in.matches)-1, d.idx+step))
		d.scroll = 0
	default:
		in.reference.edit(k, msg)
		d.idx, d.scroll = 0, 0
		in.filterReference()
	}
}
