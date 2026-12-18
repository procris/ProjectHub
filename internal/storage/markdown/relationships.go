package markdown

import (
	"cmp"
	"errors"
	"fmt"
	. "github.com/procris/ProjectHub/internal/domain"
	"os"
	"slices"
	"strings"
	"time"
)

func linkPath(l Link) string { return "projects/" + l.Consumer + "/links/" + l.ID + ".md" }
func factPath(f LinkFact) string {
	return "projects/" + f.Consumer + "/link-events/" + f.LinkID + "/" + f.ID + ".md"
}
func loadRelationships(root *os.Root, c *Catalog) {
	ids := map[string]*Project{}
	for _, p := range c.Projects {
		l := Ledger{root: root}
		base := "projects/" + p.ID + "/"
		for _, name := range l.list(base + "links") {
			path := base + "links/" + name
			var link Link
			if !l.read(path, strings.TrimSuffix(name, ".md"), "relationship", &link.Doc, &link) {
				continue
			}
			if path != linkPath(link) || link.Consumer != p.ID || ids[link.ID] != nil {
				l.Problems = append(l.Problems, "INVALID_LINK:"+Safe(path))
				continue
			}
			ids[link.ID] = p
			var facts []LinkFact
			dir := base + "link-events/" + link.ID
			before := len(l.Problems)
			for _, file := range l.list(dir) {
				var f LinkFact
				if l.read(dir+"/"+file, strings.TrimSuffix(file, ".md"), "link_event", &f.Doc, &f) {
					facts = append(facts, f)
				}
			}
			slices.SortFunc(facts, func(x, y LinkFact) int { return cmp.Compare(x.Sequence, y.Sequence) })
			v := Fold(link, facts)
			if v == nil || len(l.Problems) > before {
				l.Problems = append(l.Problems, "INVALID_LINK_HISTORY:"+path)
				continue
			}
			p.Uses = append(p.Uses, v)
			if source := c.Find(link.Source); source != nil {
				source.UsedBy = append(source.UsedBy, v)
			}
		}
		for _, file := range l.list(base + "starters") {
			id := strings.TrimSuffix(file, ".md")
			var plan Starter
			var brief Brief
			if !l.read(base+"starters/"+file, id, "starter", &plan.Doc, &plan) || !l.read(base+"briefs/"+file, id, "starter_brief", &brief.Doc, &brief) {
				continue
			}
			if plan.Project != p.ID || brief.Project != p.ID || brief.Fingerprint != plan.Fingerprint {
				l.Problems = append(l.Problems, "INVALID_STARTER:"+id)
				continue
			}
			plan.Brief = brief.Body
			p.Starters = append(p.Starters, plan)
		}
		p.LinkProblems = l.Problems
		c.Diagnostics = append(c.Diagnostics, l.Problems...)
	}
}
func (s Store) PublishStarter(p Project, plan Starter) error {
	return s.locked(func(root *os.Root) error {
		if !plan.Valid() || plan.Project != p.ID || plan.Title != p.Title || !ID(plan.ID) || p.Hash != "" {
			return conflict()
		}
		c := s.Load()
		if existing := c.Find(p.ID); existing != nil {
			if prior := existing.Starter(plan.ID); prior != nil && prior.Fingerprint == plan.Fingerprint {
				return nil
			}
			return conflict()
		}
		for _, q := range c.Projects {
			if strings.EqualFold(strings.TrimSpace(q.Title), strings.TrimSpace(p.Title)) {
				return errors.New("DUPLICATE_PROJECT")
			}
		}
		var b batch
		if err := s.stageStarter(root, &b, c, p, plan); err != nil {
			return err
		}
		return b.commit(root)
	})
}
func (s Store) stageStarter(root *os.Root, b *batch, c Catalog, p Project, plan Starter) error {
	base := "projects/" + p.ID + "/"
	seen := map[string]bool{}
	for _, in := range plan.Inputs {
		if seen[in.ID] || !endpoints(c, &p, in.Link) {
			return conflict()
		}
		seen[in.ID] = true
		for _, q := range c.Projects {
			if q.Relationship(in.ID) != nil {
				return conflict()
			}
		}
		if e := stageLink(root, b, in.Link, nil, s.Machine, plan.ID); e != nil {
			return e
		}
	}
	brief := Brief{Doc: Doc{ID: plan.ID, Schema: 1, Kind: "starter_brief", Body: plan.Brief}, Project: p.ID, Fingerprint: plan.Fingerprint}
	if e := b.prepare(root, base+"starters/"+plan.ID+".md", plan.Doc, &plan); e != nil {
		return e
	}
	if e := b.prepare(root, base+"briefs/"+plan.ID+".md", brief.Doc, &brief); e != nil {
		return e
	}
	if e := b.prepare(root, base+"project.md", p.Doc, &p); e != nil {
		return e
	}
	for _, op := range *b {
		if !safeCoord(root, op.Path) {
			return conflict()
		}
	}
	return nil
}
func stageLink(root *os.Root, b *batch, l Link, prior *Relationship, actor, starter string) error {
	f := LinkFact{Doc: Fresh("link_event"), Consumer: l.Consumer, LinkID: l.ID, Actor: actor, At: l.Updated.UTC(), Revision: l.Initial, Release: l.InitialRelease, Sequence: 1, Generation: l.Generation, Action: "define", Definition: &l, Starter: starter, Rationale: l.Body}
	if prior != nil {
		f.Previous = prior.Head
		f.Sequence = len(prior.Facts) + 1
		if prior.Head == "" {
			old := prior.Link
			seed := LinkFact{Doc: Fresh("link_event"), Consumer: l.Consumer, LinkID: l.ID, Actor: actor, At: old.Created, Revision: old.Initial, Release: old.InitialRelease, Sequence: 1, Generation: 1, Action: "define", Definition: &old}
			if e := b.prepare(root, factPath(seed), seed.Doc, &seed); e != nil {
				return e
			}
			f.Previous = seed.ID
			f.Sequence++
		}
		if l.Generation == prior.Generation {
			f.Action = "edit"
			f.Definition = nil
			if l.Active != prior.Active {
				if l.Active {
					f.Action = "restore"
				} else {
					f.Action = "archive"
				}
			}
		}
	}
	if !safeCoord(root, linkPath(l)) || !safeCoord(root, factPath(f)) {
		return conflict()
	}
	if e := b.prepare(root, factPath(f), f.Doc, &f); e != nil {
		return e
	}
	return b.prepare(root, linkPath(l), l.Doc, &l)
}
func endpoints(c Catalog, p *Project, l Link) bool {
	src := c.Find(l.Source)
	if src == nil || src.Stage == "archived" || p.ID != l.Consumer {
		return false
	}
	if l.DestinationRepo != "" {
		if r := p.Repo(l.DestinationRepo); r == nil || r.Inactive {
			return false
		}
	}
	if l.Repo != "" {
		if r := src.Repo(l.Repo); r == nil || r.Inactive {
			return false
		}
	}
	return l.Resource == "" || slices.ContainsFunc(src.Docs(), func(d Resource) bool { return d.ID == l.Resource })
}
func (s Store) SaveLink(l Link, head string) error {
	return s.locked(func(root *os.Root) error {
		c := s.Load()
		p := c.Find(l.Consumer)
		if p == nil || !l.Valid() || len(p.LinkProblems) > 0 || l.Active && !endpoints(c, p, l) {
			return errors.New("INVALID_RELATIONSHIP")
		}
		old := p.Relationship(l.ID)
		for _, owner := range c.Projects {
			if owner != p && owner.Relationship(l.ID) != nil {
				return conflict()
			}
		}
		for _, other := range p.Uses {
			if l.Active && other.Active && other.ID != l.ID && other.Scope() == l.Scope() {
				return fmt.Errorf("DUPLICATE_LINK:%s", other.ID)
			}
		}
		if old == nil {
			if l.Generation != 1 || head != "" || l.Hash != "" {
				return conflict()
			}
		} else {
			if old.Head != head || old.Hash != l.Hash || !old.Created.Equal(l.Created) {
				return conflict()
			}
			if l.Generation == old.Generation {
				if l.Scope() != old.Scope() || l.Initial != old.Initial || l.Choice != old.Choice || l.InitialRelease != old.InitialRelease {
					return conflict()
				}
			} else if l.Generation != old.Generation+1 {
				return conflict()
			}
		}
		if l.Choice == "applied" && strings.TrimSpace(l.Body) == "" {
			return errors.New("RATIONALE_REQUIRED")
		}
		var b batch
		if e := stageLink(root, &b, l, old, s.Machine, ""); e != nil {
			return e
		}
		return b.commit(root)
	})
}
func (s Store) AppendLink(r Relationship, f LinkFact) (LinkFact, error) {
	e := s.locked(func(root *os.Root) error {
		c := s.Load()
		p := c.Find(r.Consumer)
		if p == nil {
			return conflict()
		}
		v := p.Relationship(r.ID)
		if v == nil {
			return conflict()
		}
		for _, old := range v.Facts {
			if old.ID == f.ID {
				if old.Payload != f.Payload {
					return conflict()
				}
				f = old
				return nil
			}
			if f.Action == "task" && old.Action == "task" && old.Generation == r.Generation && old.Observation == r.Observation {
				f = old
				return nil
			}
		}
		if v.Head != r.Head || v.Hash != r.Hash || !v.Active || v.Generation != r.Generation || !endpoints(c, p, v.Link) {
			return conflict()
		}
		if r.Release != "" && c.Find(v.Source).Voided(r.Release) {
			return conflict()
		}
		f.Consumer = p.ID
		f.LinkID = v.ID
		f.Generation = v.Generation
		f.Sequence = len(v.Facts) + 1
		f.Previous = v.Head
		f.Actor = s.Machine
		f.Revision = r.Observed
		f.Release = r.Release
		f.Observation = r.Observation
		var b batch
		if v.Head == "" {
			seed := LinkFact{Doc: Fresh("link_event"), Consumer: p.ID, LinkID: v.ID, Actor: s.Machine, At: v.Created, Revision: v.Initial, Release: v.InitialRelease, Sequence: 1, Generation: 1, Action: "define", Definition: &v.Link}
			if e := b.prepare(root, factPath(seed), seed.Doc, &seed); e != nil {
				return e
			}
			f.Previous = seed.ID
			f.Sequence = 2
		}
		if f.Action == "task" {
			task := Task{Meta: Meta{Doc: Fresh("task"), Title: "Review " + v.Type + " from " + v.Source, Created: f.At, Updated: f.At}, Project: p.ID, Priority: "normal", Status: "todo", Rank: time.Now().UnixNano()}
			if v.DestinationRepo != "" {
				task.Repositories = []string{v.DestinationRepo}
			}
			var body strings.Builder
			base := r.Reviewed
			if r.Basis == "applied" {
				base = r.Applied
			}
			fmt.Fprintf(&body, "Relationship: %s/%s\nSource: %s/%s%s\n%s → %s\n%s\n%s\n", p.ID, v.ID, v.Source, v.Repo, v.Resource, base, r.Observed, f.Summary, f.Rationale)
			for _, d := range r.Changes {
				body.WriteString(Safe(d.Kind+" "+d.Old+" "+d.Path) + "\n")
			}
			task.Body = body.String()
			f.Task = task.ID
			if e := Links(p, task); e != nil {
				return e
			}
			if e := b.prepare(root, "projects/"+p.ID+"/tasks/"+task.ID+".md", task.Doc, &task); e != nil {
				return e
			}
		}
		if !safeCoord(root, factPath(f)) {
			return conflict()
		}
		if e := b.prepare(root, factPath(f), f.Doc, &f); e != nil {
			return e
		}
		return b.commit(root)
	})
	return f, e
}
