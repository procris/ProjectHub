package tui

import (
	"github.com/charmbracelet/x/ansi"
	. "github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/i18n"
	"path/filepath"
	"slices"
	"strings"
)

func state(r Repo) string {
	if r.Problem != "" {
		if !r.Release.Enabled {
			return i18n.T("· Disabled")
		}
		if strings.Contains(r.Problem, "CONFLICTING_RELEASES") {
			return i18n.T("Conflicting release facts")
		}
		if r.Last.SHA != "" {
			return i18n.T("Recorded · comparison unavailable")
		}
		return i18n.T("No confirmed release")
	}
	return map[string]string{"current": i18n.T("✓ Current"), "equivalent": i18n.T("✓ Equivalent"), "pending": i18n.T("↑ Unreleased"), "first_pending": i18n.T("↑ First release"), "disabled": i18n.T("· Disabled"), "empty": i18n.T("· No commits"), "unknown": i18n.T("? No data"), "diverged": i18n.T("? Diverged"), "ref_behind": i18n.T("? Branch behind")}[r.State]
}
func tracked(p *Project) []Repo {
	var a []Repo
	for _, r := range p.DeliveryRepos() {
		if r.Release.Enabled {
			a = append(a, r)
		}
	}
	return a
}
func (v *canvas) banner(p *Project, r Repo, y int, overview bool) {
	title := state(r)
	a := r.Title + " · " + r.Release.Criterion
	b := i18n.T("Local branch ") + r.Local()
	if r.Problem != "" {
		a = r.Problem
		b = releaseFact(r)
	}
	if r.State == "unknown" && r.Problem == "" {
		a = i18n.T("Record the previous release or select never")
	}
	if overview {
		title = i18n.T("! Needs attention")
		a = p.Reasons[0].Message
		b = p.Reasons[0].Action
		if reason := p.Reasons[0]; reason.Code == "WORKTREE_DIRTY" {
			if repo := p.Repo(reason.Repo); repo != nil && len(repo.UnstagedPaths) > 0 {
				b = i18n.T("Unstaged files") + ": " + strings.Join(repo.UnstagedPaths[:min(3, len(repo.UnstagedPaths))], ", ")
				if len(repo.UnstagedPaths) > 3 {
					b += "…"
				}
			}
		}
	}
	if r.Problem == "" && r.Pending() {
		for _, c := range tracked(p) {
			if c.Current() && c.Release.Target == r.Release.Target {
				prefix := f(i18n.T("%s released"), c.Title+" "+c.Last.Version)
				if overview {
					a = f(i18n.T("%s. %s has %s pending."), prefix, r.Title, Commits(r.Count))
					target := []rune(r.Release.Target)
					if len(target) > 0 {
						b = strings.ToUpper(string(target[0])) + string(target[1:]) + i18n.T(" · local branches ") + r.Local()
					}
				} else {
					title = i18n.T("! Mixed release state")
					a = f(i18n.T("%s at %s. %s awaits release."), prefix, c.Last.Released.In(v.now.Location()).Format("15:04"), r.Title)
					if !r.Last.Released.IsZero() {
						d := r.Last.Released.In(v.now.Location())
						b = f(i18n.T("Last confirmed release of %s: %s on %d %s."), r.Title, r.Last.Version, d.Day(), i18n.Month(d.Month(), true))
					}
				}
				break
			}
		}
	}
	if overview {
		a = pair(a, i18n.T("[Enter] Review →"), v.w-4)
		v.click(0, y, v.w, 4, "banner", 0, 0)
	}
	v.frame(0, y, v.w, title, []string{a, b}, signal(title))
}
func (v *canvas) overview(p *Project) {
	v.status = pair("→ "+p.Next, p.Title, v.w)
	v.help = i18n.T("I Inbox") + "    " + i18n.T("Esc Back    Tab Block    Enter Open    0 Projects    ! Attention    ? Help")
	base := 9
	w := v.w
	// At 36 rows all five sections fit by using the space above the tabs.
	compact := v.H < 40 || v.block == 0 && v.H < 42
	if compact {
		base = 5
		v.put(3, 0, pair(v.stack(p.ID)+" · "+label(p.Stage)+"   "+p.Body, "g 1–5", w))
		v.styles[4] = nil
		v.put(5, 0, spaces(w))
		v.footerRow = v.H - 2
	} else {
		v.put(6, 0, pair(p.Title+" · "+v.stack(p.ID), label(p.Stage), v.w))
		v.put(7, 0, pair(p.Body, "g 1–5", v.w))
	}
	if len(p.Reasons) > 0 {
		if v.H >= 45 || v.block == 0 {
			var r Repo
			if rp := p.Repo(p.Reasons[0].Repo); rp != nil {
				r = *rp
			}
			v.banner(p, r, base, true)
			base += 4
			if !compact {
				base++
			}
		}
	}
	repos, docs, tasks, events := p.Active(), p.Docs(), p.Filter(""), feed(p, historyAll)
	focused := max(1, v.block) - 1
	available := v.footerRow - base
	top := max(0, focused-max(0, (available-8)/5))
	y := base
	for _, desc := range overviewBlocks[top:] {
		block := desc.id
		x, limit := 0, 3
		if v.block == block {
			limit = desc.limit
		}
		if y+limit+1 >= v.footerRow {
			break
		}
		lines := make([]string, limit+1)
		n := w - 4
		count := len(desc.ids(p))
		title := desc.header(count, w)
		switch block {
		case 1:
			for i, r := range repos[:min(limit, count)] {
				s := repoStatus(r)
				lines[i] = "◆ " + fit(r.Title, min(14, n/3)) + " · " + s
			}
			if count > 0 && count <= limit {
				if log := repos[0].Log; len(log) > 0 {
					c := log[0]
					name := strings.TrimPrefix(c.Title, "feat: ")
					if name != "" {
						rr := []rune(name)
						name = strings.ToUpper(string(rr[0])) + string(rr[1:])
					}
					lines[count] = pair(repos[0].Prefix(c.SHA)+"  "+name, v.age(c.At, false), n)
					v.paint(y+1+count, 2, width(repos[0].Prefix(c.SHA)), metadata, 0, false)
				}
			}
			if count > limit {
				lines[limit] = f(i18n.T("%d more repositories →"), count-limit)
			}
		case 2:
			for i, d := range docs[:min(limit, count)] {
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
			if count > limit {
				lines[limit] = i18n.T("more: ") + i18n.Count(count-limit, "document", "documents") + " →"
			}
		case 3:
			for i, t := range tasks[:min(limit, count)] {
				lines[i] = pair(map[string]string{"doing": "● ", "todo": "○ ", "review": "◇ "}[t.Status]+t.Title, strings.ToUpper(t.ID), n)
			}
			lines[limit] = i18n.T("[3] All tasks →")
		case 4:
			for i, e := range events[:min(limit, count)] {
				lines[i] = v.age(e.at, true) + "  " + sourceName(e.source) + " · " + e.obj + "  " + e.msg
				if e.source == "RELEASE" {
					lines[i] += " " + e.detail
				}
			}
			lines[limit] = i18n.T("[7] Full history →")
		case 5:
			for i, e := range p.Endpoints[:min(count, limit)] {
				lines[i] = v.envLine(e)
			}
			lines[limit] = i18n.T("All endpoints →")
		}
		if count == 0 && block != 4 {
			lines[0] = i18n.T("[N] Add")
		}
		color := muted
		if v.block == block {
			color = accent
			row := v.row
			if row == min(desc.limit, count) && (desc.alwaysMore || count > desc.limit) {
				row = limit
			}
			v.paint(y+1+row, x+2, n, text, selection, false)
			if row < len(lines) {
				lines[row] = "▶ " + ansi.Truncate(lines[row], n-2, "")
			}
		}
		v.put(y, 0, "── "+title+" ──")
		v.paint(y, 0, w, color, 0, true)
		v.hotkeys(y, x+3, f("[g %d]", block))
		v.hotkeys(y, x+w-3-width(i18n.T(desc.action)), i18n.T(desc.action))
		if count == 0 && block != 4 {
			v.hotkeys(y+1, x+2, lines[0])
		}
		if block == 3 || block == 4 {
			v.hotkeys(y+1+limit, x+2, lines[limit])
		}
		v.click(x, y, w, 1, "heading", 0, block)
		aw := width(i18n.T(desc.action))
		v.click(x+w-3-aw, y, aw, 1, "header-action", 0, block)
		for i, s := range lines {
			v.put(y+i+1, 2, fit(s, n))
			if s != "" && s != dash(n) {
				if block != 1 || i != count || count == 0 {
					row := i
					if i == limit {
						row = min(desc.limit, count)
					}
					if i == limit && !desc.alwaysMore && count <= desc.limit {
						v.click(x, y+1+i, w, 1, "objects", 0, block)
					} else {
						v.click(x, y+1+i, w, 1, "block", row, block)
					}
				}
				if block == 2 && i < min(limit, count) {
					if parts := strings.Fields(strings.TrimPrefix(s, "▶ ")); len(parts) > 0 {
						v.paint(y+i+1, x+2, width(parts[0]), map[string]role{"OBS": special, "PDF": failure, "MD": info}[parts[0]], 0, true)
					}
				}
			}
		}
		y += len(lines) + 1
	}
}
func (v *canvas) releases(p *Project) {
	rows := v.deliveryRows(p)
	v.deliveryTabs()
	if v.releaseView != "" {
		v.drawDeliveries(rows)
		return
	}
	var a []Repo
	for _, row := range rows {
		a = append(a, row.repo)
	}
	v.help = i18n.T("Esc Back    ↑↓ Select    Enter Details    0 Projects    ! Attention    ? Help")
	if len(a) == 0 {
		v.put(7, 0, i18n.T("No tracked repositories · 1 Overview → E Edit → Release tracking"))
		v.help = i18n.T("Esc Back   H Release history   ? Help")
		return
	}
	r := a[min(v.row, len(a)-1)]
	ok := 0
	for _, q := range a {
		if q.Current() {
			ok++
		}
	}
	v.status = pair(f(i18n.T("%d / %d current"), ok, len(a)), i18n.T("Local branches ")+r.Local(), v.w)
	v.put(7, 0, pair(i18n.T("RELEASE STATUS"), r.Release.Target, v.w))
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
	v.put(y, 0, fit(i18n.T("Repository"), 27)+fit(i18n.T("Release"), 18)+fit(i18n.T("Branch"), 18)+fit(i18n.T("Changes"), 23)+i18n.T("Status"))
	if v.w < 105 {
		v.put(y, 0, fit(fit(i18n.T("Repository"), 22)+fit(i18n.T("Release"), 14)+fit(i18n.T("Branch"), 14)+i18n.T("Status"), v.w))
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
		lines[0] += i18n.T(" · record the latest release")
	}
	if r.Problem != "" {
		if len(lines) > 1 {
			lines[1] = r.Problem
		}
		if len(lines) > 2 {
			lines[2] = releaseFact(r)
		}
	} else if r.Count > 0 && r.Last.SHA != "" {
		v.paint(y+1, 2, width(r.Prefix(r.Last.SHA)+" .. "+r.Prefix(r.Tip)), metadata, 0, false)
		lines[0] = f("%s .. %s   /   %s   +%d −%d", r.Prefix(r.Last.SHA), r.Prefix(r.Tip), i18n.Count(r.Files, "file", "files"), r.Plus, r.Minus)
		if len(lines) > 1 {
			lines[1] = dash(v.w - 4)
			for i, c := range r.Changes[:min(len(r.Changes), len(lines)-2)] {
				lines[2+i] = pair(r.Prefix(c.SHA)+"   "+c.Title, v.age(c.At, true), v.w-4)
				v.paint(y+3+i, 2, width(r.Prefix(c.SHA)), metadata, 0, false)
			}
		}
	}
	v.frame(0, y, v.w, r.Title+" · "+r.Release.Target+" → "+r.Local(), lines, border)
	for i, line := range hintLines(i18n.T("[R] Record release")+"    "+i18n.T("[H] Release history")+"    "+i18n.T("[D] Diagnose repository path"), v.w) {
		v.put(v.H-5+i, 0, line)
		v.action(v.H-5+i, i18n.T("[D] Diagnose repository path"), "d")
		v.action(v.H-5+i, i18n.T("[R] Record release"), "r")
		v.action(v.H-5+i, i18n.T("[H] Release history"), "h")
	}
}
func taskBody(p *Project, t Task) []string {
	s := strings.ReplaceAll(t.Body, "\r\n", "\n")
	lines := strings.Split(s, "\n")
	for i, heading := range CriteriaLines(lines) {
		if heading {
			lines[i] = i18n.T("Acceptance criteria")
		} else {
			lines[i] = strings.Replace(lines[i], "- [", "[", 1)
		}
	}
	s = strings.Join(lines, "\n")
	docs := slicesNames(p, t.Resources)
	if len(docs) > 0 {
		s += i18n.T("\n\nResources · ") + strings.Join(docs, ", ")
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
	filter := label(v.taskFilter)
	if v.taskFilter == "" {
		filter = i18n.T("open")
	}
	v.put(7, 0, pair(f(i18n.T("TASKS  %d open"), len(p.Filter(""))), i18n.T("[F] Status: ")+filter+"     "+i18n.T("[N] Create"), v.w))
	v.action(7, "[F]", "f")
	v.action(7, i18n.T("[N] Create"), "n")
	v.help = i18n.T("A Agent") + "    " + i18n.T("K Board    F Filter    N Create    Esc Back    ? Help")
	if n == 0 {
		v.put(10, 0, i18n.T("No tasks · N Create"))
		return
	}
	cols := func(id, name, status, priority, repos string) string {
		if v.w < 100 {
			return fit(id, 16) + fit(name, v.w-34) + status
		}
		return fit(id, 11) + fit(name, 50) + fit(status, 17) + fit(priority, 15) + repos
	}
	v.put(9, 0, "  "+cols("ID", i18n.T("Task"), i18n.T("Status"), i18n.T("Priority"), i18n.T("Repositories")))
	v.put(10, 0, dash(v.w))
	size := min(7, v.H-21)
	start := window(v.row, n, size)
	for i := start; i < min(n, start+size); i++ {
		t := a[i]
		v.table(11+i-start, cols(strings.ToUpper(t.ID), t.Title, label(t.Status), label(t.Priority), strings.Join(t.Repositories, ", ")), i)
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
	v.put(v.H-5, 0, strings.Join([]string{i18n.T("[Enter] Open"), i18n.T("[E] Edit"), i18n.T("[M] Change status")}, "     "))
	v.action(v.H-5, i18n.T("[Enter] Open"), "enter")
	v.action(v.H-5, i18n.T("[E] Edit"), "e")
	v.action(v.H-5, i18n.T("[M] Change status"), "m")
	v.status = pair(id+" · "+label(t.Status), f("%d / %d", v.row+1, n), v.w)
}
func (v *canvas) history(p *Project) {
	a := feed(p, v.source)
	n := len(a)
	month := i18n.Month(v.now.Month(), false)
	v.put(7, 0, pair(i18n.T("PROJECT HISTORY"), month+v.now.Format(" 2006"), v.w))
	x := 0
	for i, s := range sources() {
		s = fit(s, min(width(s), v.w/len(sources())-3))
		if historyOrder[i] == v.source {
			s = "▸ " + s
			v.paint(9, x, width(s), accent, selection, true)
		}
		v.put(9, x, s)
		v.click(x, 9, width(s), 1, "source", i, -1)
		x += width(s) + 2
	}
	v.help = i18n.T("Esc Back    ←→ Source    ↑↓ Event    0 Projects    ! Attention    ? Help")
	if v.source == historyDecisions {
		v.help = i18n.T("N New decision") + "    " + v.help
	}
	if n == 0 {
		v.put(12, 0, i18n.T("No events"))
		return
	}
	cols := func(a, b, c, d string) string { return fit(a, 12) + fit(b, 13) + fit(c, 19) + d }
	v.put(11, 0, "  "+cols(i18n.T("Time"), i18n.T("Source"), i18n.T("Object"), i18n.T("Event")))
	v.put(12, 0, dash(v.w))
	size := min(7, v.H-22)
	start := window(v.row, n, size)
	for i := start; i < min(start+size, n); i++ {
		e := a[i]
		v.table(13+i-start, cols(v.age(e.at, true), strings.ToUpper(sourceName(e.source)), e.obj, e.msg), i)
		v.paint(13+i-start, 2, 12, metadata, 0, false)
	}
	e := a[min(v.row, n-1)]
	y := 15 + size
	if v.H < 32 {
		y -= 2
	}
	lines := make([]string, min(6, v.H-5-y))
	lines[0] = e.detail
	action := i18n.T("object")
	if e.source == "GIT" {
		lines[0] = p.Repo(e.id).Prefix(e.detail) + "   " + e.msg
		v.paint(y+1, 2, width(p.Repo(e.id).Prefix(e.detail)), metadata, 0, false)
		action = i18n.T("commit")
	}
	lines[1] = e.at.In(v.now.Location()).Format("02.01.2006 15:04") + " · " + e.branch
	v.paint(y+2, 2, width(lines[1]), metadata, 0, false)
	if len(lines) > 3 {
		lines[3] = i18n.T("[Enter] Open ") + action
	}
	v.frame(0, y, v.w, sourceName(e.source)+" · "+e.obj, lines, border)
	v.action(y+4, "[Enter]", "enter")
	label := sources()[slices.Index(historyOrder, v.source)]
	if v.source == historyAll {
		label = i18n.T("All sources")
	}
	v.status = pair(label, f("%d / %d", v.row+1, n), v.w)
}
