package domain

import (
	"cmp"
	"fmt"
	"github.com/procris/ProjectHub/internal/i18n"
	"io/fs"
	"slices"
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
type Settings struct {
	ManualCopy     bool   `yaml:"manual_copy,omitempty"`
	Notifications  Alerts `yaml:"notifications,omitempty"`
	Doc            `yaml:",inline"`
	Language       string
	Theme          string
	View           string
	RefreshSeconds int `yaml:"refresh_seconds"`
}
type Alerts struct {
	Desktop     bool
	MuteInApp   bool `yaml:"mute_in_app"`
	Targets     string
	SnoozeUntil time.Time `yaml:"snooze_until"`
	QuietStart  int       `yaml:"quiet_start"`
	QuietEnd    int       `yaml:"quiet_end"`
	RepeatHours int       `yaml:"repeat_hours"`
}

func DefaultSettings() Settings {
	return Settings{Doc: Doc{Schema: 1, Kind: "settings", ID: "app"}, Language: "en", Theme: "dark", View: "list", RefreshSeconds: 60}
}

type Machine struct {
	DocumentGrants map[string]string `yaml:"document_grants,omitempty"`
	ResumeDays     *int              `yaml:"resume_days,omitempty"`
	Doc            `yaml:",inline"`
	Roots          map[string]string
}
type Meta struct {
	Doc     `yaml:",inline"`
	Title   string
	Created time.Time `yaml:"created_at"`
	Updated time.Time `yaml:"updated_at"`
}
type Project struct {
	Batches       []BatchView      `yaml:"-" json:"-"`
	Endpoints     []Environment    `yaml:"-" json:"-"`
	Starters      []Starter        `yaml:"-" json:"-"`
	Uses, UsedBy  []*Relationship  `yaml:"-" json:"-"`
	LinkProblems  []string         `yaml:"-" json:"-"`
	Campaigns     []CampaignView   `yaml:"-"`
	Jobs          []Job            `yaml:"-"`
	Streams       []Repo           `yaml:"-"`
	Commands      []CommandSummary `yaml:"-"`
	Runs          []AgentRun       `yaml:"-"`
	Decisions     []Decision       `yaml:"-"`
	Origin        string           `yaml:"origin,omitempty"`
	Meta          `yaml:",inline"`
	Stage         string
	Tags          []string
	Next          string `yaml:"next_step"`
	Repos         []Repo `yaml:"repositories"`
	Resources     []Resource
	Tasks         []Task    `yaml:"-"`
	Changes       []Change  `yaml:"-"`
	Events        []Event   `yaml:"-"`
	Reasons       []Reason  `yaml:"-"`
	HiddenReasons []Reason  `yaml:"-" json:"-"`
	Activity      time.Time `yaml:"-"`
	Invalid       bool      `yaml:"-"`
}
type AgentRun struct {
	Doc                `yaml:",inline"`
	Project            string `yaml:"project_id"`
	Task               string `yaml:"task_id"`
	Repo               string `yaml:"repo_id"`
	Tool, Mode, Status string
	Start              time.Time `yaml:"started_at"`
	End                time.Time `yaml:"ended_at,omitempty"`
	Before             string    `yaml:"head_before,omitempty"`
	After              string    `yaml:"head_after,omitempty"`
	DirtyBefore        int       `yaml:"dirty_before"`
	DirtyAfter         int       `yaml:"dirty_after"`
	Exit               *int      `yaml:"exit_code,omitempty"`
	Session            string    `yaml:"session_id,omitempty"`
}
type Decision struct {
	Doc                                                 `yaml:",inline"`
	Project                                             string `yaml:"project_id"`
	Title, Context, Alternatives, Outcome, Consequences string
	Recorded                                            time.Time `yaml:"recorded_at"`
	Task                                                string    `yaml:"task_id,omitempty"`
	Repo                                                string    `yaml:"repo_id,omitempty"`
	Resource                                            string    `yaml:"resource_id,omitempty"`
	Supersedes                                          string    `yaml:",omitempty"`
}

func (p *Project) Decision(id string) *Decision {
	for i := range p.Decisions {
		if p.Decisions[i].ID == id {
			return &p.Decisions[i]
		}
	}
	return nil
}

type Task struct {
	Batch                   string `yaml:"batch_id,omitempty" json:"batch_id,omitempty"`
	Meta                    `yaml:",inline"`
	Project                 string `yaml:"project_id"`
	Status, Priority        string
	Rank                    int64     `yaml:"rank,omitempty"`
	Origin                  string    `yaml:"origin,omitempty"`
	Due                     time.Time `yaml:"due_at,omitempty"`
	Remind                  time.Time `yaml:"remind_at,omitempty"`
	Dismissed               time.Time `yaml:"dismissed_at,omitempty"`
	Snooze                  time.Time `yaml:"snooze_until,omitempty"`
	DueDismissed            time.Time `yaml:"due_dismissed_at,omitempty"`
	DueSnooze               time.Time `yaml:"due_snooze_until,omitempty"`
	Repositories, Resources []string
}
type Change struct {
	PreviousUpdate  time.Time `yaml:"previous_update,omitempty"`
	Doc             `yaml:",inline"`
	Project         string `yaml:"project_id"`
	Task            string `yaml:"task_id"`
	From, To, Actor string
	Recorded        time.Time `yaml:"recorded_at"`
}

var Columns = []string{"idea", "todo", "doing", "review", "done"}

func (p *Project) Task(id string) *Task {
	for i := range p.Tasks {
		if p.Tasks[i].ID == id {
			return &p.Tasks[i]
		}
	}
	return nil
}

type Policy struct {
	Enabled           bool
	Target, Criterion string
	Initial           string `yaml:",omitempty"`
}
type Repo struct {
	Components           []Component   `yaml:"components,omitempty"`
	Component            Component     `yaml:"-"`
	Commands             CommandPolicy `yaml:"commands,omitempty"`
	ID, Title, Path, Ref string
	Unversioned          bool `yaml:"unversioned,omitempty"`
	Release              Policy
	Inactive             bool `yaml:",omitempty"`
	Scan                 `yaml:"-"`
}

func (r Repo) WithoutGit() bool { return r.Unversioned || r.NoGit }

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
type FileChange struct {
	Kind, Old, Path, Base, Tip               string
	Tracked, Staged, Unstaged, Binary, Stats bool
	Plus, Minus                              int
}
type Scan struct {
	WorktreeKey                                                   string   `json:"-"`
	NoGit                                                         bool     `json:"-"`
	UnstagedPaths                                                 []string `json:"-"`
	StatusOK, Empty                                               bool     `json:"-"`
	Conflicts                                                     int      `json:"-"`
	Paths                                                         []FileChange
	BaseAbbrev                                                    string
	Dir, Branch, Head, Tip, State, Problem                        string
	Staged, Unstaged, Untracked, Dirty, Count, Files, Plus, Minus int
	Log, Changes                                                  []Commit
	Last                                                          Event
}
type Event struct {
	PreviewRoot fs.FileInfo `yaml:"-" json:"-"`
	Preview     string      `yaml:"-" json:"-"`
	Component   string      `yaml:"component_id,omitempty" json:"component_id,omitempty"`
	Artifact    string      `yaml:"artifact,omitempty" json:"artifact,omitempty"`
	Campaign    string      `yaml:"campaign_id,omitempty" json:"campaign_id,omitempty"`
	Item        string      `yaml:"item_id,omitempty" json:"item_id,omitempty"`
	Attempt     string      `yaml:"attempt_id,omitempty" json:"attempt_id,omitempty"`
	Report      string      `yaml:"report_id,omitempty" json:"report_id,omitempty"`
	Rollback    string      `yaml:"rollback_of,omitempty" json:"rollback_of,omitempty"`
	Doc         `yaml:",inline"`
	Project     string    `yaml:"project_id" json:"project_id"`
	Repo        string    `yaml:"repo_id,omitempty" json:"repo_id,omitempty"`
	Target      string    `yaml:",omitempty" json:"target,omitempty"`
	Criterion   string    `yaml:",omitempty" json:"criterion,omitempty"`
	Version     string    `yaml:",omitempty" json:"version,omitempty"`
	SHA         string    `yaml:",omitempty" json:"sha,omitempty"`
	Source      string    `yaml:",omitempty" json:"source,omitempty"`
	Evidence    string    `yaml:",omitempty" json:"evidence,omitempty"`
	Released    time.Time `yaml:"released_at,omitempty" json:"released_at"`
	Recorded    time.Time `yaml:"recorded_at" json:"recorded_at"`
	ReleaseID   string    `yaml:"release_id,omitempty" json:"release_id,omitempty"`
	Reason      string    `yaml:",omitempty" json:"reason,omitempty"`
}
type Reason struct {
	Revision string         `json:"-"`
	Task     string         `json:"task_id,omitempty"`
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
	Warnings               WarningPreferences `json:"-"`
	HiddenWorkspaceReasons []Reason           `json:"-"`
	WorkspaceReasons       []Reason           `json:"-"`
	Comparisons            int
	Inbox                  []Idea
	Workspace
	Machine     Machine
	Projects    []*Project
	Diagnostics []string
	Checked     time.Time
	Missing     bool
}
type Idea struct {
	Meta      `yaml:",inline"`
	State     string
	Project   string `yaml:"project_id,omitempty"`
	Task      string `yaml:"task_id,omitempty"`
	Operation string `yaml:"operation_id,omitempty"`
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
	slices.SortFunc(a, func(x, y Task) int {
		return cmp.Or(cmp.Compare(x.Rank, y.Rank), x.Created.Compare(y.Created), strings.Compare(x.ID, y.ID))
	})
	return a
}
func (r Repo) Local() string { return strings.TrimPrefix(r.Ref, "refs/heads/") }
func (r Repo) Current() bool { return r.State == "current" || r.State == "equivalent" }
func (r Repo) Pending() bool { return r.State == "pending" || r.State == "first_pending" }
func Short(s string) string  { return s[:min(7, len(s))] }
func (r Repo) Prefix(sha string) string {
	return GitPrefixes(slices.Concat(r.Log, r.Changes, []Commit{
		{SHA: sha}, {SHA: r.Head}, {SHA: r.Tip}, {SHA: r.Last.SHA, Abbrev: r.BaseAbbrev},
	}))[sha]
}
func Safe(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.In(r, unicode.Bidi_Control) {
			return ' '
		}
		return r
	}, strings.ToValidUTF8(s, "�"))
}
func Commits(n int) string { return i18n.Count(n, "commit", "commits") }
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
		if e.Kind != "release" || e.Repo != r.ID || DefaultComponent(e.Component) != DefaultComponent(r.Component.ID) || e.Target != r.Release.Target || e.Criterion != r.Release.Criterion || p.Voided(e.ID) {
			continue
		}
		if e.Released.After(last.Released) {
			last = e
			conflict = false
		} else if e.Released.Equal(last.Released) && (e.SHA != last.SHA || e.Artifact != last.Artifact) {
			conflict = true
		}
	}
	return
}
func (p *Project) Explain() {
	p.Reasons = []Reason{}
	repos := p.DeliveryRepos()
	dirty := map[string]bool{}
	for _, r := range repos {
		add := func(code, summary, msg, action string) {
			p.Reasons = append(p.Reasons, Reason{Code: code, Project: p.ID, Repo: r.ID, Severity: "warning", Short: summary, Message: msg, Action: action, Facts: map[string]any{"target": r.Release.Target, "ref": r.Ref, "released": r.Last.SHA, "tip": r.Tip, "commits": r.Count, "files": r.Files, "dirty": r.Dirty, "version": r.Last.Version}})
			reason := &p.Reasons[len(p.Reasons)-1]
			reason.Facts["component_id"] = DefaultComponent(r.Component.ID)
			reason.Facts["criterion"] = r.Release.Criterion
			if len(r.Components) > 0 {
				reason.Message = r.Release.Target + " · " + reason.Message
			}
		}
		if r.Pending() {
			code, summary := "RELEASE_PENDING", "↑ "+r.Title+": "+Commits(r.Count)
			if r.State == "first_pending" {
				code = "FIRST_RELEASE_PENDING"
				summary = "↑ " + r.Title + i18n.T(": first release")
			}
			var done []string
			for _, other := range repos {
				if other.Current() && other.Release.Target == r.Release.Target {
					done = append(done, fmt.Sprintf(i18n.T("%s released"), other.Title+" "+other.Last.Version))
				}
			}
			msg := fmt.Sprintf(i18n.T("%s awaits release, %s → %s · %s · %s"), r.Title, r.Last.SHA, r.Tip, Commits(r.Count), i18n.Count(r.Files, "file", "files"))
			if r.State == "first_pending" {
				msg = fmt.Sprintf(i18n.T("%s awaits its first release · %s · %s"), r.Title, r.Tip, Commits(r.Count))
			}
			if len(done) > 0 {
				code = "PARTIAL_RELEASE"
				summary = i18n.T("! Mixed release state")
				msg = strings.Join(done, ". ") + ". " + msg
			}
			add(code, summary, msg, i18n.T("Review changes and record the actual release"))
		} else if r.Problem != "" || r.State == "unknown" || r.State == "ref_behind" || r.State == "diverged" {
			code := "RELEASE_UNKNOWN"
			msg := i18n.T("No release data")
			if r.Problem != "" {
				code = "SCAN_FAILED"
				msg = r.Problem
			} else if r.State == "ref_behind" {
				code = "REF_BEHIND"
				msg = i18n.T("Branch is behind the release")
			} else if r.State == "diverged" {
				code = "HISTORY_DIVERGED"
				msg = i18n.T("Histories have diverged")
			}
			add(code, "? "+r.Title+": "+msg, r.Title+": "+msg, i18n.T("Check the path, local branch and release history"))
		}
		if r.Dirty > 0 && !dirty[r.ID] {
			dirty[r.ID] = true
			add("WORKTREE_DIRTY", "~ "+i18n.Count(r.Dirty, "changed file", "changed files"), fmt.Sprintf(i18n.T("%s: local changes outside HEAD · staged %d, unstaged %d, untracked %d"), r.Title, r.Staged, r.Unstaged, r.Untracked), i18n.T("Check the working tree"))
			p.Reasons[len(p.Reasons)-1].Revision = r.WorktreeKey
		}
	}
	for _, d := range p.Docs() {
		if d.Problem != "" {
			p.Reasons = append(p.Reasons, Reason{Code: "RESOURCE_MISSING", Severity: "warning", Project: p.ID, Resource: d.ID, Short: "? " + d.Title, Message: d.Title + ": " + d.Problem, Action: i18n.T("Check the path and roots"), Facts: map[string]any{"path": d.Path}})
		}
	}
}
