package tui

import (
	tea "charm.land/bubbletea/v2"
	"context"
	"errors"
	"github.com/procris/ProjectHub/internal/application"
	. "github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/i18n"
	"github.com/procris/ProjectHub/internal/lease"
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
	m.animate = true
	return tea.Batch(m.scan(), m.timer(), reminderTick(), m.nextFrame())
}

type loaderTick struct{}

var loaderFrames = []rune("⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏")

func (m *Model) loader() string { return string(loaderFrames[m.loaderFrame]) }

func (m *Model) loading() bool {
	return m.busy || m.indexing || m.prompts > 0 || m.cancelRun != nil ||
		m.modal != nil && (m.modal.wait || m.modal.progress || m.job != nil && m.modal == m.job.screen)
}

func (m *Model) nextFrame() tea.Cmd {
	if !m.animate || m.framePending || !m.loading() {
		return nil
	}
	m.framePending = true
	return tea.Tick(120*time.Millisecond, func(time.Time) tea.Msg { return loaderTick{} })
}
func (m *Model) scan() tea.Cmd {
	if m.busy {
		if m.cancelScan != nil {
			m.cancelScan()
		}
		m.queued = true
		return nil
	}
	m.busy = true
	m.generation++
	g := m.generation
	app := m.app
	ctx, cancel := context.WithCancel(m.ctx)
	m.cancelScan = cancel
	return func() tea.Msg {
		defer cancel()
		c := app.Scan(ctx, "")
		if ctx.Err() != nil {
			return snapshot{g, c}
		}
		if e := app.Notify(ctx, c, time.Now()); e != nil {
			c.Diagnostics = append(c.Diagnostics, e.Error())
		}
		return snapshot{g, c}
	}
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
		if m.block == 0 {
			return []string{"warning"}
		}
		b := overviewBlocks[m.block-1]
		a = b.ids(p)
		limit := b.itemCount(len(a))
		more := len(a) > overviewMaxRows
		if b.id == 4 {
			more = len(a) == 0
		}
		a = a[:limit]
		if more {
			a = append(a, "more")
		}
	case "2":
		for _, r := range m.deliveryRows(p) {
			a = append(a, r.key)
		}
	case "3":
		for _, t := range m.taskRows(p) {
			a = append(a, t.ID)
		}
	case "5":
		for _, r := range m.relationshipRows(p) {
			a = append(a, r.ID)
		}
	case "7":
		for _, e := range feed(p, m.source) {
			a = append(a, e.selectionID())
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
		if m.page == "1" && m.block > 0 {
			if m.blockRows == nil {
				m.blockRows = map[int]string{}
			}
			m.blockRows[m.block] = m.selected
		}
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
		m.top = max(0, min(m.row, max(m.top, m.row+1-m.capacity())))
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
	m.source = historyAll
	m.incoming = false
	m.linkFilter = ""
	m.releaseView = ""
	m.environment = ""
	m.taskFilter = ""
	m.board = m.boards[p.ID]
	m.column = 1
	m.boardFilter = "all"
	m.block = 0
	m.selected = ""
	m.restore()
}
func reasons(c Catalog) []Reason {
	a := slices.Clone(c.WorkspaceReasons)
	for _, p := range c.Projects {
		if p.Stage != "archived" {
			a = append(a, p.Reasons...)
		}
	}
	return a
}
func reasonKey(r Reason) string {
	if id, ok := r.Facts["link_id"].(string); ok {
		return f("%s/%v", id, r.Facts["observation_id"])
	}
	if id, ok := r.Facts["campaign_id"].(string); ok {
		return f("%s/%v/%v", id, r.Facts["item_id"], r.Facts["state"])
	}
	if id, ok := r.Facts["job_id"].(string); ok {
		return "job/" + id
	}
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
	m.invalidateIndex()
	if m.page == "6" {
		m.loadCommands(m.C.Find(m.project))
	}
	if m.focusTask != "" {
		if m.page == "3" {
			m.selected = m.focusTask
		}
		m.focusTask = ""
	}
	var alarm tea.Cmd
	if !m.app.Config.Notifications.MuteInApp {
		alarm = m.checkReminders(time.Now())
	}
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
		if !m.app.Config.Notifications.MuteInApp && r.Task == "" && !seen[reasonKey(r)] {
			return m.notify(r.Message)
		}
	}
	return nil
}
func (m *Model) Update(msg tea.Msg) (model tea.Model, cmd tea.Cmd) {
	defer func() {
		if frame := m.nextFrame(); frame != nil {
			cmd = tea.Batch(cmd, frame)
		}
	}()
	switch k := msg.(type) {
	case loaderTick:
		m.framePending = false
		m.loaderFrame = (m.loaderFrame + 1) % len(loaderFrames)
		return m, nil
	case promptDone:
		m.prompts = max(0, m.prompts-1)
		if k.err != nil {
			if m.modal == nil {
				var conflict *lease.Conflict
				if errors.As(k.err, &conflict) {
					m.showConflict(conflict)
					return m, m.scan()
				}
				m.modal = k.preview
				m.modal.err = Safe(k.err.Error())
				return m, m.scan()
			}
			return m, tea.Batch(m.notify(Safe(k.err.Error())), m.scan())
		}
		if m.modal == nil && k.preview != nil && m.project == "" {
			m.nextInteractiveTarget(k.preview.prev)
		}
		return m, tea.Batch(m.notify(i18n.T("OpenCode exited")), m.scan())
	case tea.BlurMsg:
		if d := m.modal; d != nil {
			if d.palette != nil {
				d.palette.restore(d)
			}
			if d.capture {
				d.capture = false
				d.err = ""
			}
		}
	case commandUpdate:
		return m, m.commandUpdate(k)
	case processExit:
		return m, m.finishProcess(k)
	case tea.WindowSizeMsg:
		m.resetMouse()
		m.W, m.H = k.Width, k.Height
		m.remember()
		m.restore()
	case snapshot:
		cmd = m.accept(k)
	case indexReady:
		m.acceptIndex(k)
	case previewReady:
		if m.modal == k.dialog {
			k.cancel()
			m.modal = k.dialog.prev
			if k.err != nil {
				cmd = m.bad(k.err)
			} else {
				k.show()
			}
		}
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
			var conflict *lease.Conflict
			if errors.As(k.err, &conflict) {
				m.showConflict(conflict)
				break
			}
			if m.modal != nil {
				if m.modal.kind == "confirm" && m.modal.prev != nil {
					m.modal = m.modal.prev
				}
				m.modal.err = Safe(i18n.T(k.err.Error()))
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
		if m.nativeMouse {
			break
		}
		m.resetMouse()
		dir := "down"
		if k.Button == tea.MouseWheelUp {
			dir = "up"
		}
		cmd = m.input(dir, nil)
	case tea.MouseClickMsg:
		if k.Button == tea.MouseLeft {
			m.mousePress(k.X, k.Y)
		}
	case tea.MouseMotionMsg:
		m.mouseMove(k.X, k.Y)
	case tea.MouseReleaseMsg:
		if k.Button == tea.MouseLeft || k.Button == tea.MouseNone {
			cmd = m.mouseRelease(k.X, k.Y)
		}
	case tea.PasteMsg:
		m.resetMouse()
		if m.modal != nil {
			cmd = m.input("", k)
		}
	case tea.KeyPressMsg:
		name := strings.ToLower(k.String())
		if k.Mod&tea.ModAlt != 0 && k.Code >= '1' && k.Code <= '5' {
			break
		}
		if k.Text != "" {
			name = strings.ToLower(k.Text)
		}
		if k.Text == "W" && m.modal == nil && m.project == "" {
			name = "shift+w"
		}
		if d := m.modal; d != nil && (d.palette != nil || d.capture || d.actionInput != nil) {
			cmd = m.input(name, k)
		} else if handled, action := m.mouseKey(name); handled {
			cmd = action
		} else {
			cmd = m.input(name, k)
		}
	}
	if m.modal == nil && m.deferred != nil {
		s := *m.deferred
		m.deferred = nil
		cmd = tea.Batch(cmd, m.accept(s))
	}
	if m.needIndex && !m.C.Missing {
		cmd = tea.Batch(cmd, m.refreshIndex(false))
	}
	return m, cmd
}
