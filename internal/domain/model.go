package domain

import (
	"fmt"
	"strings"
	"time"
	"unicode"
)

type Doc struct {
	Schema int    `json:"schema"`
	Kind   string `json:"kind"`
	ID     string `json:"id"`
	Body   string `yaml:"-" json:"body,omitempty"`
	Hash   string `yaml:"-" json:"-"`
}
type Workspace struct {
	Doc   `yaml:",inline"`
	Title string
}
type Machine struct {
	Doc   `yaml:",inline"`
	Roots map[string]string
}
type Meta struct {
	Doc     `yaml:",inline"`
	Title   string
	Created time.Time `yaml:"created_at"`
	Updated time.Time `yaml:"updated_at"`
}
type Project struct {
	Meta      `yaml:",inline"`
	Stage     string
	Tags      []string
	Next      string `yaml:"next_step"`
	Repos     []Repo `yaml:"repositories"`
	Resources []Resource
	Tasks     []Task    `yaml:"-"`
	Events    []Event   `yaml:"-"`
	Reasons   []Reason  `yaml:"-"`
	Activity  time.Time `yaml:"-"`
	Invalid   bool      `yaml:"-"`
}
type Task struct {
	Meta                    `yaml:",inline"`
	Project                 string `yaml:"project_id"`
	Status, Priority        string
	Repositories, Resources []string
}
type Policy struct {
	Enabled           bool
	Target, Criterion string
	Initial           string `yaml:",omitempty"`
}
type Repo struct {
	ID, Title, Path, Ref string
	Release              Policy
	Inactive             bool `yaml:",omitempty"`
	Scan                 `yaml:"-"`
}
type Resource struct {
	ID, Title, Type        string
	Path, URL, Vault, Note string `yaml:",omitempty"`
	Inactive               bool   `yaml:",omitempty"`
	Address, Problem       string `yaml:"-"`
}
type Commit struct {
	SHA, Title, Abbrev string
	At                 time.Time
}
type Scan struct {
	BaseAbbrev                                                    string
	Dir, Branch, Head, Tip, State, Problem                        string
	Staged, Unstaged, Untracked, Dirty, Count, Files, Plus, Minus int
	Log, Changes                                                  []Commit
	Last                                                          Event
}
type Event struct {
	Doc       `yaml:",inline"`
	Project   string    `yaml:"project_id" json:"project_id"`
	Repo      string    `yaml:"repo_id,omitempty" json:"repo_id,omitempty"`
	Target    string    `yaml:",omitempty" json:"target,omitempty"`
	Criterion string    `yaml:",omitempty" json:"criterion,omitempty"`
	Version   string    `yaml:",omitempty" json:"version,omitempty"`
	SHA       string    `yaml:",omitempty" json:"sha,omitempty"`
	Source    string    `yaml:",omitempty" json:"source,omitempty"`
	Evidence  string    `yaml:",omitempty" json:"evidence,omitempty"`
	Released  time.Time `yaml:"released_at,omitempty" json:"released_at"`
	Recorded  time.Time `yaml:"recorded_at" json:"recorded_at"`
	ReleaseID string    `yaml:"release_id,omitempty" json:"release_id,omitempty"`
	Reason    string    `yaml:",omitempty" json:"reason,omitempty"`
}
type Reason struct {
	Code     string         `json:"code"`
	Severity string         `json:"severity"`
	Project  string         `json:"project_id"`
	Repo     string         `json:"repo_id,omitempty"`
	Resource string         `json:"resource_id,omitempty"`
	Message  string         `json:"message"`
	Action   string         `json:"action"`
	Facts    map[string]any `json:"facts"`
	Short    string         `json:"short"`
}
type Catalog struct {
	Workspace
	Machine     Machine
	Projects    []*Project
	Diagnostics []string
	Checked     time.Time
	Missing     bool
}

