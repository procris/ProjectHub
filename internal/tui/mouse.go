package tui

import (
	"image"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/atotto/clipboard"
	"github.com/charmbracelet/x/ansi"
	"github.com/procris/ProjectHub/internal/i18n"
)

type mouseSurface struct {
	page, project string
	dialog        *dialog
	editor        *sourceEditor
	w, h          int
}

type mouseUI struct {
	nativeMouse            bool
	surface                mouseSurface
	bounds, editor         image.Rectangle
	screen                 string
	drag                   *mouseDrag
	copyBuffer, copyStatus string
}

type mouseDrag struct {
	anchor, end image.Point
	area        image.Rectangle
	down, moved bool
	lines       []string
}

func (m *Model) currentSurface() mouseSurface {
	var editor *sourceEditor
	if m.modal != nil {
		editor = m.modal.editor
	}
	return mouseSurface{m.page, m.project, m.modal, editor, m.W, m.H}
}

func (m *Model) resetMouse() {
	m.drag = nil
	m.copyBuffer, m.copyStatus, m.screen = "", "", ""
}

func (m *Model) beginMouseFrame() {
	if m.surface != m.currentSurface() {
		m.resetMouse()
		m.surface = m.currentSurface()
	}
	m.editor = image.Rectangle{}
	m.mouseBounds(2, 0, m.W-4, m.H)
}

func (m *Model) mouseBounds(x, y, w, h int) {
	m.bounds = image.Rect(x, y, x+w, y+h)
}

func (m *Model) editorBounds(x, y, w, h int) {
	m.editor = image.Rect(x, y, x+w, y+h).Intersect(m.bounds)
}

func (m *Model) mousePress(x, y int) {
	if m.nativeMouse || m.screen == "" || m.surface != m.currentSurface() || m.modal != nil && m.modal.manual {
		return
	}
	p := image.Pt(x, y)
	area := m.bounds
	if p.In(m.editor) {
		area = m.editor
	}
	m.copyBuffer, m.copyStatus = "", ""
	// Keep the press frame even if a scan or streaming output redraws the view.
	m.drag = &mouseDrag{anchor: p, end: p, down: true, area: area, lines: strings.Split(ansi.Strip(m.screen), "\n")}
}

func (m *Model) mouseMove(x, y int) {
	d := m.drag
	if d == nil || !d.down {
		return
	}
	if m.surface != m.currentSurface() {
		m.resetMouse()
		return
	}
	d.moved = d.moved || image.Pt(x, y) != d.anchor
	d.end = image.Pt(max(d.area.Min.X, min(x, d.area.Max.X-1)), max(d.area.Min.Y, min(y, d.area.Max.Y-1)))
}

func (m *Model) mouseRelease(x, y int) tea.Cmd {
	m.mouseMove(x, y)
	d := m.drag
	if d == nil || !d.down {
		return nil
	}
	d.down = false
	if !d.moved {
		m.resetMouse()
		return m.mouse(x, y)
	}
	if !d.anchor.In(d.area) {
		m.drag = nil
		return nil
	}
	var lines []string
	for y := min(d.anchor.Y, d.end.Y); y <= max(d.anchor.Y, d.end.Y); y++ {
		_, _, s := d.row(y)
		lines = append(lines, strings.TrimRight(s, " "))
	}
	s := strings.Join(lines, "\n")
	if strings.TrimSpace(s) == "" {
		m.drag = nil
		return nil
	}
	if m.app.Config.ManualCopy {
		m.copyBuffer = s
		m.copyStatus = i18n.T("Ctrl+Y Copy · Esc Clear")
		return nil
	}
	return m.copyText(s)
}

// row expands the inclusive endpoints to whole graphemes and returns a half-open range.
func (d *mouseDrag) row(y int) (int, int, string) {
	a, b := d.anchor, d.end
	if a.Y > b.Y || a.Y == b.Y && a.X > b.X {
		a, b = b, a
	}
	left, right := d.area.Min.X, d.area.Max.X
	if y == a.Y {
		left = a.X
	}
	if y == b.Y {
		right = b.X + 1
	}
	line := d.lines[y]
	start, end := len(line), len(line)
	for x, i := 0, 0; i < len(line) && x < right; {
		g, w := ansi.FirstGraphemeCluster(line[i:], ansi.GraphemeWidth)
		if x+w > left && x >= d.area.Min.X && x+w <= d.area.Max.X {
			if start == len(line) {
				start, left = i, x
			}
			end = i + len(g)
			right = max(right, x+w)
		}
		i += len(g)
		x += w
	}
	return left, right, line[start:end]
}

func (m *Model) mouseFrame(screen string) string {
	m.screen = screen
	d := m.drag
	if d == nil || !d.moved || !d.anchor.In(d.area) {
		return screen
	}
	lines := strings.Split(screen, "\n")
	for y := min(d.anchor.Y, d.end.Y); y <= max(d.anchor.Y, d.end.Y); y++ {
		l, r, s := d.row(y)
		if s != "" && ansi.Strip(lines[y]) == d.lines[y] {
			lines[y] = ansi.Cut(lines[y], 0, l) + "\x1b[7m" + s + "\x1b[0m" + ansi.Cut(lines[y], r, m.W)
		}
	}
	return strings.Join(lines, "\n")
}

func (m *Model) copyText(text string) tea.Cmd {
	m.surface = m.currentSurface()
	m.copyBuffer = text
	write := m.clipboard
	if write == nil {
		write = clipboard.WriteAll
	}
	if write(text) != nil {
		m.copyStatus = i18n.T("Copy failed · Ctrl+Y Retry · Ctrl+N Native selection · Esc Clear")
	} else {
		m.copyStatus = i18n.T("Copied · Ctrl+Y Copy again · Esc Clear")
	}
	return nil
}

func (v *canvas) mouseStatus() {
	status := v.copyStatus
	if v.nativeMouse {
		status = i18n.T("Native selection · Ctrl+N Restore mouse")
	}
	if status != "" {
		v.put(v.H, 0, fit(status, v.w))
	}
}

func (m *Model) mouseKey(key string) (bool, tea.Cmd) {
	if m.surface != m.currentSurface() {
		m.resetMouse()
	}
	switch key {
	case "ctrl+n":
		m.nativeMouse = !m.nativeMouse
		if m.drag != nil && m.drag.down {
			m.drag = nil
		}
		return true, nil
	case "ctrl+y":
		if m.copyBuffer != "" {
			return true, m.copyText(m.copyBuffer)
		}
	case "esc":
		if m.drag != nil || m.copyBuffer != "" || m.nativeMouse {
			m.nativeMouse = false
			m.resetMouse()
			return true, nil
		}
	}
	m.resetMouse()
	return false, nil
}
