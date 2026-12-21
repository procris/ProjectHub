package tui

import (
	tea "charm.land/bubbletea/v2"
	lip "charm.land/lipgloss/v2"
	"context"
	"fmt"
	"github.com/charmbracelet/x/ansi"
	"github.com/procris/ProjectHub/internal/application"
	. "github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/i18n"
	"github.com/procris/ProjectHub/internal/portfolio"
	"github.com/procris/ProjectHub/internal/storage/markdown"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"
)

type position struct {
	incoming                                           bool
	linkFilter                                         string
	draft                                              *application.Draft
	agentRow                                           int
	board                                              bool
	column                                             int
	boardFilter                                        string
	page, project, filter, query, taskFilter, selected string
	source                                             historySource
	releaseView, environment                           string
	row, block, top                                    int
}
type hit struct {
	x, y, w, h int
	key        string
	row, block int
}
type Model struct {
	selectionUI
	mouseUI
	chord     bool
	blockRows map[int]string
	clipboard func(string) error
	portfolioUI
	commandUI
	agent       application.Agent
	cancelRun   context.CancelFunc
	completed   *AgentRun
	destination markdown.Destination
	notified    map[string]bool
	boards      map[string]bool
	focusTask   string
	position
	stack                 []position
	C                     Catalog
	W, H, theme           int
	now                   time.Time
	hits                  []hit
	notice                string
	busy                  bool
	animate, framePending bool
	loaderFrame, prompts  int
	cancelScan            context.CancelFunc
	modal                 *dialog
	app                   application.App
	ctx                   context.Context
	generation, serial    int
	timerID               int
	queued                bool
	deferred              *snapshot
}

var labels = map[string]string{"active": "In development", "research": "Research", "paused": "Paused", "maintenance": "Maintenance", "archived": "Archived", "todo": "Planned", "doing": "In progress", "review": "In review", "done": "Done", "idea": "Idea", "high": "High", "normal": "Normal", "low": "Low", "": "All projects", "warnings": "Attention", "all": "All"}

func label(key string) string { return i18n.T(labels[key]) }

var width = ansi.StringWidth
var f = fmt.Sprintf

func spaces(n int) string { return strings.Repeat(" ", max(n, 0)) }
func dash(n int) string   { return strings.Repeat("─", max(n, 0)) }
func fit(s string, n int) string {
	s = ansi.Truncate(Safe(s), max(0, n), "…")
	return s + spaces(n-width(s))
}
func pair(a, b string, n int) string {
	b = ansi.Truncate(Safe(b), n-1, "…")
	return fit(a, n-width(b)) + b
}
func mark(ok bool) string {
	if ok {
		return "▶ "
	}
	return "  "
}
func window(index, n, size int) int { return max(0, min(index-size+1, n-size)) }
func (m *Model) visible() []*Project {
	return m.matches()
}
func (m *Model) capacity() int {
	return max(1, m.H-18)
}
func (m *Model) age(t time.Time, clock bool) string {
	if t.IsZero() {
		return "—"
	}
	t = t.In(m.now.Location())
	d := int(time.Date(m.now.Year(), m.now.Month(), m.now.Day(), 0, 0, 0, 0, time.UTC).Sub(time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)).Hours() / 24)
	if d == 1 {
		return i18n.T("yesterday")
	}
	if clock {
		if d == 0 {
			return t.Format("15:04")
		}
		return f("%d %s", t.Day(), i18n.Month(t.Month(), true))
	}
	if d > 1 {
		return i18n.Count(d, "day", "days")
	}
	a := m.now.Sub(t)
	if a >= time.Hour {
		return f(i18n.T("%d h"), int(a.Hours()))
	}
	return f(i18n.T("%d min"), max(0, int(a.Minutes())))
}

type role int

const (
	background role = iota
	text
	muted
	border
	accent
	info
	special
	warning
	failure
	statusBar
	onAccent
	black
	metadata
	highlight
	selection
)

type Theme [14]string

