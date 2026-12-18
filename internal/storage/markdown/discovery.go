package markdown

import (
	"context"
	"encoding/json"
	"os"
	"slices"
	"time"

	"github.com/procris/ProjectHub/internal/domain"
)

// Registration receipts contain hashes only. Recovery never replays workspace
// input as a write: the reviewed choices must reproduce every pending image.
type registrationReceipt struct {
	At    time.Time
	After map[string]string
}

func (s Store) PublishRegistration(ctx context.Context, id string, groups []string, build func(domain.Catalog, time.Time, []string) ([]domain.Project, error)) ([]string, error) {
	var done []string
	if !domain.ID(id) {
		return nil, conflict()
	}
	err := s.locked(func(root *os.Root) error {
		name := ".phub-discovery-" + id
		receipt := registrationReceipt{At: time.Now().UTC(), After: map[string]string{}}
		st, err := root.Lstat(name)
		resume := err == nil
		if resume {
			if !st.Mode().IsRegular() || st.Size() > 16<<20 {
				return conflict()
			}
			data, e := root.ReadFile(name)
			if e != nil || json.Unmarshal(data, &receipt) != nil || receipt.At.IsZero() || len(receipt.After) != len(groups) {
				return conflict()
			}
		} else if !os.IsNotExist(err) {
			return err
		}
		c := s.Load()
		if c.Missing || len(c.Diagnostics) > 0 {
			return conflict()
		}
		for _, key := range groups {
			if !domain.ID(key) || !safeCoord(root, "projects/"+key+"/project.md") {
				return conflict()
			}
			if p := c.Find(key); resume && p != nil && p.Hash == receipt.After[key] {
				done = append(done, key)
			}
		}
		projects, err := build(c, receipt.At, done)
		if err != nil {
			return err
		}
		var ops batch
		for i := range projects {
			p := &projects[i]
			if !slices.Contains(groups, p.ID) || slices.Contains(done, p.ID) {
				return conflict()
			}
			if err := ops.prepare(root, "projects/"+p.ID+"/project.md", p.Doc, p); err != nil {
				return err
			}
			after := hash([]byte(ops[i].Data))
			if resume && receipt.After[p.ID] != after {
				return conflict()
			}
			receipt.After[p.ID] = after
		}
		if len(ops)+len(done) != len(groups) || len(receipt.After) != len(groups) {
			return conflict()
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if !resume {
			data, err := json.Marshal(receipt)
			if err != nil {
				return err
			}
			if err = (mutation{name, "", string(data)}).apply(root); err != nil {
				return err
			}
		}
		for i, op := range ops {
			if err := ctx.Err(); err != nil {
				return err
			}
			if err := op.apply(root); err != nil {
				return err
			}
			done = append(done, projects[i].ID)
		}
		return nil
	})
	return done, err
}
