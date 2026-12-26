package tui

import (
	"charm.land/bubbles/v2/textarea"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	. "github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/i18n"
	"slices"
	"strings"
	"time"
)

type field struct {
	multiple                 bool
	options                  []choice
	label, initial, baseline string
	input                    textarea.Model
	multi                    bool
}
type dialog struct {
	palette                *commandPalette
	capture                bool
	actionInput            *actionInput
	editor                 *sourceEditor
	picker                 bool
	hidden                 func(int) bool
	changed                func(int) tea.Cmd
	onKey                  func(string, tea.Msg) bool
	cancel                 func() tea.Cmd
	manual                 bool
	nextTarget             bool
	kind, title, hint, err string
	idx, scroll            int
	fields                 []field
	lines                  []string
	meta                   map[int]int // Width of the technical prefix on each source line.
	emphasis               map[int]int // Width of the highlighted prefix, excluding the menu cursor.
	prev                   *dialog
	wait                   bool
	progress               bool
	review                 bool
	original               position
	actions                map[string]func() tea.Cmd
	choose                 func(int) tea.Cmd
	describe               func(int) string
	save                   func([]string) tea.Cmd
}

func (d *dialog) focus(i int) {
	for j := range d.fields {
		d.fields[j].input.Blur()
		if i == j {
			d.fields[j].input.Focus()
		}
	}
	d.idx = i
}
func (d *dialog) values() []string {
	var a []string
	for _, p := range d.fields {
		s := p.input.Value()
		if p.baseline == s {
			s = p.initial
		}
		a = append(a, s)
	}
	return a
}
func (d *dialog) dirty() bool {
	for i, s := range d.values() {
		if s != d.fields[i].initial {
			return true
		}
	}
	return false
}
func (m *Model) form(title string, labels, values []string, save func([]string) tea.Cmd) {
	d := &dialog{kind: "form", title: title, save: save, actions: map[string]func() tea.Cmd{}}
	for i, label := range labels {
		multi := strings.HasPrefix(label, "*")
		t := textarea.New()
		t.Prompt = ""
		t.SetVirtualCursor(false)
		t.EndOfBufferCharacter = ' '
		t.ShowLineNumbers = false
		t.CharLimit = 0
		t.MaxHeight = 0
		t.SetWidth(62)
		t.SetHeight(1)
		if multi {
			t.SetHeight(4)
		}
		t.SetValue(strings.ReplaceAll(values[i], "\r\n", "\n"))
		d.fields = append(d.fields, field{label: strings.TrimPrefix(label, "*"), initial: values[i], baseline: t.Value(), input: t, multi: multi})
	}
	d.defaultChoices()
	d.focus(0)
	m.modal = d
}
func (m *Model) search() {
	m.queryError = ""
	m.lastQuery = m.query
	m.form(i18n.T("Search"), []string{i18n.T("Search")}, []string{m.query}, nil)
	m.modal.kind = "search"
	m.modal.original = m.position
}
func (m *Model) details(title string, lines ...string) {
	m.modal = &dialog{kind: "details", title: title, lines: lines}
}
func (m *Model) menu(title string, lines []string, fn func(int) tea.Cmd) {
	if len(lines) == 0 {
		m.details(title, i18n.T("No records"))
		return
	}
	m.modal = &dialog{kind: "menu", title: title, lines: lines, choose: fn, actions: map[string]func() tea.Cmd{}}
}
func (m *Model) confirm(title, text string, yes func() tea.Cmd) {
	old := m.modal
	d := &dialog{kind: "confirm", title: title, lines: []string{text}, prev: old}
	d.choose = func(i int) tea.Cmd {
		if i == 0 {
			m.modal = old
			return nil
		}
		return yes()
	}
	m.modal = d
}
func (m *Model) async(work func() error, after func() tea.Cmd) tea.Cmd {
	m.modal.wait = true
	return func() tea.Msg { return result{work(), after} }
}
func (m *Model) write(work func() error) tea.Cmd {
	return m.async(work, func() tea.Cmd {
		m.modal = nil
		m.deferred = nil
		return tea.Batch(m.notify(i18n.T("Saved")), m.scan())
	})
}
func (m *Model) dialogKey(k string, msg tea.Msg) tea.Cmd {
	d := m.modal
	if d.actionInput != nil {
		return m.actionInputKey(d, k, msg)
	}
	if d.wait {
		return nil
	}
	if k == "f3" {
		message := d.err
		if d.editor != nil {
			message = d.editor.err
		}
		if message != "" {
			m.details(i18n.T("Error"), message)
			m.modal.prev = d
			return nil
		}
	}
	if d.palette != nil && d.palette.key(m, k, msg) {
		return nil
	}
	if d.editor != nil {
		return m.editorKey(k, msg)
	}
	if d.onKey != nil && d.onKey(k, msg) {
		return nil
	}
	if k == "esc" {
		if d.cancel != nil {
			return d.cancel()
		}
		if d.kind == "init" {
			return tea.Quit
		}
		if d.kind == "search" {
			m.position = d.original
			m.queryError = ""
		} else if d.kind == "form" && d.dirty() {
			m.confirm(i18n.T("Close form?"), i18n.T("Unsaved changes will be lost"), func() tea.Cmd { m.modal = d.prev; return nil })
			return nil
		}
		m.modal = d.prev
		return nil
	}
	if act := d.actions[k]; act != nil {
		return act()
	}
	if d.kind == "search" && k == "enter" {
		if m.queryError != "" {
			return nil
		}
		m.modal = nil
		return nil
	}
	if d.kind == "form" || d.kind == "search" {
		n := len(d.fields)
		if d.kind == "form" {
			if d.idx < n && len(d.fields[d.idx].options) > 0 && k != "tab" && k != "shift+tab" && k != "ctrl+s" {
				return m.choiceKey(d, k, msg)
			}
			if k == "ctrl+s" || k == "enter" && d.idx == n {
				d.err = ""
				return d.save(d.values())
			}
			if k == "enter" && d.idx == n+1 {
				return m.dialogKey("esc", nil)
			}
			if k == "tab" || k == "shift+tab" || k == "enter" && d.idx < n && !d.fields[d.idx].multi {
				step := 1
				if k == "shift+tab" {
					step = -1
				}
				next := (d.idx + step + n + 2) % (n + 2)
				for !d.visible(next) {
					next = (next + step + n + 2) % (n + 2)
				}
				d.focus(next)
				return nil
			}
		}
		if d.idx < n && msg != nil {
			fld := &d.fields[d.idx]
			if paste, ok := msg.(tea.PasteMsg); ok {
				txt := paste.Content
				if !fld.multi {
					txt = Safe(txt)
				}
				fld.input.InsertString(txt)
			} else if key, ok := msg.(tea.KeyPressMsg); ok && key.Text != "" {
				fld.input.InsertString(Safe(key.Text))
			} else if k != "ctrl+v" && k != "tab" && k != "shift+tab" {
				fld.input, _ = fld.input.Update(msg)
			}
			if d.kind == "search" {
				m.query = fld.input.Value()
				m.validateQuery()
				m.row = 0
				m.top = 0
			}
		}
		return nil
	}
	if d.kind == "confirm" || d.kind == "init" {
		switch k {
		case "tab", "shift+tab", "left", "right":
			d.idx = 1 - d.idx
		case "enter":
			if d.kind == "init" && d.idx == 0 {
				return tea.Quit
			}
			return d.choose(d.idx)
		case "up":
			d.scroll = max(0, d.scroll-1)
		case "down":
			d.scroll++
		}
		return nil
	}
	if k == "enter" && d.choose != nil {
		return d.choose(d.idx)
	}
	idx := &d.idx
	limit := len(d.lines) - 1
	if d.kind == "details" {
		idx = &d.scroll
		limit = 1000000
	}
	switch k {
	case "up", "shift+tab":
		*idx = max(0, *idx-1)
	case "down", "tab":
		*idx = min(limit, *idx+1)
	case "home":
		*idx = 0
	case "end":
		*idx = limit
	case "pgdown":
		*idx = min(limit, *idx+8)
	case "pgup":
		*idx = max(0, *idx-8)
	}
	return nil
}
func hintLines(hint string, w int) []string {
	var out []string
	sep := "   "
	if strings.Contains(hint, " · ") {
		sep = " · "
	}
	for _, part := range strings.Split(Safe(hint), sep) {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if i := len(out) - 1; i >= 0 && width(out[i]+sep+part) <= w {
			out[i] += sep + part
		} else {
			out = append(out, wrapped([]string{part}, w)...)
		}
	}
	return out
}

