package domain

import "strings"

// CriteriaLines marks headings (true) and their checkboxes (false) for display.
func CriteriaLines(lines []string) map[int]bool {
	marks := map[int]bool{}
	fence := ""
	active := false
	for i, line := range lines {
		s := strings.TrimSpace(line)
		if fence != "" {
			if strings.HasPrefix(s, fence) && strings.Trim(s, fence[:1]) == "" {
				fence = ""
			}
			continue
		}
		if strings.HasPrefix(s, "```") || strings.HasPrefix(s, "~~~") {
			fence = s[:len(s)-len(strings.TrimLeft(s, s[:1]))]
			continue
		}
		if strings.HasPrefix(s, "## ") || strings.HasPrefix(s, "# ") {
			active = s == "## Acceptance Criteria" || s == "## Приёмка"
			if active {
				marks[i] = true
			}
		} else if active && (strings.HasPrefix(s, "- [ ]") || strings.HasPrefix(s, "- [x]") || strings.HasPrefix(s, "- [X]")) {
			marks[i] = false
		}
	}
	return marks
}
