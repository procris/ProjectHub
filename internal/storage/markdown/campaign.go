package markdown

import (
	"cmp"
	"errors"
	. "github.com/procris/ProjectHub/internal/domain"
	"go.yaml.in/yaml/v3"
	"io/fs"
	"os"
	"slices"
	"strings"
)

var badCoord = errors.New("INVALID_COORDINATION_RECORD")

type Ledger struct {
	Project  *Project
	Plans    []CampaignView
	Jobs     []Job
	Problems []string
	root     *os.Root
}

func (l *Ledger) Find(id string) *CampaignView {
	for i := range l.Plans {
		if l.Plans[i].Plan.ID == id {
			return &l.Plans[i]
		}
	}
	return nil
}
func safeCoord(root *os.Root, path string) bool {
	prefix := ""
	for _, part := range strings.Split(path, "/") {
		if !ID(strings.TrimSuffix(part, ".md")) {
			return false
		}
		prefix += part
		f, e := root.Lstat(prefix)
		if e != nil && !os.IsNotExist(e) || e == nil && f.Mode()&os.ModeSymlink != 0 {
			return false
		}
		prefix += "/"
	}
	return true
}
func (l *Ledger) list(dir string) []string {
	var names []string
	if !safeCoord(l.root, dir) {
		l.Problems = append(l.Problems, "INVALID_PATH")
		return nil
	}
	files, e := fs.ReadDir(l.root.FS(), dir)
	if e != nil && !os.IsNotExist(e) {
		l.Problems = append(l.Problems, "UNREADABLE_LEDGER")
	}
	for _, f := range files {
		if f.IsDir() || strings.HasSuffix(f.Name(), ".md") || f.Type()&os.ModeSymlink != 0 {
			names = append(names, f.Name())
		}
	}
	return names
}
func (l *Ledger) read(path, id, kind string, d *Doc, v any) bool {
	if !ID(id) || !safeCoord(l.root, path) || read(l.root, path, id, d, v) != nil || d.Kind != kind || d.Schema != 1 {
		l.Problems = append(l.Problems, "INVALID_RECORD:"+Safe(path))
		return false
	}
	return true
}
func (s Store) Ledger(p *Project) *Ledger {
	l := &Ledger{Project: p}
	root, e := os.OpenRoot(s.Home)
	if e != nil {
		l.Problems = append(l.Problems, "UNREADABLE_LEDGER")
		return l
	}
	defer root.Close()
	l.root = root
	base := "projects/" + p.ID + "/campaigns"
	for _, id := range l.list(base) {
		dir := base + "/" + id
		var c Campaign
		if !l.read(dir+"/plan.md", id, "release_plan", &c.Doc, &c) {
			continue
		}
		if c.Project != p.ID || !validPlan(c) {
			l.Problems = append(l.Problems, "INVALID_PLAN:"+id)
			continue
		}
		v := CampaignView{Plan: c}
		for _, name := range l.list(dir + "/events") {
			var ev Observation
			if !l.read(dir+"/events/"+name, strings.TrimSuffix(name, ".md"), "release_observation", &ev.Doc, &ev) {
				continue
			}
			if !validObservation(c, ev) {
				l.Problems = append(l.Problems, "INVALID_OBSERVATION:"+id)
				continue
			}
			v.Events = append(v.Events, ev)
		}
		slices.SortFunc(v.Events, func(a, b Observation) int { return cmp.Compare(a.Sequence, b.Sequence) })
		for i, ev := range v.Events {
			if ev.Sequence != i+1 {
				l.Problems = append(l.Problems, "EVENT_GAP:"+id)
			}
		}
		l.Plans = append(l.Plans, v)
	}
	for _, id := range l.list("jobs") {
		var j Job
		if !l.read("jobs/"+id+"/job.md", id, "release_job", &j.Doc, &j) {
			continue
		}
		if j.Project == p.ID {
			if !ID(j.Repo) || !SHA(j.SHA) {
				l.Problems = append(l.Problems, "INVALID_JOB:"+id)
				continue
			}
			l.Jobs = append(l.Jobs, j)
		}
	}
	return l
}
func validPlan(c Campaign) bool {
	if !ID(c.ID) || !ID(c.Project) || len(c.Items) == 0 || c.Fingerprint != c.Seal() {
		return false
	}
	seen := map[string]bool{}
	for _, it := range c.Items {
		if it.Project != c.Project || it.Target != c.Target || !it.Valid() || !ID(it.ID) || seen[it.ID] || seen[it.Key()] || !SHA(it.SHA) {
			return false
		}
		seen[it.ID] = true
		seen[it.Key()] = true
	}
	return true
}
func validObservation(c Campaign, v Observation) bool {
	if !ID(v.ID) || v.Project != c.Project || v.Campaign != c.ID || v.Sequence <= 0 || v.Received.IsZero() {
		return false
	}
	if v.Action == "cancel" {
		return v.Reason != ""
	}
	if v.Action == "report" && (!ID(v.External) || !ID(v.Source) || v.Occurred.IsZero() || v.Evidence != CleanEvidence(v.Evidence) || !slices.Contains([]string{"started", "failed", "success", "cancelled"}, v.Result) || v.Result == "success" && (!SHA(v.SHA) || v.Version == "" || v.Evidence == "")) {
		return false
	}
	if v.Action == "confirm" && (!ID(v.Fact) || !ID(v.Report) || !SHA(v.SHA) || v.Released.IsZero() || v.Source != "verified" && v.Source != "manual") {
		return false
	}
	for _, it := range c.Items {
		if it.ID == v.Item && it.Stream == v.Stream {
			switch v.Action {
			case "start", "report", "process", "confirm", "linked", "launch":
				return ID(v.Attempt)
			case "skip", "supersede", "reconciled":
				return v.Reason != ""
			}
		}
	}
	return false
}

