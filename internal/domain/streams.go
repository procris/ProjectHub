package domain

import (
	"net/url"
	"path"
	"slices"
	"strings"
)

type Component struct {
	ID, Title        string
	Include, Exclude []string
	Targets          []Target
}
type Target struct{ ID, Criterion string }

func DefaultComponent(s string) string {
	if s == "" {
		return "default"
	}
	return s
}
func CleanEvidence(s string) string {
	if s == "" {
		return ""
	}
	u, err := url.Parse(s)
	if err != nil || !HTTP(s) || Safe(s) != s {
		return ""
	}
	u.RawQuery = ""
	u.ForceQuery = false
	u.Fragment = ""
	return u.String()
}
func validComponents(r Repo) bool {
	seen := map[string]bool{}
	for _, c := range r.Components {
		if !ID(c.ID) || seen[c.ID] || len(c.Targets) == 0 || c.ID == "default" && (len(r.Components) > 1 || len(c.Include)+len(c.Exclude) > 0) {
			return false
		}
		seen[c.ID] = true
		if !ValidPatterns(c.Include, c.Exclude) {
			return false
		}
		targets := map[string]bool{}
		for _, t := range c.Targets {
			key := t.ID + "/" + t.Criterion
			if !ID(t.ID) || !policy(t.ID, t.Criterion) || targets[key] {
				return false
			}
			targets[key] = true
		}
	}
	return true
}
func ValidPatterns(include, exclude []string) bool {
	for _, pattern := range slices.Concat(include, exclude) {
		if pattern == "" || strings.HasPrefix(pattern, "/") || strings.ContainsAny(pattern, ":\\") || Safe(pattern) != pattern {
			return false
		}
		for _, seg := range strings.Split(pattern, "/") {
			if seg == "" || seg == ".." || seg == "." || seg != "**" && strings.Contains(seg, "**") {
				return false
			}
			if _, e := path.Match(seg, ""); e != nil {
				return false
			}
		}
	}
	return true
}
func matchPath(pattern, name string) bool {
	names := strings.Split(name, "/")
	dp := make([]bool, len(names)+1)
	dp[0] = true
	for _, seg := range strings.Split(pattern, "/") {
		if seg == "**" {
			for i := 1; i < len(dp); i++ {
				dp[i] = dp[i] || dp[i-1]
			}
			continue
		}
		for i := len(names); i > 0; i-- {
			matched, _ := path.Match(seg, names[i-1])
			dp[i] = dp[i-1] && matched
		}
		dp[0] = false
	}
	return dp[len(names)]
}
func (c Component) Match(name string) bool {
	if name == "" {
		return false
	}
	test := func(pattern string) bool { return matchPath(pattern, name) }
	return (len(c.Include) == 0 || slices.ContainsFunc(c.Include, test)) && !slices.ContainsFunc(c.Exclude, test)
}
func (r Repo) Streams() []Repo {
	if !r.Release.Enabled || r.Inactive {
		return nil
	}
	if len(r.Components) == 0 {
		r.Component.ID = "default"
		return []Repo{r}
	}
	var out []Repo
	for _, c := range r.Components {
		for _, t := range c.Targets {
			v := r
			v.Component = c
			v.Release.Target = t.ID
			v.Release.Criterion = t.Criterion
			v.Title = r.Title + "/" + c.ID
			out = append(out, v)
		}
	}
	return out
}
func (p *Project) DeliveryRepos() []Repo {
	if p.Streams != nil {
		return p.Streams
	}
	return p.Active()
}
