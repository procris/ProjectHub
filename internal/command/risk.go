package command

import (
	"context"
	"io"
	"os"
	"regexp"
	"strings"

	"github.com/procris/ProjectHub/internal/i18n"
)

// Inspect the resolved argv, not the command's title or the redacted preview.
// These warnings are heuristic: a program can have indirect effects.
var destructive = regexp.MustCompile(`(?i)\b(rm|rmdir|unlink|remove-item|del|erase|delete|purge|drop|dropdb|dropuser|truncate|destroy|wipefs|mkfs|shred|prune|force|killall|shutdown|reboot)\b|--(force[-\w]*|delete|purge|mirror|hard|discard-changes)\b|(?:^|[^\pL])(удали(ть|те)?|стереть|очисти(ть|те)?|снести)(?:[^\pL]|$)`)
var forcedGit = regexp.MustCompile(`(?i)\bgit\b.*\b(push|branch|tag|checkout|switch|clean|reset|restore|rebase|reflog|stash|remote|worktree)\b.*(?:\s-[a-z]*[fd][a-z]*\b|\s\+\S+|\s:\S*|\s(remove|clear)\b)|\bgit\b.*\b(clean|restore|reset)\b`)

func Dangerous(text string) bool {
	return destructive.MatchString(text) || forcedGit.MatchString(text)
}

// Inspect only explicit, pinned scripts. Prompt for scripts too large to
// inspect or changed since planning; execution still checks for drift.
func riskyScript(v Invocation) bool {
	if v.Script == "" || v.ScriptHash == "" {
		return false
	}
	f, err := os.Open(v.Script)
	if err != nil {
		return true
	}
	defer f.Close()
	const limit = 1 << 20
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	return err != nil || len(b) > limit || digest(b) != v.ScriptHash || Dangerous(string(b))
}

func (p Plan) Risk() string {
	if p.Copy != nil {
		for _, file := range p.Copy.Files {
			if file.Kind == "replace" {
				return i18n.T("Existing files will be overwritten")
			}
		}
	}
	for _, participant := range p.Participants {
		if participant.Git != nil {
			for _, file := range participant.Git.Files {
				if file.Selected && strings.Contains(file.Status, "D") {
					return i18n.T("The commit includes deleted files")
				}
			}
		}
		for _, v := range participant.Programs {
			name := programName(v.Exe)
			if Dangerous(name+" "+strings.Join(v.args, " ")) || riskyScript(v) {
				return i18n.T("Potentially destructive command") + ": " + v.Key + " · " + name
			}
		}
	}
	return ""
}

// ConfirmRisks is scoped to one explicit run. The executor still validates
// each stage, including the resolved command and plan fingerprint.
func ConfirmRisks(confirm Approve) Approve {
	checked, confirmed, declined := false, false, false
	return func(ctx context.Context, r Review) bool {
		if ctx.Err() != nil || declined {
			return false
		}
		var reason string
		if !checked {
			checked = true
			reason = r.Plan.Risk()
		}
		if r.Stage == "retry" && !confirmed {
			reason = i18n.T("A previous attempt may already have changed data")
		}
		if reason == "" {
			return true
		}
		r.Details = []string{reason}
		r.Stage = "danger"
		confirmed = confirm != nil && confirm(ctx, r)
		declined = !confirmed
		return confirmed
	}
}
