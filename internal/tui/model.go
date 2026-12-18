package tui

import (
	tea "charm.land/bubbletea/v2"
	"context"
	"example.com/projecthub/internal/application"
	. "example.com/projecthub/internal/domain"
	"example.com/projecthub/internal/gitcli"
	"example.com/projecthub/internal/i18n"
	"example.com/projecthub/internal/platform"
	"slices"
	"strings"
	"time"
)

type snapshot struct {
	gen int
	c   Catalog
}
type tick struct {
	at time.Time
	id int
}
type clearNotice int
type result struct {
	err   error
	after func() tea.Cmd
}

func New(c Catalog) *Model {
	return &Model{C: c, now: c.Checked, ctx: context.Background()}
}
func Run(app application.App) error {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	m := &Model{ctx: ctx, app: app, now: time.Now()}
	m.applyAppearance()
	_, e := tea.NewProgram(m, tea.WithContext(ctx)).Run()
	return e
}
func (m *Model) timer() tea.Cmd {
	m.timerID++
	id, seconds := m.timerID, m.app.Config.RefreshSeconds
	if seconds == 0 {
		return nil
	}
	return tea.Tick(time.Duration(seconds)*time.Second, func(t time.Time) tea.Msg { return tick{t, id} })
}
func (m *Model) Init() tea.Cmd {
	return tea.Batch(m.scan(), m.timer(), reminderTick())
}
func (m *Model) scan() tea.Cmd {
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
		for _, t := range m.taskRows(p) {
			a = append(a, t.ID)
		}
	case "7":
		for _, e := range feed(p, m.source) {
			a = append(a, e.source+"/"+e.id+"/"+e.at.UTC().Format(time.RFC3339Nano)+"/"+e.detail)
		}
	case "6":
		for _, e := range m.entries {
			a = append(a, e.Key)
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
	if p := m.C.Find(m.project); m.page == "3" && p != nil && m.board {
		if t := p.Task(m.selected); t != nil && m.inBoard(t.Status) {
			m.column = slices.Index(Columns, t.Status)
		}
	}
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
	m.board = m.boards[p.ID]
	m.column = 1
	m.boardFilter = "all"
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
	if id, ok := r.Facts["run_id"].(string); ok {
		return "command/" + id + "/" + r.Code
	}
	if r.Task != "" {
		return r.Project + "/" + r.Task
	}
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
	if m.page == "6" {
		m.loadCommands(m.C.Find(m.project))
	}
	if m.focusTask != "" {
		if m.page == "3" {
			m.selected = m.focusTask
		}
		m.focusTask = ""
	}
	alarm := m.checkReminders(time.Now())
	if id := m.destination.Project; id != "" {
		if p := m.C.Find(id); p != nil {
			if m.destination.Task == "" {
				m.goPage(p, "1", 0)
			} else {
				m.goPage(p, "3", 0)
				m.taskFilter = "all"
				m.selected = m.destination.Task
			}
		}
		m.destination.Project = ""
	}
	for _, p := range m.C.Projects {
		if before := old.Find(p.ID); before != nil {
			for i := range p.Repos {
				r := &p.Repos[i]
				if prev := before.Repo(r.ID); r.Problem != "" && prev != nil && prev.Tip != "" && prev.Ref == r.Ref && prev.Path == r.Path {
					r.Problem += i18n.T(" · stale: ") + Short(prev.Tip)
				}
			}
		}
	}
	m.restore()
	if m.completed != nil {
		r := *m.completed
		m.completed = nil
		m.showRun(m.C.Find(r.Project), r, true)
		return nil
	}
	if m.page == "3" && m.selected != "" && !slices.Contains(m.ids(), m.selected) {
		m.remember()
		return m.notify(i18n.T("Task outside current filter"))
	}
	if m.C.Missing {
		m.confirm(i18n.T("Create workspace?"), m.app.Home, func() tea.Cmd { return m.write(m.app.Init) })
		m.modal.kind = "init"
		return nil
	}
	if alarm != nil {
		return alarm
	}
	if len(m.app.ConfigProblems) > 0 {
		return m.notify(i18n.T("S Diagnostics · ") + m.app.ConfigProblems[0])
	}
	if len(m.C.Diagnostics) > 0 {
		return m.notify(i18n.T("S Diagnostics · ") + m.C.Diagnostics[0])
	}
	if old.Checked.IsZero() {
		return m.notify(f(i18n.T("Projects checked: %d · issues: %d"), len(m.C.Projects), len(reasons(m.C))))
	}
	seen := map[string]bool{}
	for _, r := range reasons(old) {
		seen[reasonKey(r)] = true
	}
	for _, r := range reasons(m.C) {
		if r.Task == "" && !seen[reasonKey(r)] {
			return m.notify(r.Message)
		}
	}
	return nil
}
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd
	switch k := msg.(type) {
	case commandUpdate:
		return m, m.commandUpdate(k)
	case processExit:
		return m, m.finishProcess(k)
	case tea.WindowSizeMsg:
		m.W, m.H = k.Width, k.Height
		m.remember()
		m.restore()
	case snapshot:
		cmd = m.accept(k)
	case minute:
		cmd = tea.Batch(reminderTick(), m.checkReminders(time.Now()))
	case tick:
		if k.id != m.timerID {
			return m, nil
		}
		m.now = k.at
		cmd = m.timer()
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
				if m.page == "3" {
					cmd = m.scan()
				}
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
	if m.job != nil && m.modal == m.job.screen {
		if k == "esc" || k == "ctrl+c" {
			m.cancelCommand()
		}
		return nil
	}
	if m.cancelRun != nil {
		if k == "esc" || k == "ctrl+c" {
			m.cancelRun()
		}
		return nil
	}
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
	if k == "ctrl+p" || k == ":" {
		if p == nil {
			if a := m.visible(); m.row < len(a) {
				p = a[m.row]
			}
		}
		if p != nil {
			m.palette(p, m.commandTask(p))
		}
		return nil
	}
	if k == "i" && (p == nil || m.page == "1") {
		m.inbox("")
		return nil
	}
	switch k {
	case "4":
		if p != nil && m.page != "4" {
			m.handoff(p, nil)
		}
		return nil
	case "s":
		m.settings()
		return nil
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
	case "6":
		if p != nil && m.page != "6" {
			m.commandScope = m.commandTask(p)
			m.loadCommands(p)
			m.goPage(p, k, 0)
		}
		return nil
	case "1", "2", "3", "7":
		if p != nil && k != m.page {
			m.goPage(p, k, 0)
		}
		return nil
	}
	if p != nil && m.page == "4" {
		return m.agentKey(p, k)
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
	if m.page == "3" && p != nil {
		if k == "k" {
			m.remember()
			m.board = !m.board
			if m.boards == nil {
				m.boards = map[string]bool{}
			}
			m.boards[p.ID] = m.board
			if m.boardFilter == "" {
				m.boardFilter = "all"
			}
			if !m.board && m.taskFilter == "" && m.selected != "" && !slices.Contains(m.ids(), m.selected) {
				m.taskFilter = "all"
			}
			m.restore()
			return nil
		}
		if m.board && (k == "left" || k == "right" || k == "shift+left" || k == "shift+right") {
			step := 1
			if strings.HasSuffix(k, "left") {
				step = -1
			}
			next := m.column + step
			if strings.HasPrefix(k, "shift+") {
				if a := m.taskRows(p); m.row < len(a) && next >= 0 && next < len(Columns) {
					t := a[m.row]
					t.Status = Columns[next]
					t.Updated = m.stamp()
					m.details(i18n.T("Status"), t.Title)
					return m.writeTask(t, 0)
				}
				return nil
			}
			if next >= 0 && next < len(Columns) && m.inBoard(Columns[next]) {
				m.column = next
				m.row = 0
				m.remember()
			}
			return nil
		}
	}
	if m.page == "7" && (k == "left" || k == "right") {
		d := 1
		if k == "left" {
			d = -1
		}
		n := len(sources())
		m.source = (m.source + d + n) % n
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
	if m.page == "6" {
		return m.commandKey(p, k)
	}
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
		} else if a := m.taskRows(p); m.row < len(a) {
			t := a[m.row]
			switch k {
			case "a":
				m.handoff(p, &t)
			case "enter":
				m.taskDetail(p, t)
			case "e":
				m.editTask(p, &t)
			case "m":
				m.statusDialog(p, t)
			}
		}
	case "7":
		if k == "n" && m.source == 4 {
			m.newDecision(p, "", "")
		}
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
	case "COMMAND":
		m.showCommand(e.id)
	case "RUN":
		for _, r := range p.Runs {
			if r.ID == e.id {
				m.showRun(p, r, false)
				break
			}
		}
	case "DECISION":
		m.showDecision(p, e.id)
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
				m.details(i18n.T("Release record"), application.Describe(v))
			}
		}
	}
}
func (m *Model) jump(r Reason) {
	if id, ok := r.Facts["run_id"].(string); ok {
		m.showCommand(id)
		return
	}
	p := m.C.Find(r.Project)
	if p == nil {
		return
	}
	if r.Task != "" {
		if t := p.Task(r.Task); t != nil {
			m.goPage(p, "3", 0)
			m.taskFilter = "all"
			m.selected = t.ID
			m.restore()
			m.taskDetail(p, *t)
		}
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
			m.modal.hint = i18n.T("O Open · E Edit · D Unlink")
			return
		}
	}
}
func (m *Model) open(addr string) tea.Cmd {
	return m.async(func() error { return platform.Open(m.ctx, addr, nil) }, func() tea.Cmd { m.modal = nil; return m.scan() })
}
func (m *Model) repoDetail(p *Project, r Repo) {
	lines := []string{r.ID + " · " + r.Dir, r.Path, "HEAD " + r.Branch + " " + r.Head, i18n.T("Local ") + r.Ref + " " + r.Tip, state(r) + " · " + r.Release.Target + " · " + r.Release.Criterion,
		f(i18n.T("staged %d · unstaged %d · untracked %d"), r.Staged, r.Unstaged, r.Untracked), i18n.T("Checked ") + m.C.Checked.Local().Format(time.RFC3339), r.Last.SHA + " → " + r.Tip, Commits(r.Count) + " · " + i18n.Count(r.Files, "file", "files")}
	if r.Head != r.Tip && SHA(r.Head) && SHA(r.Tip) {
		lines = append(lines, i18n.T("Current HEAD differs from local ")+r.Local()+i18n.T(". Only the tracked branch is compared for releases."))
	}
	if !r.Last.Released.IsZero() {
		lines = append(lines, i18n.T("Release ")+r.Last.Version+i18n.T(" on ")+r.Last.Released.Local().Format(time.RFC3339))
	}
	for _, c := range r.Log {
		lines = append(lines, c.SHA+" "+c.Title)
	}
	m.details(r.Title, lines...)
	m.modal.hint = i18n.T("O Folder · E Edit · D Unlink · L All commits")
	m.modal.actions = map[string]func() tea.Cmd{"o": func() tea.Cmd { return m.open(r.Dir) }, "e": func() tea.Cmd { m.editRepo(p, &r); return nil }, "d": func() tea.Cmd { m.unlink(p, 1, r.ID); return nil }, "l": func() tea.Cmd {
		var log []Commit
		return m.async(func() error {
			var e error
			log, e = gitcli.History(m.ctx, r.Dir, r.Tip)
			return e
		}, func() tea.Cmd {
			var a []string
			for _, c := range log {
				a = append(a, c.SHA+" "+c.Title)
			}
			m.details(i18n.T("History ")+r.Local(), a...)
			return nil
		})
	}}
	if r.Release.Enabled {
		m.modal.hint += i18n.T(" · 2 Releases")
		m.modal.actions["2"] = func() tea.Cmd {
			m.modal = nil
			m.goPage(p, "2", slices.IndexFunc(tracked(p), func(q Repo) bool { return q.ID == r.ID }))
			return nil
		}
	}
}
func (m *Model) taskDetail(p *Project, t Task) {
	m.details(t.Title, t.ID+" · "+label(t.Status)+" · "+label(t.Priority), i18n.T("Repositories: ")+strings.Join(t.Repositories, ", "), i18n.T("Resources: ")+strings.Join(slicesNames(p, t.Resources), ", "), t.Body)
	d := m.modal
	d.lines = slices.Insert(d.lines, 1, t.Schedule(m.now))
	d.hint = i18n.T("R Reminder") + " · " + i18n.T("D Decisions")
	d.hint += " · " + i18n.T("H Runs")
	d.actions = map[string]func() tea.Cmd{"r": func() tea.Cmd { m.reminderMenu(p, t); return nil }}
	d.actions["h"] = func() tea.Cmd {
		var lines []string
		var runs []AgentRun
		for _, r := range p.Runs {
			if r.Task == t.ID {
				runs = append(runs, r)
				lines = append(lines, r.Start.Local().Format(time.RFC3339)+" · "+runStatus(r))
			}
		}
		m.menu(i18n.T("Agent runs"), lines, func(i int) tea.Cmd { m.showRun(p, runs[i], false); return nil })
		m.modal.prev = d
		return nil
	}
	d.actions["d"] = func() tea.Cmd {
		lines := []string{i18n.T("N New decision")}
		var ids []string
		for _, dec := range p.Decisions {
			if dec.Task == t.ID {
				lines = append(lines, dec.Title)
				ids = append(ids, dec.ID)
			}
		}
		m.menu(i18n.T("Decisions"), lines, func(i int) tea.Cmd {
			if i == 0 {
				m.newDecision(p, t.ID, "")
			} else {
				m.showDecision(p, ids[i-1])
			}
			return nil
		})
		m.modal.prev = d
		m.modal.actions["n"] = func() tea.Cmd { m.newDecision(p, t.ID, ""); return nil }
		return nil
	}
}
func (m *Model) helpDialog() {
	lines := []string{"ProjectHub 0.3.0 · " + m.app.Home + i18n.T(" · machine ") + m.app.Machine, i18n.T("! Attention · T Theme · Esc Back · Ctrl+R Refresh"), i18n.T("↑↓ Select · Home/End · PgUp/PgDn · Enter Open"), i18n.T("Ctrl+P / : Commands")}
	if m.page == "" || m.page == "1" {
		lines = append(lines, i18n.T("[I] Inbox"))
	}
	if m.project == "" {
		lines = append(lines, i18n.T("N Create · Q Quit"), i18n.T("F Filter · / Search · R Refresh · S Settings"))
		if len(m.visible()) > 0 {
			lines = append(lines, i18n.T("E Edit / archive"))
		}
		if m.W >= 90 {
			lines = append(lines, i18n.T("Tab Grid / list"))
		}
	} else {
		lines = append(lines, i18n.T("Project ID: ")+m.project)
		p := m.C.Find(m.project)
		actions := map[string]string{"1": i18n.T("Tab / Shift+Tab Block"), "2": i18n.T("H Release history"), "3": i18n.T("F Filter · N Create"), "7": i18n.T("← → Source")}[m.page]
		switch m.page {
		case "7":
			if m.source == 4 {
				actions += " · " + i18n.T("N New decision")
			}
		case "1":
			if m.block >= 1 && m.block <= 3 {
				actions += i18n.T(" · N Add")
				if ids := m.ids(); m.row < len(ids) && ids[m.row] != "more" {
					actions += i18n.T(" · E Edit")
				}
			}
		case "2":
			if len(tracked(p)) > 0 {
				actions += i18n.T(" · R Record release")
			}
			if len(p.Events) > 0 {
				actions += i18n.T(" · V Void in history")
			}
		case "3":
			actions += " · " + i18n.T("K List / board · Shift+←→ Move") + " · " + i18n.T("A Agent")
			if len(m.taskRows(p)) > 0 {
				actions += i18n.T(" · M Status · E Edit")
			}
		}
		if m.page == "4" {
			actions = agentHelp()
		}
		if m.page == "6" {
			actions = commandHelp()
		}
		lines = append(lines, strings.Join(pages(), " · "), i18n.T("0 Projects"), actions, i18n.T("S Settings"))
	}
	m.details(i18n.T("Help"), lines...)
}