var themes = []Theme{
	{"151923", "CBD4E4", "7F8DA5", "455169", "78DEBB", "85B9FB", "C3A6FF", "EAC37C", "FA8B87", "263E43", "131B24", "000000", "79818D", "CBD4E4"},
	{"EDF0F3", "303E53", "657186", "A0AEC0", "007763", "275DA5", "7240AA", "94610B", "AD3035", "CBE5E1", "FFFFFF", "000000", "606875", "A0AEC0"}}

type span struct {
	start, end int
	fg, bg     role
	bold       bool
}
type canvas struct {
	cursor *tea.Cursor
	*Model
	w            int
	lines        []string
	styles       [][]span
	status, help string
	footerRow    int
}

func (v *canvas) put(y, x int, s string) {
	if y < 1 || y > v.H || x >= v.w {
		return
	}
	line := v.lines[y-1]
	s = ansi.Truncate(Safe(s), v.w-x, "…")
	left := ansi.Truncate(line, x, "")
	v.lines[y-1] = left + spaces(x-width(left)) + s + ansi.TruncateLeft(line, x+width(s), "")
}
func (v *canvas) paint(y, x, n int, fg, bg role, bold bool) {
	if y > 0 && y <= v.H {
		v.styles[y-1] = append(v.styles[y-1], span{x, x + n, fg, bg, bold})
	}
}
func (v *canvas) focus(y, x, n int) {
	v.paint(y, x, n, onAccent, selection, true)
}
func (v *canvas) click(x, y, w, h int, k string, row, block int) {
	v.hits = append(v.hits, hit{x + 2, y - 1, w, h, k, row, block})
}
func (v *canvas) action(y int, label, key string) {
	if y < 1 || y > v.H {
		return
	}
	l, _, ok := strings.Cut(v.lines[y-1], label)
	if ok {
		v.click(width(l), y, width(label), 1, key, -1, -1)
		v.hotkeys(y, width(l), label)
	}
}

// Only scan UI hints, never editor contents, paths or project data.
var shortcutToken = regexp.MustCompile(`\[(?:[A-Za-z0-9+!?/]+)\]|\^[A-Z][A-Z_]|(?:Ctrl\+|Alt\+|Shift\+)+(?:[A-Za-z0-9]+|[←→↑↓]+)|\b(?:Tab|Enter|Esc|Space|Backspace|Del|Home|End|PgUp|PgDn|F[0-9]+|[A-Za-z0-9])\b|[←→↑↓]+|[!?/:]`)

