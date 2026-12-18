package tui

import (
	tea "charm.land/bubbletea/v2"
	lip "charm.land/lipgloss/v2"
	"context"
	"example.com/projecthub/internal/application"
	. "example.com/projecthub/internal/domain"
	"fmt"
	"github.com/charmbracelet/x/ansi"
	"os"
	"slices"
	"strings"
	"time"
)

type position struct {
	page, project, filter, query, taskFilter, selected string
	row, block, source, top                            int
	list                                               bool
}
type hit struct {
	x, y, w, h int
	key        string
	row, block int
}
type Model struct {
	position
	stack              []position
	C                  Catalog
	W, H, theme        int
	now                time.Time
	hits               []hit
	notice             string
	busy               bool
	modal              *dialog
	app                application.App
	ctx                context.Context
	generation, serial int
	demo, queued       bool
	deferred           *snapshot
}

var labels = map[string]string{"active": "В разработке", "working": "В работе", "research": "Исследование", "paused": "Приостановлен", "maintenance": "Поддержка", "archived": "Архив", "todo": "В плане", "doing": "В работе", "review": "Проверка", "done": "Готово", "idea": "Идея", "high": "Высокий", "normal": "Обычный", "low": "Низкий", "": "Все проекты", "warnings": "Внимание", "all": "Все"}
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
	var ps []*Project
	for _, p := range m.C.Projects {
		if m.filter != "archived" && p.Stage == "archived" || m.filter == "warnings" && len(p.Reasons) == 0 || m.filter != "" && m.filter != "warnings" && m.filter != p.Stage {
			continue
		}
		if strings.Contains(strings.ToLower(strings.Join([]string{p.ID, p.Title, p.Next, strings.Join(p.Tags, " ")}, " ")), strings.ToLower(m.query)) {
			ps = append(ps, p)
		}
	}
	return ps
}
func (m *Model) cols() int {
	if m.list || m.W < 90 {
		return 1
	}
	if m.W < 120 {
		return 2
	}
	return 3
}
func (m *Model) capacity() int {
	if m.cols() == 1 {
		return max(1, m.H-18)
	}
	return max(1, (m.H-12)/12) * m.cols()
}
func (m *Model) age(t time.Time, clock bool) string {
	if t.IsZero() {
		return "—"
	}
	t = t.In(m.now.Location())
	d := int(time.Date(m.now.Year(), m.now.Month(), m.now.Day(), 0, 0, 0, 0, time.UTC).Sub(time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)).Hours() / 24)
	if d == 1 {
		return "вчера"
	}
	if clock {
		if d == 0 {
			return t.Format("15:04")
		}
		return f("%d %s", t.Day(), strings.Fields("янв фев мар апр май июн июл авг сен окт ноя дек")[t.Month()-1])
	}
	if d > 1 {
		return Number(d, "день", "дня", "дней")
	}
	a := m.now.Sub(t)
	if a >= time.Hour {
		return f("%d ч", int(a.Hours()))
	}
	return f("%d мин", max(0, int(a.Minutes())))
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
	selection
	onAccent
)

type Theme [11]string

