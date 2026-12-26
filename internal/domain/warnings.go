package domain

import "slices"

// Keep display preferences separate from project and machine fingerprints
// used to validate command retries and release plans.
type WarningPreferences struct {
	Doc    `yaml:",inline"`
	Hidden []string `yaml:"hidden"`
}

func (r Reason) WarningKey() string {
	f := r.Facts
	return Seal([]any{r.Project, r.Code, r.Repo, r.Resource, r.Task, r.Revision,
		f["run_id"], f["job_id"], f["batch_id"], f["campaign_id"], f["item_id"], f["state"], f["command_run_id"],
		f["target"], f["component_id"], f["criterion"], f["tip"], f["released"], f["ref"],
		f["link_id"], f["generation"], f["observation_id"], f["scheduled"], f["deadline"], f["path"]})
}

func (w WarningPreferences) Split(rows []Reason) (visible, hidden []Reason) {
	if len(w.Hidden) == 0 {
		return rows, nil
	}
	for _, r := range rows {
		if slices.Contains(w.Hidden, r.WarningKey()) {
			hidden = append(hidden, r)
		} else {
			visible = append(visible, r)
		}
	}
	return visible, hidden
}

func (c *Catalog) ApplyWarningPreferences() {
	c.WorkspaceReasons, c.HiddenWorkspaceReasons = c.Warnings.Split(c.WorkspaceReasons)
	for _, p := range c.Projects {
		p.Reasons, p.HiddenReasons = c.Warnings.Split(p.Reasons)
	}
}