func (v *canvas) hotkeys(y, x int, hint string) {
	for _, match := range shortcutToken.FindAllStringIndex(hint, -1) {
		v.paint(y, x+width(hint[:match[0]]), width(hint[match[0]:match[1]]), special, 0, true)
	}
}
func (v *canvas) frame(x, y, w int, title string, lines []string, color role) {
	title = ansi.Truncate(Safe(title), w-6, "…")
	v.put(y, x, "┌─ "+title+" "+dash(w-5-width(title))+"┐")
	v.paint(y, x, w, color, 0, true)
	for i, s := range lines {
		j := y + i + 1
		v.put(j, x, "│ "+fit(s, w-4)+" │")
		v.paint(j, x, 1, color, 0, false)
		v.paint(j, x+w-1, 1, color, 0, false)
	}
	y += len(lines) + 1
	v.put(y, x, "└"+dash(w-2)+"┘")
	v.paint(y, x, w, color, 0, false)
}
func (v *canvas) table(y int, s string, i int) {
	v.put(y, 0, mark(i == v.row)+s)
	if i == v.row {
		v.focus(y, 0, v.w)
	}
	v.click(0, y, v.w, 1, "select", i, -1)
}
func (v *canvas) render() string {
	_, no := os.LookupEnv("NO_COLOR")
	plain := no || v.theme == 2 || os.Getenv("TERM") == "dumb"
	pal := themes[v.theme%2]
	out := make([]string, v.H)
	cache := map[span]lip.Style{}
	for i, l := range v.lines {
		l = fit(l, v.w)
		if plain {
			out[i] = "  " + l + "  "
			continue
		}
		cells := make([]span, v.W)
		for j := range cells {
			cells[j].fg = text
		}
		for _, s := range v.styles[i] {
			for j := max(0, s.start); j < min(v.w, s.end); j++ {
				a := &cells[j+2]
				// Status colors, shortcuts and metadata must stay legible on the focused row.
				if a.bg == selection {
					continue
				}
				if s.fg != 0 {
					a.fg = s.fg
				}
				if s.bg != 0 {
					a.bg = s.bg
				}
				a.bold = s.bold
			}
		}
		l = "  " + l + "  "
		for a := 0; a < v.W; {
			b := a + 1
			for b < v.W && cells[b] == cells[a] {
				b++
			}
			s := cells[a]
			if s.bg == selection {
				s.bg = accent
			}
			style, ok := cache[s]
			if !ok {
				style = lip.NewStyle().Foreground(lip.Color("#" + pal[s.fg])).Background(lip.Color("#" + pal[s.bg])).Bold(s.bold)
				cache[s] = style
			}
			out[i] += style.Render(ansi.Cut(l, a, b))
			a = b
		}
	}
	return strings.Join(out, "\n")
}
func (m *Model) View() tea.View {
	m.beginMouseFrame()
	m.hits = nil
	if m.W < 80 || m.H < 24 {
		msg := i18n.T("Requires an 80×24 terminal")
		if m.modal != nil && m.modal.title == i18n.T("Quit ProjectHub?") {
			msg = m.modal.title + " " + mark(m.modal.idx == 0) + i18n.T("Back") + " " + mark(m.modal.idx == 1) + i18n.T("Confirm") + " · Tab / Enter"
		}
		v := tea.NewView(msg)
		v.AltScreen = true
		return v
	}
	v := &canvas{Model: m, w: m.W - 4, lines: make([]string, m.H), styles: make([][]span, m.H)}
	v.footerRow = m.H - 3
	count := len(m.C.WorkspaceReasons)
	for _, p := range m.C.Projects {
		if p.Stage != "archived" && len(p.Reasons) > 0 {
			count++
		}
	}
	name := i18n.WorkspaceTitle(m.C.Title)
	p := m.C.Find(m.project)
	if p == nil {
		v.catalog()
		if !v.selecting {
			v.help += "   " + i18n.T("B Workspace command")
		}
	} else {
		name = p.Title
		v.tabs()
		switch m.page {
		case "2":
			v.releases(p)
		case "3":
			if m.board {
				v.kanban(p)
			} else {
				v.tasks(p)
			}
		case "4":
			v.agentPage(p)
		case "5":
			v.relationships(p)
		case "7":
			v.history(p)
		case "6":
			v.commands(p)
		default:
			v.overview(p)
		}
	}
	state := "● " + i18n.T("local")
	if m.loading() {
		label := i18n.T("Working…")
		switch {
		case m.prompts > 0 || m.cancelRun != nil:
			label = "OpenCode"
		case m.busy:
			label = i18n.T("Scanning…")
		case m.indexing:
			label = i18n.T("Indexing…")
		}
		state = m.loader() + " " + label
	}
	v.put(2, 0, pair(" PH  ProjectHub / "+name, f("%s   %s    [!] %d", state, m.now.Format("15:04"), count), v.w))
	v.paint(2, 0, 4, onAccent, accent, true)
	v.paint(2, 5, 10, text, 0, true)
	v.action(2, "[!]", "!")
	if m.notice != "" {
		v.status = m.notice
	} else if m.busy {
		v.status = i18n.T("Scanning…")
	}
	if m.queryError != "" {
		v.status = m.queryError
	}
	v.put(v.footerRow, 0, v.status)
	v.paint(v.footerRow, 0, v.w, text, statusBar, false)
	if v.footerRow < m.H-2 {
		v.put(m.H-2, 0, dash(v.w))
		v.paint(m.H-2, 0, v.w, border, 0, false)
	}
	for i, line := range hintLines(v.help, v.w) {
		y := m.H - 1 + i
		v.put(y, 0, line)
		for _, s := range strings.Split(line, "   ") {
			a := strings.Fields(s)
			if len(a) > 0 {
				hot := strings.ToLower(a[0])
				if strings.ContainsAny(hot, "←→↑↓") {
					continue
				}
				v.action(y, strings.TrimSpace(s), hot)
			}
		}
	}
	if m.modal != nil {
		v.put(m.H, 0, spaces(v.w))
		v.styles[m.H-1] = nil
		m.hits = nil
		if m.modal.kind == "search" {
			m.mouseBounds(4, 5, m.W-6, 1)
			field := m.modal.fields[0].input
			v.put(6, 0, fit("/ "+ansi.Strip(field.View()), v.w))
			v.focus(6, 0, v.w)
			v.cursor = field.Cursor()
			if v.cursor != nil {
				v.cursor.X += 4
				v.cursor.Y = 5
				v.cursor.Color = nil
			}
			v.put(m.H-1, 0, fit(i18n.T("Enter Apply   Esc Cancel"), v.w))
		} else {
			v.drawDialog()
		}
	}
	v.mouseStatus()
	v.hotkeys(m.H-1, 0, v.lines[m.H-2])
	v.hotkeys(m.H, 0, v.lines[m.H-1])
	view := tea.NewView(m.mouseFrame(v.render()))
	view.Cursor = v.cursor
	view.AltScreen = true
	view.ReportFocus = true
	view.MouseMode = tea.MouseModeCellMotion
	if m.nativeMouse || m.modal != nil && m.modal.manual {
		view.MouseMode = tea.MouseModeNone
	}
	return view
}
func summary(p *Project) string {
	if len(p.Reasons) > 0 {
		return p.Reasons[0].Short
	}
	if len(p.Active()) == 0 {
		return i18n.T("· No repositories")
	}
	for _, r := range p.Active() {
		if r.Current() {
			return i18n.T("✓ Releases up to date")
		}
	}
	return i18n.T("· No warnings")
}
func signal(s string) role {
	if strings.HasPrefix(s, "✓") {
		return accent
	}
	if strings.HasPrefix(s, "·") {
		return muted
	}
	return warning
}
func (v *canvas) displayName(p *Project) string {
	for _, other := range v.C.Projects {
		if other.Title == p.Title && other.ID != p.ID {
			return Short(p.ID) + " · " + p.Title
		}
	}
	return p.Title
}
func (v *canvas) stack(id string) string {
	var names []string
	for _, kind := range []string{"language", "framework"} {
		for _, e := range v.index.Rows[id] {
			if e.Kind == kind && e.Name != "" && !slices.Contains(names, e.Name) {
				names = append(names, e.Name)
			}
		}
	}
	if len(names) == 0 {
		return "—"
	}
	return strings.Join(names, ", ")
}
func (v *canvas) catalog() {
	ps := v.visible()
	filter := v.filter
	if q, e := portfolio.Parse(v.query, filter); e == nil && q.Stage != "" {
		filter = q.Stage
	}
	n := len(ps)
	total, repos := 0, 0
	for _, p := range v.C.Projects {
		if (p.Stage == "archived") == (filter == "archived") {
			total++
		}
	}
	for _, p := range ps {
		repos += len(p.Active())
	}
	v.put(4, 0, pair(f(i18n.T("PROJECTS  %d / %d"), n, total), label(filter)+i18n.T("   ↓ Activity"), v.w))
	query := v.query
	if query == "" {
		query = i18n.T("Search projects and tags…")
	}
	buttons := i18n.T("[I] Inbox") + "   " + i18n.T("[S] Settings") + "   " + i18n.T("[F] Filter")
	buttons = i18n.T("[J] New from projects") + "  " + buttons
	v.put(6, 0, pair("/ "+query, buttons, v.w))
	v.action(6, i18n.T("[J] New from projects"), "j")
	v.action(6, i18n.T("[S] Settings"), "s")
	v.action(6, i18n.T("[I] Inbox"), "i")
	v.action(6, i18n.T("[F] Filter"), "f")
	v.action(6, "/", "/")
	v.put(7, 0, dash(v.w))
	v.paint(7, 0, v.w, border, 0, false)
	v.status = pair(i18n.Count(n, "project", "projects")+" · "+i18n.Count(repos, "repository", "repositories"), i18n.T("Checked ")+v.C.Checked.In(v.now.Location()).Format("15:04"), v.w)
	report := v.report()
	if v.query != "" {
		v.status = f(i18n.T("Matches %d · Unresolved %d"), report.Count, report.Unknown) + " · " + i18n.T("W Why matched?")
	}
	if !report.Coverage.Complete {
		v.status = i18n.T("Partial coverage") + " · " + v.status
	}
	if v.indexing {
		v.status = i18n.T("Indexing…") + " · " + v.status
	}
	if v.queryError != "" {
		v.status = v.queryError
	}
	v.help = i18n.T("←↑↓→ Select    Enter Open    / Search    N Create    ! Attention    ? Help")
	if v.selecting {
		v.selectionBar(ps)
	} else {
		v.put(7, 0, i18n.T("[X] Actions"))
		v.action(7, i18n.T("[X] Actions"), "x")
		workspace := i18n.T("[Shift+W] Workspace tasks")
		actionBar := i18n.T("[Ctrl+E] Type action")
		actionX := width(i18n.T("[X] Actions")) + 2
		if actionX+width(actionBar) < (v.w-width(workspace))/2 {
			v.put(7, actionX, actionBar)
			v.action(7, actionBar, "ctrl+e")
		}
		v.put(7, (v.w-width(workspace))/2, workspace)
		v.action(7, workspace, "shift+w")
		button := i18n.T("[V] Select projects")
		v.put(7, v.w-width(button), button)
		v.action(7, button, "v")
	}
	if n == 0 {
		msg := i18n.T("No matches · Esc to reset")
		if !report.Coverage.Complete || report.Unknown > 0 || v.indexing {
			msg = v.status
		}
		if total == 0 && v.query == "" {
			msg = i18n.T("N Create project · S Configure roots")
		}
		if len(v.C.Diagnostics) > 0 {
			msg = v.C.Diagnostics[0]
		}
		v.put(9, 0, msg)
		if !v.selecting {
			v.help = i18n.T("N Create   S Settings   R Refresh   ? Help")
		}
		return
	}
	row := min(v.row, n-1)
	start, end := v.catalogRange(n)
	offset := 0
	if v.selecting {
		offset = 4
	} else {
		v.help = i18n.T("↑↓ Select   Enter Open   / Search   N Create   ! Attention   ? Help")
	}
	stackWidth := min(34, 19+max(0, v.w-76)/2)
	nameWidth := min(23, 16+(v.w-76)/2)
	cols := func(name, stack, age, tasks, status string) string {
		return spaces(offset) + fit(name, nameWidth-offset-1) + " " + fit(stack, stackWidth-1) + " " + fit(age, 10) + fit(tasks, 8) + status
	}
	v.put(8, 0, "  "+cols(i18n.T("Project"), i18n.T("Stack"), i18n.T("Updated"), i18n.T("Tasks"), i18n.T("Status")))
	v.paint(8, 0, v.w, black, highlight, true)
	for i := start; i < end; i++ {
		p := ps[i]
		stack := v.stack(p.ID)
		s := summary(p)
		if match := matchLine(report, i); match != "" {
			s = strings.TrimPrefix(match, stack+" · ")
		}
		y := 9 + i - start
		v.table(y, cols(v.displayName(p), stack, v.age(p.Activity, false), fmt.Sprint(len(p.Filter(""))), s), i)
		if v.selecting {
			v.projectCheckbox(2, y, i, p.ID)
		} else {
			v.click(2, y, nameWidth, 1, "open", i, -1)
		}
		v.paint(y, 20+nameWidth+stackWidth, width(s), signal(s), 0, false)
	}
	p := ps[row]
	v.frame(0, v.H-8, v.w, i18n.T("Next step · ")+p.Title, []string{p.Next, label(p.Stage) + counts(p) + " " + v.resumeHint(p)}, border)
	startName := 3 + width(i18n.T("Next step · "))
	v.paint(v.H-8, startName, min(width(Safe(p.Title)), v.w-3-startName), black, highlight, true)
}
func counts(p *Project) string {
	return " · " + i18n.Count(len(p.Active()), "repo", "repos") + " · " + i18n.Count(len(p.Docs()), "doc", "docs")
}
func pages() []string {
	return []string{"1 " + i18n.T("Overview"), "2 " + i18n.T("Releases"), "3 " + i18n.T("Tasks"), "4 " + i18n.T("Agent"), "5 " + i18n.T("Relationships"), "6 " + i18n.T("Commands"), "7 " + i18n.T("History")}
}