var themes = []Theme{
	{"151923", "CBD4E4", "7F8DA5", "455169", "78DEBB", "85B9FB", "C3A6FF", "EAC37C", "FA8B87", "263E43", "131B24"},
	{"EDF0F3", "303E53", "657186", "A0AEC0", "007763", "275DA5", "7240AA", "94610B", "AD3035", "CBE5E1", "FFFFFF"}}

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
		v.paint(y, width(l), width(label), accent, 0, true)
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
		v.paint(y, 0, v.w, text, selection, false)
		v.paint(y, 0, 1, accent, 0, true)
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
	m.hits = nil
	if m.W < 80 || m.H < 24 {
		v := tea.NewView("Нужен терминал 80×24")
		v.AltScreen = true
		return v
	}
	v := &canvas{Model: m, w: m.W - 4, lines: make([]string, m.H), styles: make([][]span, m.H)}
	count := 0
	for _, p := range m.C.Projects {
		if p.Stage != "archived" && len(p.Reasons) > 0 {
			count++
		}
	}
	name := m.C.Title
	p := m.C.Find(m.project)
	if p == nil {
		v.catalog()
	} else {
		name = p.Title
		v.tabs()
		switch m.page {
		case "2":
			v.releases(p)
		case "3":
			v.tasks(p)
		case "7":
			v.history(p)
		default:
			v.overview(p)
		}
	}
	v.put(2, 0, pair(" PH  ProjectHub / "+name, f("● local   %s    [!] %d", m.now.Format("15:04"), count), v.w))
	v.paint(2, 0, 4, onAccent, accent, true)
	v.paint(2, 5, 10, text, 0, true)
	v.action(2, "[!]", "!")
	if m.notice != "" {
		v.status = m.notice
	} else if m.busy {
		v.status = "Проверяется…"
	}
	v.put(m.H-3, 0, v.status)
	v.paint(m.H-3, 0, v.w, text, selection, false)
	v.put(m.H-2, 0, dash(v.w))
	v.paint(m.H-2, 0, v.w, border, 0, false)
	if width(v.help) > v.w {
		parts := strings.Split(v.help, "    ")
		for len(parts) > 2 && width(strings.Join(parts, "   ")) > v.w {
			parts = append(parts[:len(parts)-2], parts[len(parts)-1])
		}
		v.help = strings.Join(parts, "   ")
	}
	v.put(m.H-1, 0, v.help)
	for _, s := range strings.Split(v.help, "   ") {
		a := strings.Fields(s)
		if len(a) > 0 {
			hot := strings.ToLower(a[0])
			if strings.ContainsAny(hot, "←→↑↓") {
				continue
			}
			v.action(m.H-1, strings.TrimSpace(s), hot)
		}
	}
	if m.modal != nil {
		m.hits = nil
		if m.modal.kind == "search" {
			field := m.modal.fields[0].input
			v.put(6, 0, fit("/ "+ansi.Strip(field.View()), v.w))
			v.cursor = field.Cursor()
			if v.cursor != nil {
				v.cursor.X += 4
				v.cursor.Y = 5
				v.cursor.Color = nil
			}
			v.put(m.H-1, 0, fit("Enter Принять   Esc Отменить", v.w))
		} else {
			v.drawDialog()
		}
	}
	view := tea.NewView(v.render())
	view.Cursor = v.cursor
	view.AltScreen = true
	view.MouseMode = tea.MouseModeCellMotion
	return view
}
func summary(p *Project) string {
	if len(p.Reasons) > 0 {
		return p.Reasons[0].Short
	}
	if len(p.Active()) == 0 {
		return "· Нет репозиториев"
	}
	for _, r := range p.Active() {
		if r.Current() {
			return "✓ Выпуски актуальны"
		}
	}
	return "· Нет предупреждений"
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
func (v *canvas) catalog() {
	ps := v.visible()
	n := len(ps)
	total, repos := 0, 0
	for _, p := range v.C.Projects {
		if (p.Stage == "archived") == (v.filter == "archived") {
			total++
		}
	}
	for _, p := range ps {
		repos += len(p.Active())
	}
	v.put(4, 0, pair(f("ПРОЕКТЫ  %d / %d", n, total), labels[v.filter]+"   ↓ Активность", v.w))
	query := v.query
	if query == "" {
		query = "Поиск по проектам и тегам…"
	}
	buttons := "[F] Фильтр"
	cols := v.cols()
	if v.W >= 90 {
		if cols == 1 {
			buttons += "   [Tab] Сетка"
		} else {
			buttons += "   [Tab] Список"
		}
	}
	v.put(6, 0, pair("/ "+query, buttons, v.w))
	v.action(6, "[F] Фильтр", "f")
	v.action(6, "[Tab]", "tab")
	v.action(6, "/", "/")
	v.put(7, 0, dash(v.w))
	v.paint(7, 0, v.w, border, 0, false)
	v.status = pair(Number(n, "проект", "проекта", "проектов")+" · "+Number(repos, "репозиторий", "репозитория", "репозиториев"), "Проверено "+v.C.Checked.In(v.now.Location()).Format("15:04"), v.w)
	v.help = "←↑↓→ Выбор    Enter Открыть    / Поиск    N Создать    ! Внимание    ? Справка"
	if n == 0 {
		msg := "Совпадений нет · Esc сбросить"
		if total == 0 && v.query == "" {
			msg = "N Создать проект · S Настроить корни"
		}
		if len(v.C.Diagnostics) > 0 {
			msg = v.C.Diagnostics[0]
		}
		v.put(9, 0, msg)
		v.help = "N Создать   S Настройки   R Обновить   ? Справка"
		return
	}
	row := min(v.row, n-1)
	size := v.capacity()
	start := max(0, max(min(v.top, row/cols*cols), (row/cols-size/cols+1)*cols))
	if cols == 1 {
		v.help = "↑↓ Выбор   Enter Открыть   / Поиск   N Создать   ! Внимание   ? Справка"
		v.put(8, 0, "  Проект                 Изменён   Задач    Состояние")
		for i := start; i < min(start+size, n); i++ {
			p := ps[i]
			s := summary(p)
			y := 9 + i - start
			v.table(y, fit(v.displayName(p), 23)+fit(v.age(p.Activity, false), 10)+fit(fmt.Sprint(len(p.Filter(""))), 9)+s, i)
			v.paint(y, 44, width(s), signal(s), 0, false)
		}
		p := ps[row]
		v.frame(0, v.H-8, v.w, "Следующий шаг · "+p.Title, []string{p.Next, labels[p.Stage] + f(" · %d repo · %d док.", len(p.Active()), len(p.Docs()))}, border)
		return
	}
	space := v.w - (cols-1)*2
	for i := start; i < min(n, start+size); i++ {
		col := (i - start) % cols
		w := space / cols
		x := col*(w+2) + min(col, space%cols)
		if col < space%cols {
			w++
		}
		v.card(ps[i], x, 9+12*((i-start)/cols), w, i)
	}
}
func (v *canvas) card(p *Project, x, y, w, i int) {
	color := border
	title := f("%02d", i+1)
	if i == v.row {
		title = "▶ " + title
		color = accent
	}
	n := w - 4
	lines := make([]string, 9)
	lines[0] = pair(v.displayName(p), v.age(p.Activity, false), n)
	lines[1] = labels[p.Stage]
	copy(lines[3:5], strings.Split(ansi.Hardwrap(Safe(p.Next), n, true), "\n"))
	lines[6] = Number(len(p.Filter("")), "задача", "задачи", "задач") + f(" · %d repo · %d док.", len(p.Active()), len(p.Docs()))
	lines[8] = summary(p)
	if len(p.Reasons) > 1 {
		lines[7] = lines[8]
		lines[8] = p.Reasons[1].Short
	}
	v.frame(x, y, w, title, lines, color)
	v.paint(y+1, x+2, n, text, 0, true)
	v.paint(y+2, x+2, n, muted, 0, false)
	v.paint(y+7, x+2, n, info, 0, false)
	for _, j := range []int{7, 8} {
		v.paint(y+j+1, x+2, n, signal(lines[j]), 0, false)
	}
	v.click(x, y, w, 11, "open", i, -1)
}

var pages = []string{"1 Обзор", "2 Релизы", "3 Задачи", "7 История"}

func (v *canvas) tabs() {
	x := 0
	for _, s := range pages {
		k := s[:1]
		if v.page == k {
			s = "▸ " + s
			v.paint(4, x, width(s), accent, selection, true)
		} else {
			v.paint(4, x, width(s), muted, 0, false)
		}
		v.put(4, x, s)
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

var sources = []string{"Все", "Git", "Релизы", "Задачи"}
var sourceName = map[string]string{"GIT": "Git", "TASK": "Задача", "RELEASE": "Релиз"}

func feed(p *Project, filter int) []item {
	var a []item
	if filter == 0 || filter == 1 {
		for _, r := range p.Active() {
			for _, c := range r.Log {
				a = append(a, item{c.At, "GIT", r.Title, c.Title, r.ID, c.SHA, r.Local()})
			}
		}
	}
	if filter == 0 || filter == 2 {
		for _, e := range p.Events {
			obj := e.Repo
			if r := p.Repo(e.Repo); r != nil {
				obj = r.Title
			}
			msg := "Выпущена версия " + e.Version
			at := e.Released
			if e.Kind == "release_void" {
				msg = "Отмена: " + e.Reason
				obj = e.ReleaseID
				at = e.Recorded
			}
			a = append(a, item{at, "RELEASE", obj, msg, e.ID, e.Version, e.Target})
		}
	}
	if filter == 0 || filter == 3 {
		for _, t := range p.Tasks {
			if !t.Created.IsZero() {
				a = append(a, item{t.Created, "TASK", strings.ToUpper(t.ID), "Создана задача", t.ID, t.Title, t.Status})
			}
			if t.Updated.After(t.Created) {
				a = append(a, item{t.Updated, "TASK", strings.ToUpper(t.ID), "Обновлена задача", t.ID, t.Title, t.Status})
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