func wrapped(lines []string, w int) []string {
	var out []string
	for _, s := range lines {
		for _, part := range strings.Split(s, "\n") {
			out = append(out, strings.Split(ansi.Hardwrap(Safe(part), w, true), "\n")...)
		}
	}
	return out
}
func errorLines(message string, w, limit int) []string {
	if message == "" {
		return nil
	}
	lines := wrapped([]string{"× " + message}, w)
	limit = max(1, limit)
	if len(lines) > limit {
		lines = lines[:limit]
		lines[limit-1] = "… " + i18n.T("F3 Full error")
	}
	return lines
}

func (v *canvas) drawDialog() {
	d := v.modal
	if d.actionInput != nil {
		v.drawActionInput(d)
		return
	}
	if d.editor != nil {
		v.drawEditor()
		return
	}
	w := min(72, v.w)
	n := w - 4
	var body, footer []string
	focus, active := -1, -1
	buttonX, buttonWidth := 0, 0
	var fields []int
	hints := hintLines(d.hint, n)
	footer = append(footer, hints...)
	meta := d.meta
	emphasis := d.emphasis
	switch d.kind {
	case "form":
		for i, p := range d.fields {
			if !d.visible(i) {
				continue
			}
			if len(p.options) > 0 {
				value := "⚠ " + Safe(p.input.Value())
				for _, opt := range p.options {
					if opt.id == p.input.Value() {
						value = opt.caption
						break
					}
				}
				if p.multiple {
					value = Safe(p.input.Value())
				}
				if i == d.idx {
					focus = len(body)
				}
				body = append(body, mark(i == d.idx)+p.label+": "+value+" ▾")
			} else if i == d.idx {
				focus = len(body)
				body = append(body, "▶ "+p.label)
				for _, s := range strings.Split(ansi.Strip(p.input.View()), "\n") {
					body = append(body, "  "+s)
				}
			} else {
				body = append(body, "  "+p.label+": "+Safe(p.input.Value()))
			}
			for len(fields) < len(body) {
				fields = append(fields, i)
			}
		}
		action := i18n.T("Save")
		if d.review {
			action = i18n.T("Review")
		}
		save := mark(d.idx == len(d.fields)) + "[Ctrl+S] " + action
		cancel := mark(d.idx == len(d.fields)+1) + i18n.T("[Esc] Cancel   Tab / Shift+Tab")
		footer = append(footer, save+"   "+cancel)
		if d.idx == len(d.fields) {
			buttonWidth = width(save)
		} else if d.idx == len(d.fields)+1 {
			label, _, _ := strings.Cut(cancel, "   ")
			buttonX, buttonWidth = width(save)+3, width(label)
		}
	case "menu":
		for i, s := range d.lines {
			body = append(body, mark(i == d.idx)+s)
		}
		focus = d.idx
		if d.describe != nil {
			a := wrapped([]string{d.describe(d.idx)}, n)
			footer = append(footer, a[:min(len(a), 8)]...)
		}
		footer = append(footer, i18n.T("↑↓ Select · Enter Open · Esc Back"))
	default:
		meta = make(map[int]int)
		emphasis = make(map[int]int)
		for i, s := range d.lines {
			parts := wrapped([]string{s}, n)
			left, bold := d.meta[i], d.emphasis[i]
			for _, part := range parts {
				if left > 0 || bold > 0 {
					w := width(part)
					meta[len(body)] = min(left, w)
					emphasis[len(body)] = min(bold, w)
					left, bold = max(0, left-w), max(0, bold-w)
				}
				body = append(body, part)
			}
		}
		if d.kind == "confirm" || d.kind == "init" {
			back := mark(d.idx == 0) + i18n.T("Back")
			confirm := mark(d.idx == 1) + i18n.T("Confirm")
			footer = append(footer, back+"      "+confirm+"    Tab · Enter · Esc")
			buttonWidth = width(back)
			if d.idx == 1 {
				buttonX, buttonWidth = width(back)+6, width(confirm)
			}
		} else {
			footer = append(footer, i18n.T("↑↓ Scroll · Esc Back"))
		}
	}
	controls := len(footer) - 1
	if d.wait {
		footer = append(footer, v.loader()+" "+i18n.T("Working…"))
	}
	errLines := errorLines(d.err, n, v.H-14-len(footer))
	footer = append(footer, errLines...)
	size := max(1, v.H-10-len(footer))
	if focus >= 0 {
		d.scroll = max(0, min(focus, max(d.scroll, focus-size+5)))
	}
	d.scroll = max(0, min(d.scroll, len(body)-size))
	lines := append([]string{}, body[d.scroll:min(len(body), d.scroll+size)]...)
	if focus >= d.scroll {
		active = focus - d.scroll
	}
	lines = append(lines, dash(n))
	lines = append(lines, footer...)
	x, y := (v.w-w)/2, 4+max(0, (v.H-8-len(lines)-2)/2)
	v.mouseBounds(x+4, y-1, n, len(lines)+1)
	for j := y; j <= y+len(lines)+1; j++ {
		v.put(j, x-2, spaces(w+4))
		v.styles[j-1] = nil
		v.paint(j, x, w, text, background, false)
	}
	v.frame(x, y, w, d.title, lines, accent)
	controlY := y + len(lines) - len(footer) + 1 + controls
	if buttonWidth > 0 {
		v.focus(controlY, x+2+buttonX, min(buttonWidth, n-buttonX))
	}
	for i, line := range footer {
		if i < len(hints) || i == controls {
			v.hotkeys(y+len(lines)-len(footer)+1+i, x+2, line)
		}
	}
	for i := range errLines {
		v.paint(y+len(lines)-len(errLines)+1+i, x+2, n, failure, background, true)
	}
	if d.palette != nil && d.palette.prefix != "" {
		v.paint(y, x+3, 3, special, 0, true)
	}
	for i, line := range hints {
		for _, label := range strings.Split(strings.ReplaceAll(line, "   ", " · "), " · ") {
			hot, _, ok := strings.Cut(label, " ")
			k := strings.ToLower(hot)
			if k == "del" {
				k = "delete"
			}
			if ok && d.actions[k] != nil {
				v.action(y+len(lines)-len(footer)+1+i, label, k)
			}
		}
	}
	if active >= 0 && active < size {
		v.focus(y+1+active, x+2, n)
		if d.kind == "form" && d.idx < len(d.fields) && len(d.fields[d.idx].options) == 0 {
			v.editorBounds(x+6, y+1+active, d.fields[d.idx].input.Width(), min(size-active-1, d.fields[d.idx].input.Height()))
			v.cursor = d.fields[d.idx].input.Cursor()
			if v.cursor != nil {
				v.cursor.X += x + 6
				v.cursor.Y += y + 1 + active
				v.cursor.Color = nil
			}
		}
	}
	for j := 0; j < min(len(body)-d.scroll, size); j++ {
		i := d.scroll + j
		if d.kind == "menu" && (strings.HasPrefix(d.lines[i], mark(true)) || strings.HasPrefix(d.lines[i], "[✓] ")) {
			v.paint(y+1+j, x+4, min(n-2, width(d.lines[i])), black, highlight, true)
		}
		if size := emphasis[i]; size > 0 {
			left := x + 2
			if d.kind == "menu" {
				left += 2
			}
			v.paint(y+1+j, left, min(size, x+2+n-left), black, highlight, true)
		}
		if size := meta[i]; size > 0 {
			left := x + 2
			if d.kind == "menu" {
				left += 2
				v.paint(y+1+j, left, n-2, text, 0, false)
			}
			v.paint(y+1+j, left, size, metadata, 0, false)
		}
		if d.kind == "details" && d.title == i18n.T("Help") && i > 0 {
			v.hotkeys(y+1+j, x+2, body[i])
		}
		if d.palette != nil && strings.HasPrefix(strings.TrimPrefix(body[i], mark(i == d.idx)), "^") {
			v.paint(y+1+j, x+4, 3, special, 0, true)
		}
		if d.kind == "form" {
			v.click(x, y+j+1, w, 1, "field", fields[i], 0)
		} else if d.kind == "menu" {
			v.click(x, y+j+1, w, 1, "option", i, 0)
		}
	}
	if d.kind == "confirm" || d.kind == "init" {
		split := 10 + width(i18n.T("Back"))
		v.click(x, controlY, split, 1, "back", 0, 0)
		v.click(x+split, controlY, width(i18n.T("Confirm"))+2, 1, "forward", 1, 0)
	}
	if d.kind == "form" {
		v.click(x, controlY, 22, 1, "ctrl+s", 0, 0)
		v.click(x+22, controlY, 19, 1, "esc", 0, 0)
	}
	// Only the modal layer consumes pointer events.
	v.put(v.H-1, 0, fit(map[string]string{"form": i18n.T("Tab Fields   Ctrl+S Review / save   Esc Cancel"), "menu": i18n.T("↑↓ Select   Enter Open   Esc Back"), "details": i18n.T("↑↓ Scroll   Esc Back"), "init": i18n.T("Tab Select   Enter Accept   Esc Quit"), "confirm": i18n.T("Tab Select   Enter Accept   Esc Back")}[d.kind], v.w))
	v.styles[v.H-2] = nil
	for _, s := range strings.Split(v.lines[v.H-2], "   ") {
		key, _, _ := strings.Cut(s, " ")
		switch key {
		case "Esc", "Tab", "Ctrl+S":
			v.action(v.H-1, s, strings.ToLower(key))
		case "Enter":
			if d.kind == "menu" {
				v.action(v.H-1, s, "enter")
			}
		}
	}
}
func (m *Model) filterDialog(tasks bool) {
	keys := []string{"", "warnings", "idea", "research", "active", "maintenance", "paused", "archived"}
	current := m.filter
	if tasks {
		keys = []string{"", "all", "idea", "todo", "doing", "review", "done", "archived"}
		current = m.taskFilter
		if m.board {
			keys = keys[1 : len(keys)-1]
			current = m.boardFilter
		}
	}
	var lines []string
	for _, k := range keys {
		lines = append(lines, label(k))
	}
	if !tasks {
		lines = slices.Insert(lines, len(keys)-1, i18n.T("Stack and text filters"))
	}
	if tasks && !m.board {
		lines[0] = i18n.T("Open")
	}
	m.menu(i18n.T("Filter"), lines, func(i int) tea.Cmd {
		if !tasks && i == len(keys)-1 {
			m.guided()
			return nil
		}
		if !tasks && i == len(keys) {
			i--
		}
		if !tasks {
			if err := validateStage(m.query, keys[i]); err != nil {
				return m.bad(err)
			}
		}
		m.remember()
		if tasks && m.board {
			m.boardFilter = keys[i]
			if i > 0 {
				m.column = i - 1
			}
		} else if tasks {
			m.taskFilter = keys[i]
		} else {
			m.filter = keys[i]
		}
		m.modal = nil
		m.restore()
		return nil
	})
	m.modal.idx = max(0, slices.Index(keys, current))
	if !tasks && current == "archived" {
		m.modal.idx++
	}
}
func (m *Model) attention() {
	m.warningList(false)
}