func (v *canvas) tabs() {
	x := 0
	tabs := pages()
	for _, s := range tabs {
		s = fit(s, min(width(s), (v.w-2-3*(len(tabs)-1))/len(tabs)))
		k := s[:1]
		if v.page == k {
			s = "▸ " + s
			v.focus(4, x, width(s))
		} else {
			v.paint(4, x, width(s), muted, 0, false)
		}
		v.put(4, x, s)
		before, _, _ := strings.Cut(s, k)
		v.paint(4, x+width(before), 1, special, 0, true)
		v.click(x, 4, width(s), 1, k, -1, -1)
		x += width(s) + 3
	}
	v.put(5, 0, dash(v.w))
	v.paint(5, 0, v.w, border, 0, false)
}

type item struct {
	at                                   time.Time
	source, obj, msg, id, detail, branch string
}

func (e item) selectionID() string {
	return e.source + "/" + e.id + "/" + e.at.UTC().Format(time.RFC3339Nano) + "/" + e.detail
}

type historySource string

const (
	historyAll       historySource = ""
	historyGit       historySource = "GIT"
	historyReleases  historySource = "RELEASE"
	historyTasks     historySource = "TASK"
	historyDecisions historySource = "DECISION"
	historyAgents    historySource = "RUN"
	historyCommands  historySource = "COMMAND"
	historyLinks     historySource = "RELATIONSHIP"
)