// Coordinate serializes comparisons and appends only. Callers must do Git
// inspection, process execution and user interaction outside the transaction.
func (s Store) Coordinate(id string, fn func(*Ledger) error) error {
	if !ID(id) {
		return badCoord
	}
	return s.locked(func(root *os.Root) error {
		p := s.Load().Find(id)
		if p == nil || p.Invalid {
			return badCoord
		}
		l := s.Ledger(p)
		if len(l.Problems) > 0 {
			return badCoord
		}
		l.root = root
		return fn(l)
	})
}
func (l *Ledger) put(path string, d Doc, v any) error {
	if !safeCoord(l.root, path) || !ID(d.ID) || d.Schema != 1 {
		return badCoord
	}
	var node yaml.Node
	if e := node.Encode(v); e != nil {
		return e
	}
	nl := "\n"
	if d.Hash != "" {
		b, e := l.root.ReadFile(path)
		if e != nil || hash(b) != d.Hash {
			return conflict()
		}
		old, _, sep, e := parse(b)
		if e != nil {
			return e
		}
		nl = sep
		merge(&node, old, "")
	}
	b, e := yaml.Marshal(&node)
	if e != nil {
		return e
	}
	return (mutation{path, d.Hash, "---" + nl + strings.ReplaceAll(string(b), "\n", nl) + "---" + nl + d.Body}).apply(l.root)
}
func (l *Ledger) Freeze(c Campaign) error {
	if !validPlan(c) || c.Kind != "release_plan" || c.Hash != "" || c.Project != l.Project.ID {
		return badCoord
	}
	return l.put("projects/"+c.Project+"/campaigns/"+c.ID+"/plan.md", c.Doc, c)
}
func (l *Ledger) Observe(ev Observation) error {
	v := l.Find(ev.Campaign)
	if v == nil {
		return badCoord
	}
	ev.Sequence = len(v.Events) + 1
	if ev.Kind != "release_observation" || ev.Hash != "" || !validObservation(v.Plan, ev) {
		return badCoord
	}
	return l.put("projects/"+ev.Project+"/campaigns/"+ev.Campaign+"/events/"+ev.ID+".md", ev.Doc, ev)
}
func (l *Ledger) Confirm(ev Event) error {
	v := l.Find(ev.Campaign)
	if v == nil || ev.Project != l.Project.ID || !ID(ev.ID) || ev.Hash != "" || ev.Kind != "release" {
		return badCoord
	}
	path := "projects/" + ev.Project + "/releases/" + ev.ID + ".md"
	if !safeCoord(l.root, path) {
		return badCoord
	}
	for _, op := range v.Events {
		if op.Action == "confirm" && op.Fact == ev.ID && op.Item == ev.Item && op.Attempt == ev.Attempt && op.Stream.Matches(ev) && op.SHA == ev.SHA && op.Report == ev.Report && op.Source == ev.Source {
			return write(l.root, path, ev.Doc, &ev)
		}
	}
	return badCoord
}
func (l *Ledger) SaveJob(j Job) error {
	if j.Kind != "release_job" || j.Project != l.Project.ID || !ID(j.ID) || l.Project.Repo(j.Repo) == nil || !SHA(j.SHA) {
		return badCoord
	}
	return l.put("jobs/"+j.ID+"/job.md", j.Doc, j)
}
