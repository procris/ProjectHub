package domain

import (
	"slices"
	"strings"
)

// GitPrefixes resolves collisions within a displayed list, including commits
// from different repositories whose Git abbreviations are only locally unique.
func GitPrefixes(commits []Commit) map[string]string {
	out := make(map[string]string, len(commits))
	var ids []string
	for _, c := range commits {
		if c.SHA == "" {
			continue
		}
		if _, ok := out[c.SHA]; !ok {
			ids = append(ids, c.SHA)
			out[c.SHA] = c.SHA[:min(8, len(c.SHA))]
		}
		if c.Abbrev != "" && strings.HasPrefix(c.SHA, c.Abbrev) {
			out[c.SHA] = c.Abbrev
		}
	}
	slices.Sort(ids)
	// Only adjacent IDs can share the longest common prefix.
	for i := 1; i < len(ids); i++ {
		a, b := ids[i-1], ids[i]
		n := 0
		for n < len(a) && n < len(b) && a[n] == b[n] {
			n++
		}
		for _, id := range []string{a, b} {
			if len(out[id]) <= n {
				out[id] = id[:min(n+1, len(id))]
			}
		}
	}
	return out
}
