package tui

import (
	. "example.com/projecthub/internal/domain"
	"github.com/charmbracelet/x/ansi"
	"path/filepath"
	"strings"
)

func state(r Repo) string {
	if r.Problem != "" {
		return "? " + r.Problem
	}
	return map[string]string{"current": "✓ Актуален", "equivalent": "✓ Эквивалентен", "pending": "↑ Не выпущен", "first_pending": "↑ Первый выпуск", "disabled": "· Отключён", "empty": "· Нет коммитов", "unknown": "? Нет данных", "diverged": "? Истории разошлись", "ref_behind": "? Ветка позади"}[r.State]
}
func tracked(p *Project) []Repo {
	var a []Repo
	for _, r := range p.Active() {
		if r.Release.Enabled {
			a = append(a, r)
		}
	}
	return a
}
func (v *canvas) banner(p *Project, r Repo, y int, overview bool) {
	title := state(r)
	a := r.Title + " · " + r.Release.Criterion
	b := "По локальной ветке " + r.Local()
	if r.Problem != "" {
		a = r.Problem
		b = "Проверить настройки и полноту клона"
	}
	if r.State == "unknown" && r.Problem == "" {
		a = "Укажите предыдущий выпуск или выберите never"
	}
	if overview {
		title = "! Требует внимания"
		a = p.Reasons[0].Message
		b = p.Reasons[0].Action
	}
	if r.Pending() {
		for _, c := range tracked(p) {
			if c.Current() && c.Release.Target == r.Release.Target {
				prefix := c.Title + " " + c.Last.Version + " выпущен"
				if overview {
					a = prefix + ". У " + r.Title + " осталось " + Commits(r.Count) + "."
					target := []rune(r.Release.Target)
					if len(target) > 0 {
						b = strings.ToUpper(string(target[0])) + string(target[1:]) + " · по локальным веткам " + r.Local()
					}
				} else {
					title = "! Выпуск неполный"
					a = prefix + " в " + c.Last.Released.In(v.now.Location()).Format("15:04") + ". " + r.Title + " ожидает выпуска."
					if !r.Last.Released.IsZero() {
						d := r.Last.Released.In(v.now.Location())
						b = f("Последний подтверждённый выпуск %s — %s от %d %s.", r.Title, r.Last.Version, d.Day(), strings.Fields("января февраля марта апреля мая июня июля августа сентября октября ноября декабря")[d.Month()-1])
					}
				}
				break
			}
		}
	}
	if overview {
		a = pair(a, "[Enter] Проверить →", v.w-4)
		v.click(0, y, v.w, 4, "banner", 0, 0)
	}
	v.frame(0, y, v.w, title, []string{a, b}, signal(title))
}
func (v *canvas) overview(p *Project) {
	v.status = pair("→ "+p.Next, p.Title, v.w)
	v.help = "Esc Назад    Tab Блок    Enter Открыть    0 Проекты    ! Внимание    ? Справка"
	v.put(6, 0, pair(p.Title, labels[p.Stage], v.w))
	v.put(7, 0, Safe(p.Body))
	base := 9
	wide := v.W >= 100
	w := v.w
	if wide {
		w = (w - 2) / 2
	}
	if len(p.Reasons) > 0 {
		if v.H >= 36 && wide || v.block == 0 {
			var r Repo
			if rp := p.Repo(p.Reasons[0].Repo); rp != nil {
				r = *rp
			}
			v.banner(p, r, 9, true)
			base += 5
		}
	}
	repos, docs, tasks, events := p.Active(), p.Docs(), p.Filter(""), feed(p, 0)
	for b, title := range []string{"01 Репозитории", "02 Материалы", "03 Задачи", "04 Последние события"} {
		block := b + 1
		x, y := 0, base
		if wide {
			if b >= 2 {
				x = w + 2
			}
			y += 9 * (b % 2)
			if base+16 > v.H-4 && v.block > 0 && v.block%2 == 0 {
				y -= 9
			}
		} else {
			y += 9 * (block - max(1, v.block))
		}
		if y < base || y+7 > v.H-4 {
			continue
		}
		lines := make([]string, 6)
		n := w - 4
		count := []int{len(repos), len(docs), len(tasks), len(events)}[b]
		if b != 3 {
			title += f(" · %d", count)
		}
		switch block {
		case 1:
			for i, r := range repos[:min(3, count)] {
				s := state(r)
				if r.Current() {
					s = "✓ " + r.Last.Version
				} else if r.State == "pending" {
					s = "↑ " + Commits(r.Count)
				}
				lines[i] = pair("◆ "+fit(r.Title, 11)+r.Local(), s, n)
			}
			if count > 0 {
				lines[3] = dash(n)
				if log := repos[0].Log; len(log) > 0 {
					c := log[0]
					name := strings.TrimPrefix(c.Title, "feat: ")
					if name != "" {
						rr := []rune(name)
						name = strings.ToUpper(string(rr[0])) + string(rr[1:])
					}
					lines[4] = pair(repos[0].Prefix(c.SHA)+"  "+name, v.age(c.At, false), n)
				}
			}
			if count > 3 {
				lines[4] = f("ещё %d репозиториев →", count-3)
			}
		case 2:
			for i, d := range docs[:min(3, count)] {
				typ := strings.ToUpper(d.Type)
				if d.Type == "obsidian" {
					typ = "OBS"
				} else if d.Type == "file" {
					typ = strings.ToUpper(strings.TrimPrefix(filepath.Ext(d.Title), "."))
					if typ == "" {
						typ = "FILE"
					}
				}
				s := "↗"
				if d.Problem != "" {
					s = "?"
				}
				lines[i] = pair(fit(typ, 5)+d.Title, s, n)
			}
			if count > 3 {
				lines[4] = "ещё " + Number(count-3, "документ", "документа", "документов") + " →"
			}
		case 3:
			for i, t := range tasks[:min(3, count)] {
				lines[i] = pair(map[string]string{"doing": "● ", "todo": "○ ", "review": "◇ "}[t.Status]+t.Title, strings.ToUpper(t.ID), n)
			}
			lines[3] = dash(n)
			lines[4] = "[3] Все задачи →"
		case 4:
			for i, e := range events[:min(4, count)] {
				lines[i] = v.age(e.at, true) + "  " + sourceName[e.source] + " · " + e.obj
				if e.source == "RELEASE" {
					lines[i] += " " + e.detail
				}
			}
			lines[4] = "[7] Вся история →"
		}
		if count == 0 && block != 4 {
			lines[0] = "[N] Добавить"
		}
		color := border
		if v.block == block {
			color = accent
			row := v.row
			if row >= min(3, count) && (block == 3 || block == 1 && count > 3 || block == 2 && count > 3 || block == 4 && row == min(count, 4)) {
				row = 4
			}
			v.paint(y+1+row, x+2, n, text, selection, false)
			if row < len(lines) {
				lines[row] = "▶ " + ansi.Truncate(lines[row], n-2, "")
			}
		}
		v.frame(x, y, w, title, lines, color)
		for i, s := range lines {
			if s != "" && s != dash(n) {
				if block != 1 || i != 4 || count > 3 {
					v.click(x, y+1+i, w, 1, "block", i, block)
				}
				if block == 2 && i < 3 {
					if parts := strings.Fields(strings.TrimPrefix(s, "▶ ")); len(parts) > 0 {
						v.paint(y+i+1, x+2, width(parts[0]), map[string]role{"OBS": special, "PDF": failure, "MD": info}[parts[0]], 0, true)
					}
				}
			}
		}
	}
}
func (v *canvas) releases(p *Project) {
	a := tracked(p)
	v.help = "Esc Назад    ↑↓ Выбор    Enter Подробнее    0 Проекты    ! Внимание    ? Справка"
	if len(a) == 0 {
		v.put(7, 0, "Нет отслеживаемых репозиториев · 1 Обзор")
		v.help = "Esc Назад   H История выпусков   ? Справка"
		return
	}
	r := a[min(v.row, len(a)-1)]
	ok := 0
	for _, q := range a {
		if q.Current() {
			ok++
		}
	}
	v.status = pair(f("%d / %d актуальны", ok, len(a)), "По локальным веткам "+r.Local(), v.w)
	v.put(7, 0, pair("СОСТОЯНИЕ ВЫПУСКОВ", r.Release.Target, v.w))
	y, step, limit := 14, 2, 3
	if v.H >= 32 {
		v.banner(p, r, 9, false)
	} else {
		y = 9
		step = 1
	}
	if v.H < 36 {
		step = 1
	}
	cols := func(a, b, c, d, e string) string {
		if v.w < 105 {
			return fit(a, 20) + fit(b, 14) + fit(c, 14) + e
		}
		return fit(a, 25) + fit(b, 18) + fit(c, 18) + fit(d, 23) + e
	}
	v.put(y, 0, fit("Репозиторий", 27)+fit("Релиз", 18)+fit("Ветка", 18)+fit("Изменения", 23)+"Статус")
	if v.w < 105 {
		v.put(y, 0, fit(fit("Репозиторий", 22)+fit("Релиз", 14)+fit("Ветка", 14)+"Статус", v.w))
	}
	v.put(y+1, 0, dash(v.w))
	start := window(v.row, len(a), limit)
	for i := start; i < min(start+limit, len(a)); i++ {
		q := a[i]
		delta := "—"
		if q.Count > 0 {
			delta = Commits(q.Count)
		}
		j := y + 2 + step*(i-start)
		v.table(j, cols(q.Title, q.Last.Version, q.Local(), delta, state(q)), i)
		x := 48
		if v.w >= 105 {
			x = 86
		}
		v.paint(j, x, v.w-x, signal(state(q)), 0, false)
	}
	y += 2 + step*limit
	lines := make([]string, max(1, min(6, v.H-7-y)))
	lines[0] = state(r) + " · " + r.Release.Criterion
	if r.State == "unknown" && r.Problem == "" {
		lines[0] += " · укажите последний выпуск"
	}
	if r.Count > 0 && r.Last.SHA != "" {
		lines[0] = f("%s .. %s   /   %s   +%d −%d", r.Prefix(r.Last.SHA), r.Prefix(r.Tip), Number(r.Files, "файл", "файла", "файлов"), r.Plus, r.Minus)
		if len(lines) > 1 {
			lines[1] = dash(v.w - 4)
			for i, c := range r.Changes[:min(len(r.Changes), len(lines)-2)] {
				lines[2+i] = pair(r.Prefix(c.SHA)+"   "+c.Title, v.age(c.At, true), v.w-4)
			}
		}
	}
	v.frame(0, y, v.w, r.Title+" · "+r.Release.Target+" → "+r.Local(), lines, border)
	v.put(v.H-5, 0, "[R] Зафиксировать выпуск    [H] История выпусков")
	v.action(v.H-5, "[R] Зафиксировать выпуск", "r")
	v.action(v.H-5, "[H] История выпусков", "h")
}
func taskBody(p *Project, t Task) []string {
	s := strings.ReplaceAll(t.Body, "\r\n", "\n")
	s = strings.ReplaceAll(s, "## Приёмка\n\n", "Критерии готовности\n")
	s = strings.ReplaceAll(s, "- [", "[")
	docs := slicesNames(p, t.Resources)
	if len(docs) > 0 {
		s += "\n\nМатериалы · " + strings.Join(docs, ", ")
	}
	return strings.Split(s, "\n")
}
func slicesNames(p *Project, ids []string) []string {
	a := append([]string{}, ids...)
	for i, id := range ids {
		for _, d := range p.Resources {
			if d.ID == id {
				a[i] = d.Title
			}
		}
	}
	return a
}
func (v *canvas) tasks(p *Project) {
	a := p.Filter(v.taskFilter)
	n := len(a)
	filter := labels[v.taskFilter]
	if v.taskFilter == "" {
		filter = "открытые"
	}
	v.put(7, 0, pair(f("ЗАДАЧИ  %d открытых", len(p.Filter(""))), "[F] Статус: "+filter+"     [N] Создать", v.w))
	v.action(7, "[F]", "f")
	v.action(7, "[N] Создать", "n")
	v.help = "Esc Назад    ↑↓ Выбор    0 Проекты    ! Внимание    ? Справка"
	if n == 0 {
		v.put(10, 0, "Нет задач · N Создать")
		v.help = "Esc Назад   N Создать   F Статус   ? Справка"
		return
	}
	cols := func(id, name, status, priority, repos string) string {
		if v.w < 100 {
			return fit(id, 16) + fit(name, v.w-34) + status
		}
		return fit(id, 11) + fit(name, 50) + fit(status, 17) + fit(priority, 15) + repos
	}
	v.put(9, 0, "  "+cols("ID", "Задача", "Статус", "Приоритет", "Репозитории"))
	v.put(10, 0, dash(v.w))
	size := min(7, v.H-21)
	start := window(v.row, n, size)
	for i := start; i < min(n, start+size); i++ {
		t := a[i]
		v.table(11+i-start, cols(strings.ToUpper(t.ID), t.Title, labels[t.Status], labels[t.Priority], strings.Join(t.Repositories, ", ")), i)
	}
	t := a[min(n-1, v.row)]
	id := strings.ToUpper(t.ID)
	y := 13 + size
	if v.H < 32 {
		y -= 2
	}
	lines := make([]string, min(8, v.H-7-y))
	copy(lines, taskBody(p, t))
	v.frame(0, y, v.w, id+" · "+t.Title, lines, border)
	v.put(v.H-5, 0, "[Enter] Открыть     [E] Изменить     [M] Сменить статус")
	v.action(v.H-5, "[Enter] Открыть", "enter")
	v.action(v.H-5, "[E] Изменить", "e")
	v.action(v.H-5, "[M] Сменить статус", "m")
	v.status = pair(id+" · "+labels[t.Status], f("%d / %d", v.row+1, n), v.w)
}
func (v *canvas) history(p *Project) {
	a := feed(p, v.source)
	n := len(a)
	month := strings.Fields("Январь Февраль Март Апрель Май Июнь Июль Август Сентябрь Октябрь Ноябрь Декабрь")[v.now.Month()-1]
	v.put(7, 0, pair("ИСТОРИЯ ПРОЕКТА", month+v.now.Format(" 2006"), v.w))
	x := 0
	for i, s := range sources {
		if i == v.source {
			s = "▸ " + s
			v.paint(9, x, width(s), accent, selection, true)
		}
		v.put(9, x, s)
		v.click(x, 9, width(s), 1, "source", i, -1)
		x += width(s) + 4
	}
	v.help = "Esc Назад    ←→ Источник    ↑↓ Событие    0 Проекты    ! Внимание    ? Справка"
	if n == 0 {
		v.put(12, 0, "Событий нет")
		return
	}
	cols := func(a, b, c, d string) string { return fit(a, 12) + fit(b, 13) + fit(c, 19) + d }
	v.put(11, 0, "  "+cols("Время", "Источник", "Объект", "Событие"))
	v.put(12, 0, dash(v.w))
	size := min(7, v.H-22)
	start := window(v.row, n, size)
	for i := start; i < min(start+size, n); i++ {
		e := a[i]
		v.table(13+i-start, cols(v.age(e.at, true), e.source, e.obj, e.msg), i)
	}
	e := a[min(v.row, n-1)]
	y := 15 + size
	if v.H < 32 {
		y -= 2
	}
	lines := make([]string, min(6, v.H-5-y))
	lines[0] = e.detail
	action := "объект"
	if e.source == "GIT" {
		lines[0] = p.Repo(e.id).Prefix(e.detail) + "   " + e.msg
		action = "коммит"
	}
	lines[1] = e.at.In(v.now.Location()).Format("02.01.2006 15:04") + " · " + e.branch
	if len(lines) > 3 {
		lines[3] = "[Enter] Открыть " + action
	}
	v.frame(0, y, v.w, sourceName[e.source]+" · "+e.obj, lines, border)
	v.action(y+4, "[Enter]", "enter")
	label := sources[v.source]
	if v.source == 0 {
		label += " источники"
	}
	v.status = pair(label, f("%d / %d", v.row+1, n), v.w)
}