func (c Catalog) Find(id string) *Project {
	for _, p := range c.Projects {
		if p.ID == id {
			return p
		}
	}
	return nil
}
func (p *Project) Repo(id string) *Repo {
	for i, r := range p.Repos {
		if r.ID == id {
			return &p.Repos[i]
		}
	}
	return nil
}
func (p *Project) Active() []Repo {
	var a []Repo
	for _, r := range p.Repos {
		if !r.Inactive {
			a = append(a, r)
		}
	}
	return a
}
func (p *Project) Docs() []Resource {
	var a []Resource
	for _, r := range p.Resources {
		if !r.Inactive {
			a = append(a, r)
		}
	}
	return a
}
func (p *Project) Filter(f string) []Task {
	var a []Task
	for _, t := range p.Tasks {
		if f == "all" || f == t.Status || f == "" && (t.Status == "todo" || t.Status == "doing" || t.Status == "review") {
			a = append(a, t)
		}
	}
	return a
}
func (r Repo) Local() string { return strings.TrimPrefix(r.Ref, "refs/heads/") }
func (r Repo) Current() bool { return r.State == "current" || r.State == "equivalent" }
func (r Repo) Pending() bool { return r.State == "pending" || r.State == "first_pending" }
func Short(s string) string  { return s[:min(7, len(s))] }
func (r Repo) Prefix(sha string) string {
	if sha == r.Last.SHA && r.BaseAbbrev != "" {
		return r.BaseAbbrev
	}
	for _, log := range [][]Commit{r.Log, r.Changes} {
		for _, c := range log {
			if c.SHA == sha && c.Abbrev != "" {
				return c.Abbrev
			}
		}
	}
	return Short(sha)
}
func Safe(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.In(r, unicode.Bidi_Control) {
			return ' '
		}
		return r
	}, strings.ToValidUTF8(s, "�"))
}
func Number(n int, a, b, c string) string {
	word := c
	if n%100 < 11 || n%100 > 14 {
		switch n % 10 {
		case 1:
			word = a
		case 2, 3, 4:
			word = b
		}
	}
	return fmt.Sprintf("%d %s", n, word)
}
func Commits(n int) string { return Number(n, "коммит", "коммита", "коммитов") }
func (p *Project) Voided(id string) bool {
	for _, e := range p.Events {
		if e.ReleaseID == id && e.Kind == "release_void" {
			return true
		}
	}
	return false
}
func (p *Project) Latest(r Repo) (last Event, conflict bool) {
	for _, e := range p.Events {
		if e.Kind != "release" || e.Repo != r.ID || e.Target != r.Release.Target || e.Criterion != r.Release.Criterion || p.Voided(e.ID) {
			continue
		}
		if e.Released.After(last.Released) {
			last = e
			conflict = false
		} else if e.Released.Equal(last.Released) && e.SHA != last.SHA {
			conflict = true
		}
	}
	return
}
func (p *Project) Explain() {
	p.Reasons = []Reason{}
	repos := p.Active()
	for _, r := range repos {
		add := func(code, summary, msg, action string) {
			p.Reasons = append(p.Reasons, Reason{Code: code, Project: p.ID, Repo: r.ID, Severity: "warning", Short: summary, Message: msg, Action: action, Facts: map[string]any{"target": r.Release.Target, "ref": r.Ref, "released": r.Last.SHA, "tip": r.Tip, "commits": r.Count, "files": r.Files, "dirty": r.Dirty, "version": r.Last.Version}})
		}
		if r.Pending() {
			code, summary := "RELEASE_PENDING", "↑ "+r.Title+": "+Commits(r.Count)
			if r.State == "first_pending" {
				code = "FIRST_RELEASE_PENDING"
				summary = "↑ " + r.Title + ": первый выпуск"
			}
			var done []string
			for _, other := range repos {
				if other.Current() && other.Release.Target == r.Release.Target {
					done = append(done, other.Title+" "+other.Last.Version+" выпущен")
				}
			}
			msg := fmt.Sprintf("%s ожидает выпуска, %s → %s · %s · %d файлов", r.Title, r.Last.SHA, r.Tip, Commits(r.Count), r.Files)
			if r.State == "first_pending" {
				msg = fmt.Sprintf("%s ожидает первого выпуска · %s · %s", r.Title, r.Tip, Commits(r.Count))
			}
			if len(done) > 0 {
				code = "PARTIAL_RELEASE"
				summary = "! Выпуск неполный"
				msg = strings.Join(done, ". ") + ". " + msg
			}
			add(code, summary, msg, "Сверить изменения и зафиксировать фактический выпуск")
		} else if r.Problem != "" || r.State == "unknown" || r.State == "ref_behind" || r.State == "diverged" {
			code := "RELEASE_UNKNOWN"
			msg := "Нет данных о выпуске"
			if r.Problem != "" {
				code = "SCAN_FAILED"
				msg = r.Problem
			} else if r.State == "ref_behind" {
				code = "REF_BEHIND"
				msg = "Ветка позади выпуска"
			} else if r.State == "diverged" {
				code = "HISTORY_DIVERGED"
				msg = "Истории разошлись"
			}
			add(code, "? "+r.Title+": "+msg, r.Title+": "+msg, "Проверить путь, локальную ветку и историю выпусков")
		}
		if r.Dirty > 0 {
			add("WORKTREE_DIRTY", "~ "+Number(r.Dirty, "изменённый файл", "изменённых файла", "изменённых файлов"), fmt.Sprintf("%s: локальные изменения вне HEAD · staged %d, unstaged %d, untracked %d", r.Title, r.Staged, r.Unstaged, r.Untracked), "Проверить рабочую копию")
		}
	}
	for _, d := range p.Docs() {
		if d.Problem != "" {
			p.Reasons = append(p.Reasons, Reason{Code: "RESOURCE_MISSING", Severity: "warning", Project: p.ID, Resource: d.ID, Short: "? " + d.Title, Message: d.Title + ": " + d.Problem, Action: "Проверить путь и корни", Facts: map[string]any{"path": d.Path}})
		}
	}
}
