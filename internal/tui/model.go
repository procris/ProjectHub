package tui

import (
	tea "charm.land/bubbletea/v2"
	"context"
	"example.com/projecthub/internal/application"
	. "example.com/projecthub/internal/domain"
	"example.com/projecthub/internal/gitcli"
	"example.com/projecthub/internal/platform"
	"slices"
	"strings"
	"time"
)

type snapshot struct {
	gen int
	c   Catalog
}
type tick time.Time
type clearNotice int
type result struct {
	err   error
	after func() tea.Cmd
}

func New(c Catalog) *Model {
	return &Model{C: c, now: c.Checked, ctx: context.Background(), demo: true}
}
func Run(app application.App, demo bool) error {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	m := &Model{ctx: ctx, app: app, now: time.Now()}
	if demo {
		m = New(Demo())
	}
	_, e := tea.NewProgram(m, tea.WithContext(ctx)).Run()
	return e
}
func timer() tea.Cmd { return tea.Tick(time.Minute, func(t time.Time) tea.Msg { return tick(t) }) }
func (m *Model) Init() tea.Cmd {
	if m.demo {
		return nil
	}
	return tea.Batch(m.scan(), timer())
}
func (m *Model) scan() tea.Cmd {
	if m.demo {
		return nil
	}
	if m.busy {
		m.queued = true
		return nil
	}
	m.busy = true
	m.generation++
	g := m.generation
	app, ctx := m.app, m.ctx
	return func() tea.Msg { return snapshot{g, app.Scan(ctx, "")} }
}
func (m *Model) notify(s string) tea.Cmd {
	m.notice = Safe(s)
	m.serial++
	i := m.serial
	return tea.Tick(4*time.Second, func(time.Time) tea.Msg { return clearNotice(i) })
}
func (m *Model) ids() []string {
	var a []string
	p := m.C.Find(m.project)
	if p == nil {
		for _, q := range m.visible() {
			a = append(a, q.ID)
		}
		return a
	}
	switch m.page {
	case "1":
		switch m.block {
		case 0:
			return []string{"warning"}
		case 1:
			for _, r := range p.Active() {
				a = append(a, r.ID)
			}
		case 2:
			for _, r := range p.Docs() {
				a = append(a, r.ID)
			}
		case 3:
			for _, t := range p.Filter("") {
				a = append(a, t.ID)
			}
		case 4:
			for _, e := range feed(p, 0) {
				a = append(a, e.id)
			}
		}
		limit := 3
		if m.block == 4 {
			limit = 4
		}
		more := len(a) > limit || m.block >= 3
		a = a[:min(len(a), limit)]
		if more {
			a = append(a, "more")
		}
	case "2":
		for _, r := range tracked(p) {
			a = append(a, r.ID)
		}
	case "3":
		for _, t := range p.Filter(m.taskFilter) {
			a = append(a, t.ID)
		}
	case "7":
		for _, e := range feed(p, m.source) {
			a = append(a, e.id+e.detail)
		}
	}
	return a
}
func (m *Model) remember() {
	a := m.ids()
	m.selected = ""
	if m.row < len(a) {
		m.selected = a[m.row]
	}
}
func (m *Model) restore() {
	if m.project != "" && m.C.Find(m.project) == nil {
		m.home()
	}
	if p := m.C.Find(m.project); p != nil && m.page == "1" && m.block == 0 && len(p.Reasons) == 0 {
		m.block = 1
	}
	a := m.ids()
	if i := slices.Index(a, m.selected); i >= 0 {
		m.row = i
	}
	m.row = max(0, min(m.row, len(a)-1))
	if m.page == "" {
		n := m.cols()
		m.top = max(0, min(m.row/n*n, max(m.top/n*n, (m.row/n+1)*n-m.capacity())))
	}
}
func (m *Model) home() {
	if len(m.stack) > 0 {
		m.position = m.stack[0]
	}
	m.stack = nil
	m.project = ""
	m.page = ""
	m.block = 0
}
func (m *Model) goPage(p *Project, page string, row int) {
	m.remember()
	m.stack = append(m.stack, m.position)
	m.project = p.ID
	m.page = page
	m.row = max(0, row)
	m.source = 0
	m.taskFilter = ""
	m.block = 0
	m.selected = ""
	m.restore()
}
func reasons(c Catalog) []Reason {
	var a []Reason
	for _, p := range c.Projects {
		if p.Stage != "archived" {
			a = append(a, p.Reasons...)
		}
	}
	return a
}
func reasonKey(r Reason) string {
	return f("%s/%s/%s/%s/%v/%v/%v", r.Code, r.Project, r.Repo, r.Resource, r.Facts["target"], r.Facts["tip"], r.Facts["released"])
}
func (m *Model) accept(s snapshot) tea.Cmd {
	if s.gen != m.generation {
		return nil
	}
	m.busy = false
	if m.queued {
		m.queued = false
		return m.scan()
	}
	if m.modal != nil {
		m.deferred = &s
		return nil
	}
	m.remember()
	old := m.C
	m.C = s.c
	m.now = time.Now()
	for _, p := range m.C.Projects {
		if before := old.Find(p.ID); before != nil {
			for i := range p.Repos {
				r := &p.Repos[i]
				if prev := before.Repo(r.ID); r.Problem != "" && prev != nil && prev.Tip != "" && prev.Ref == r.Ref && prev.Path == r.Path {
					r.Problem += " · устарело: " + Short(prev.Tip)
				}
			}
		}
	}
	m.restore()
	if m.C.Missing {
		m.confirm("Создать каталог?", m.app.Home, func() tea.Cmd { return m.write(m.app.Init) })
		m.modal.kind = "init"
		return nil
	}
	if len(m.C.Diagnostics) > 0 {
		return m.notify("S Диагностика · " + m.C.Diagnostics[0])
	}
	if old.Checked.IsZero() {
		return m.notify(f("Проверено проектов: %d · причин: %d", len(m.C.Projects), len(reasons(m.C))))
	}
	seen := map[string]bool{}
	for _, r := range reasons(old) {
		seen[reasonKey(r)] = true
	}
	for _, r := range reasons(m.C) {
		if !seen[reasonKey(r)] {
			return m.notify(r.Message)
		}
	}
	return nil
}
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd
	switch k := msg.(type) {
	case tea.WindowSizeMsg:
		m.W, m.H = k.Width, k.Height
		m.remember()
		m.restore()
	case snapshot:
		cmd = m.accept(k)
	case tick:
		m.now = time.Time(k)
		cmd = timer()
		if !m.busy {
			cmd = tea.Batch(cmd, m.scan())
		}
	case clearNotice:
		if int(k) == m.serial {
			m.notice = ""
		}
	case result:
		if m.modal != nil {
			m.modal.wait = false
		}
		if k.err != nil {
			if m.modal != nil {
				if m.modal.kind == "confirm" && m.modal.prev != nil {
					m.modal = m.modal.prev
				}
				m.modal.err = Safe(k.err.Error())
			} else {
				cmd = m.notify(k.err.Error())
			}
		} else if k.after != nil {
			cmd = k.after()
		}
	case tea.MouseWheelMsg:
		dir := "down"
		if k.Button == tea.MouseWheelUp {
			dir = "up"
		}
		cmd = m.input(dir, nil)
	case tea.MouseClickMsg:
		if k.Button == tea.MouseLeft {
			cmd = m.mouse(k.X, k.Y)
		}
	case tea.PasteMsg:
		if m.modal != nil {
			cmd = m.input("", k)
		}
	case tea.KeyPressMsg:
		name := strings.ToLower(k.String())
		if k.Text != "" {
			name = strings.ToLower(k.Text)
		}
		cmd = m.input(name, k)
	}
	if m.modal == nil && m.deferred != nil {
		s := *m.deferred
		m.deferred = nil
		cmd = tea.Batch(cmd, m.accept(s))
	}
	return m, cmd
}
func (m *Model) mouse(x, y int) tea.Cmd {
	if m.modal != nil && m.modal.wait {
		return nil
	}
	for i := len(m.hits) - 1; i >= 0; i-- {
		h := m.hits[i]
		if x < h.x || x >= h.x+h.w || y < h.y || y >= h.y+h.h {
			continue
		}
		if m.modal != nil {
			if h.key == "back" || h.key == "forward" {
				m.modal.idx = h.row
				return nil
			}
			if h.key == "field" {
				m.modal.focus(h.row)
				return nil
			}
			if h.key == "option" {
				m.modal.idx = h.row
				return nil
			}
			return m.input(h.key, nil)
		}
		switch h.key {
		case "select":
			m.row = h.row
			return nil
		case "open":
			m.row = h.row
			return m.input("enter", nil)
		case "banner":
			m.block = 0
			m.row = 0
			return m.input("enter", nil)
		case "block":
			m.block = h.block
			m.row = h.row
			if h.row == 4 {
				m.row = max(0, len(m.ids())-1)
			}
			return m.input("enter", nil)
		case "source":
			m.source = h.row
			m.row = 0
			return nil
		}
		return m.input(h.key, nil)
	}
	return nil
}
func (m *Model) input(k string, msg tea.Msg) tea.Cmd {
	if m.modal != nil {
		return m.dialogKey(k, msg)
	}
	if m.W < 80 || m.H < 24 {
		if k == "q" {
			return tea.Quit
		}
		return nil
	}
	m.notice = ""
	p := m.C.Find(m.project)
	switch k {
	case "t":
		m.theme = (m.theme + 1) % 3
		return nil
	case "ctrl+r":
		return m.scan()
	case "?":
		m.helpDialog()
		return nil
	case "!":
		m.attention()
		return nil
	case "esc":
		if n := len(m.stack); n > 0 {
			m.position = m.stack[n-1]
			m.stack = m.stack[:n-1]
			m.restore()
		} else {
			m.query = ""
			m.filter = ""
			m.row = 0
			m.top = 0
		}
		return nil
	case "0":
		if p != nil {
			m.home()
			m.restore()
		}
		return nil
	case "1", "2", "3", "7":
		if p != nil && k != m.page {
			m.goPage(p, k, 0)
		}
		return nil
	}
	if p != nil && m.page == "1" && (k == "tab" || k == "shift+tab") {
		low := 0
		if len(p.Reasons) == 0 {
			low = 1
		}
		step := 1
		if k == "shift+tab" {
			step = -1
		}
		m.block = low + (m.block-low+step+5-low)%(5-low)
		m.row = 0
		return nil
	}
	if m.page == "7" && (k == "left" || k == "right") {
		d := 1
		if k == "left" {
			d = -1
		}
		m.source = (m.source + d + 4) % 4
		m.row = 0
		return nil
	}
	n := len(m.ids())
	step, size := 1, 5
	if p == nil {
		step = m.cols()
		size = m.capacity()
	}
	switch k {
	case "up":
		if m.row >= step {
			m.row -= step
		}
	case "down":
		if m.row/step < (n-1)/step {
			m.row = min(n-1, m.row+step)
		}
	case "left":
		if m.row%step > 0 {
			m.row--
		}
	case "right":
		if m.row%step < step-1 && m.row+1 < n {
			m.row++
		}
	case "home":
		m.row = 0
	case "end":
		m.row = max(0, n-1)
	case "pgup":
		m.row = max(0, m.row-size)
	case "pgdown":
		m.row = max(0, min(n-1, m.row+size))
	default:
		if p == nil {
			return m.catalogKey(k)
		}
		return m.projectKey(p, k)
	}
	m.remember()
	m.restore()
	return nil
}
func (m *Model) catalogKey(k string) tea.Cmd {
	ps := m.visible()
	switch k {
	case "q", "ctrl+c":
		return tea.Quit
	case "tab":
		if m.W >= 90 {
			m.list = !m.list
			m.top = 0
		}
	case "r":
		return m.scan()
	case "/":
		m.search()
	case "s":
		m.settings()
	case "f":
		m.filterDialog(false)
	case "n":
		m.editProject(nil)
	case "e", "enter":
		if m.row < len(ps) {
			if k == "e" {
				m.editProject(ps[m.row])
			} else {
				m.goPage(ps[m.row], "1", 0)
			}
		}
	}
	return nil
}
func (m *Model) projectKey(p *Project, k string) tea.Cmd {
	switch m.page {
	case "1":
		a := m.ids()
		id := ""
		if m.row < len(a) {
			id = a[m.row]
		}
		if k == "n" || k == "enter" && (id == "" || m.block == 3 && len(p.Filter("")) == 0 && m.row == 0) {
			switch m.block {
			case 1:
				m.editRepo(p, nil)
			case 2:
				m.editDoc(p, nil)
			case 3:
				m.editTask(p, nil)
			}
			return nil
		}
		if k == "enter" && id == "more" {
			switch m.block {
			case 1, 2:
				m.objects(p, m.block)
			case 3:
				m.goPage(p, "3", 0)
			case 4:
				m.goPage(p, "7", 0)
			}
			return nil
		}
		if k == "enter" || k == "e" {
			switch m.block {
			case 0:
				if len(p.Reasons) > 0 {
					m.jump(p.Reasons[0])
				}
			case 1, 2:
				m.object(p, m.block, id, k == "e")
			case 3:
				if m.row < len(p.Filter("")) {
					t := p.Filter("")[m.row]
					if k == "e" {
						m.editTask(p, &t)
					} else {
						m.taskDetail(p, t)
					}
				}
			case 4:
				m.goPage(p, "7", m.row)
				m.event(p)
			}
		}
	case "2":
		if k == "h" {
			m.releaseHistory(p)
			return nil
		}
		a := tracked(p)
		if m.row < len(a) {
			r := a[m.row]
			switch k {
			case "r":
				m.release(p, r)
			case "enter":
				m.repoDetail(p, r)
			}
		}
	case "3":
		if k == "n" {
			m.editTask(p, nil)
		} else if k == "f" {
			m.filterDialog(true)
		} else if a := p.Filter(m.taskFilter); m.row < len(a) {
			t := a[m.row]
			switch k {
			case "enter":
				m.taskDetail(p, t)
			case "e":
				m.editTask(p, &t)
			case "m":
				m.statusDialog(p, t)
			}
		}
	case "7":
		if k == "enter" {
			m.event(p)
		}
	}
	return nil
}
func (m *Model) event(p *Project) {
	a := feed(p, m.source)
	if m.row >= len(a) {
		return
	}
	e := a[m.row]
	switch e.source {
	case "GIT":
		m.details(e.obj, e.detail, e.msg, e.branch, e.at.Local().String())
	case "TASK":
		for _, t := range p.Tasks {
			if t.ID == e.id {
				m.taskDetail(p, t)
			}
		}
	case "RELEASE":
		for _, v := range p.Events {
			if v.ID == e.id {
				m.details("Факт выпуска", application.Describe(v))
			}
		}
	}
}
func (m *Model) jump(r Reason) {
	p := m.C.Find(r.Project)
	if p == nil {
		return
	}
	if r.Resource != "" {
		m.goPage(p, "1", 0)
		m.block = 2
		m.object(p, 2, r.Resource, false)
		return
	}
	if r.Code != "WORKTREE_DIRTY" {
		for i, q := range tracked(p) {
			if q.ID == r.Repo {
				m.goPage(p, "2", i)
				return
			}
		}
	}
	m.goPage(p, "1", 0)
	m.block = 1
	m.object(p, 1, r.Repo, false)
}
func (m *Model) object(p *Project, block int, id string, edit bool) {
	if block == 1 {
		if r := p.Repo(id); r != nil {
			if edit {
				m.editRepo(p, r)
			} else {
				m.repoDetail(p, *r)
			}
		}
		return
	}
	for _, d := range p.Docs() {
		if d.ID == id {
			if edit {
				m.editDoc(p, &d)
				return
			}
			m.details(d.Title, d.Type, d.Address, d.Path, d.Problem, "ID "+d.ID)
			m.modal.actions = map[string]func() tea.Cmd{"o": func() tea.Cmd { return m.open(d.Address) }, "e": func() tea.Cmd { m.editDoc(p, &d); return nil }, "d": func() tea.Cmd { m.unlink(p, 2, id); return nil }}
			m.modal.hint = "O Открыть · E Изменить · D Отвязать"
			return
		}
	}
}
func (m *Model) open(addr string) tea.Cmd {
	if m.demo {
		m.modal.err = "Демо: внешний запуск отключён"
		return nil
	}
	return m.async(func() error { return platform.Open(m.ctx, addr, nil) }, func() tea.Cmd { m.modal = nil; return m.scan() })
}
func (m *Model) repoDetail(p *Project, r Repo) {
	lines := []string{r.ID + " · " + r.Dir, r.Path, "HEAD " + r.Branch + " " + r.Head, "Локальная " + r.Ref + " " + r.Tip, state(r) + " · " + r.Release.Target + " · " + r.Release.Criterion,
		f("staged %d · unstaged %d · untracked %d", r.Staged, r.Unstaged, r.Untracked), "Проверено " + m.C.Checked.Local().Format(time.RFC3339), r.Last.SHA + " → " + r.Tip, Commits(r.Count) + f(" · %d файлов", r.Files)}
	if r.Head != r.Tip && SHA(r.Head) && SHA(r.Tip) {
		lines = append(lines, "Текущий HEAD отличается от локальной "+r.Local()+". Для выпуска сравнивается только наблюдаемая ветка.")
	}
	if !r.Last.Released.IsZero() {
		lines = append(lines, "Выпуск "+r.Last.Version+" от "+r.Last.Released.Local().Format(time.RFC3339))
	}
	for _, c := range r.Log {
		lines = append(lines, c.SHA+" "+c.Title)
	}
	m.details(r.Title, lines...)
	m.modal.hint = "O Папка · E Изменить · D Отвязать · L Все коммиты"
	m.modal.actions = map[string]func() tea.Cmd{"o": func() tea.Cmd { return m.open(r.Dir) }, "e": func() tea.Cmd { m.editRepo(p, &r); return nil }, "d": func() tea.Cmd { m.unlink(p, 1, r.ID); return nil }, "l": func() tea.Cmd {
		log := r.Log
		return m.async(func() error {
			if m.demo {
				return nil
			}
			var e error
			log, e = gitcli.History(m.ctx, r.Dir, r.Tip)
			return e
		}, func() tea.Cmd {
			var a []string
			for _, c := range log {
				a = append(a, c.SHA+" "+c.Title)
			}
			m.details("История "+r.Local(), a...)
			return nil
		})
	}}
	if r.Release.Enabled {
		m.modal.hint += " · 2 Релизы"
		m.modal.actions["2"] = func() tea.Cmd {
			m.modal = nil
			m.goPage(p, "2", slices.IndexFunc(tracked(p), func(q Repo) bool { return q.ID == r.ID }))
			return nil
		}
	}
}
func (m *Model) taskDetail(p *Project, t Task) {
	m.details(t.Title, t.ID+" · "+labels[t.Status]+" · "+labels[t.Priority], "Репозитории: "+strings.Join(t.Repositories, ", "), "Материалы: "+strings.Join(slicesNames(p, t.Resources), ", "), t.Body)
}
func (m *Model) helpDialog() {
	lines := []string{"ProjectHub 0.1.0 · " + m.app.Home + " · машина " + m.app.Machine, "! Внимание · T Тема · Esc Назад · Ctrl+R Обновить", "↑↓ Выбор · Home/End · PgUp/PgDn · Enter Открыть"}
	if m.demo {
		lines[0] = "Демо · только в памяти, внешние программы отключены"
	}
	if m.project == "" {
		lines = append(lines, "N Создать · Q Выход", "F Фильтр · / Поиск · R Обновить · S Корни и диагностика")
		if len(m.visible()) > 0 {
			lines = append(lines, "E Изменить / архивировать")
		}
		if m.W >= 90 {
			lines = append(lines, "Tab Сетка / список")
		}
	} else {
		lines = append(lines, "ID проекта: "+m.project)
		p := m.C.Find(m.project)
		actions := map[string]string{"1": "Tab / Shift+Tab Блок", "2": "H История выпусков", "3": "F Фильтр · N Создать", "7": "← → Источник"}[m.page]
		switch m.page {
		case "1":
			if m.block >= 1 && m.block <= 3 {
				actions += " · N Добавить"
				if ids := m.ids(); m.row < len(ids) && ids[m.row] != "more" {
					actions += " · E Изменить"
				}
			}
		case "2":
			if len(tracked(p)) > 0 {
				actions += " · R Записать выпуск"
			}
			if len(p.Events) > 0 {
				actions += " · V Отмена в истории"
			}
		case "3":
			if len(p.Filter(m.taskFilter)) > 0 {
				actions += " · M Статус · E Изменить"
			}
		}
		lines = append(lines, strings.Join(pages, " · "), "0 Каталог", actions)
	}
	m.details("Справка", lines...)
}