func (m *Model) warningList(hidden bool) {
	a := reasons(m.C)
	title, hint := i18n.T("[!] Attention"), i18n.T("H Hidden")
	if hidden {
		title, hint = i18n.T("Hidden warnings"), i18n.T("H Active")
		a = slices.Clone(m.C.HiddenWorkspaceReasons)
		for _, p := range m.C.Projects {
			if p.Stage != "archived" {
				a = append(a, p.HiddenReasons...)
			}
		}
	}
	var lines []string
	for _, r := range a {
		title := i18n.T("Workspace tasks")
		if p := m.C.Find(r.Project); p != nil {
			title = p.Title
		} else if r.Project != "" {
			title = r.Project
		}
		lines = append(lines, title+" · "+r.Short)
	}
	m.menu(title, lines, func(i int) tea.Cmd { m.modal = nil; m.jump(a[i]); return nil })
	d := m.modal
	d.hint = hint
	d.actions = map[string]func() tea.Cmd{"h": func() tea.Cmd { m.warningList(!hidden); return nil }}
	if len(a) == 0 {
		return
	}
	if hidden {
		d.hint += " · " + i18n.T("R Restore")
		d.actions["r"] = func() tea.Cmd { return m.setHidden(a[d.idx], false) }
	} else {
		d.hint += " · " + i18n.T("Del Hide / delete failed run")
		d.actions["delete"] = func() tea.Cmd {
			r := a[d.idx]
			id, ok := r.Facts["run_id"].(string)
			if !ok || r.Revision == "" {
				return m.setHidden(r, true)
			}
			m.confirm(i18n.T("Delete failed run?"), r.Message+"\n"+id+"\n"+i18n.T("This permanently deletes this run and its journal. Resume will be unavailable."), func() tea.Cmd {
				return m.write(func() error { return m.app.Commands.DeleteFailure(r.Project, id, r.Revision) })
			})
			return nil
		}
	}
	m.modal.describe = func(i int) string {
		r := a[i]
		if r.Code == "WORKTREE_DIRTY" {
			if p := m.C.Find(r.Project); p != nil {
				if repo := p.Repo(r.Repo); repo != nil && len(repo.UnstagedPaths) > 0 {
					return strings.Join(append([]string{r.Message, i18n.T("Enter · All files in repository details")}, unstagedLines(*repo)...), "\n")
				}
			}
		}
		return f(i18n.T("%s\n%s · Checked %s\n%v"), r.Message, r.Action, m.C.Checked.In(m.now.Location()).Format(time.RFC3339), r.Facts)
	}
}
func (m *Model) setHidden(r Reason, hidden bool) tea.Cmd {
	w := m.C.Warnings
	w.Hidden = slices.Clone(w.Hidden)
	key := r.WarningKey()
	if hidden {
		w.Hidden = append(w.Hidden, key)
	} else {
		w.Hidden = slices.DeleteFunc(w.Hidden, func(v string) bool { return v == key })
	}
	return m.write(func() error { return m.app.Save(&w) })
}
func (m *Model) objects(p *Project, b int) {
	var lines, ids []string
	title := i18n.T("Resources")
	if b == 1 {
		title = i18n.T("Repositories")
		for _, r := range p.Active() {
			lines = append(lines, r.Title+" · "+r.ID+" · "+repoStatus(r))
			ids = append(ids, r.ID)
		}
	} else {
		for _, d := range p.Docs() {
			lines = append(lines, d.Title+" · "+d.ID+" · "+d.Type+" "+d.Problem)
			ids = append(ids, d.ID)
		}
	}
	m.menu(title, lines, func(i int) tea.Cmd { m.object(p, b, ids[i], false); return nil })
}