var historyOrder = []historySource{historyAll, historyGit, historyReleases, historyTasks, historyDecisions, historyAgents, historyCommands, historyLinks}

func sources() []string {
	labels := map[historySource]string{historyAll: i18n.T("All"), historyGit: "Git", historyReleases: i18n.T("Releases"), historyTasks: i18n.T("Tasks"), historyDecisions: i18n.T("Decisions"), historyAgents: i18n.T("Agent runs"), historyCommands: i18n.T("Commands")}
	var names []string
	labels[historyLinks] = i18n.T("Relationships")
	for _, id := range historyOrder {
		names = append(names, labels[id])
	}
	return names
}
func sourceName(s string) string {
	if s == "BATCH" {
		return i18n.T("Batches")
	}
	if s == string(historyLinks) {
		return i18n.T("Relationships")
	}
	return i18n.T(map[string]string{"GIT": "Git", "TASK": "Task", "RELEASE": "Release", "DECISION": "Decision", "RUN": "Agent run", "COMMAND": "Commands"}[s])
}

func feed(p *Project, filter historySource) []item {
	var a []item
	if filter == historyAll || filter == historyLinks {
		for _, r := range p.Uses {
			for _, ev := range r.Facts {
				a = append(a, item{ev.At, string(historyLinks), r.Source + " · " + r.Label(false), i18n.T(ev.Action) + " " + Safe(ev.Rationale), ev.ID, r.ID, ev.Task})
			}
		}
	}
	if filter == historyAll {
		for _, b := range p.Batches {
			for _, it := range b.Items {
				if it.Project == p.ID {
					a = append(a, item{b.Created, "BATCH", b.Action, it.State, b.ID, it.Child, it.Run})
				}
			}
		}
	}
	if filter == historyAll || filter == historyCommands || filter == historyLinks {
		for _, r := range p.Commands {
			if filter == historyLinks && len(r.Transfers) == 0 {
				continue
			}
			a = append(a, item{r.At, "COMMAND", r.Title, r.State, r.ID, r.ID, r.Code})
		}
	}
	if filter == historyAll || filter == historyAgents {
		for _, r := range p.Runs {
			at := r.End
			if at.IsZero() {
				at = r.Start
			}
			title := r.Task
			if t := p.Task(r.Task); t != nil {
				title = t.Title
			}
			a = append(a, item{at, "RUN", title, runStatus(r), r.ID, r.Repo, modeName(r.Mode)})
		}
	}
	if filter == historyAll || filter == historyDecisions {
		for _, d := range p.Decisions {
			a = append(a, item{d.Recorded, "DECISION", d.Title, d.Outcome, d.ID, d.Context, d.Task})
		}
	}
	if filter == historyAll || filter == historyGit {
		for _, r := range p.Active() {
			for _, c := range r.Log {
				a = append(a, item{c.At, "GIT", r.Title, c.Title, r.ID, c.SHA, r.Local()})
			}
		}
	}
	if filter == historyAll || filter == historyReleases {
		for _, v := range p.Campaigns {
			a = append(a, item{v.Plan.Created, "RELEASE", i18n.T("Plan"), v.Summary(), v.Plan.ID, v.Plan.ID, ""})
			for _, o := range v.Events {
				if o.Action != "linked" && o.Action != "confirm" {
					a = append(a, item{o.Received, "RELEASE", o.Key(), o.Action + " " + o.Result, o.ID, v.Plan.ID, o.Item})
				}
			}
		}
		for _, e := range p.Events {
			obj := e.Repo
			if r := p.Repo(e.Repo); r != nil {
				obj = r.Title
			}
			msg := i18n.T("Released version ") + e.Version
			at := e.Released
			if e.Kind == "release_void" {
				msg = i18n.T("Voided: ") + e.Reason
				obj = e.ReleaseID
				at = e.Recorded
			}
			a = append(a, item{at, "RELEASE", obj, msg, e.ID, e.Version, e.Target})
		}
	}
	if filter == historyAll || filter == historyTasks {
		updated := map[string]bool{}
		for _, ev := range p.Changes {
			t := p.Task(ev.Task)
			if t == nil {
				continue
			}
			updated[t.ID] = updated[t.ID] || ev.Recorded.Equal(t.Updated)
			if !ev.PreviousUpdate.IsZero() && !ev.PreviousUpdate.Equal(ev.Recorded) {
				a = append(a, item{ev.PreviousUpdate, "TASK", strings.ToUpper(t.ID), i18n.T("Task updated"), t.ID, t.Title, ev.From})
			}
			a = append(a, item{ev.Recorded, "TASK", t.Title, label(ev.From) + " → " + label(ev.To), t.ID, ev.ID, ev.Actor})
		}
		for _, t := range p.Tasks {
			if !t.Created.IsZero() {
				a = append(a, item{t.Created, "TASK", strings.ToUpper(t.ID), i18n.T("Task created"), t.ID, t.Title, t.Status})
			}
			if t.Updated.After(t.Created) && !updated[t.ID] {
				a = append(a, item{t.Updated, "TASK", strings.ToUpper(t.ID), i18n.T("Task updated"), t.ID, t.Title, t.Status})
			}
		}
	}
	slices.SortStableFunc(a, func(x, y item) int {
		if x.at.Equal(y.at) {
			return strings.Compare(x.id+x.detail, y.id+y.detail)
		}
		return y.at.Compare(x.at)
	})
	return a
}
