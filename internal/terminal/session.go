package terminal

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"time"
)

var sessionID = regexp.MustCompile(`^ses_[A-Za-z0-9_-]+$`)

// SessionArgs restricts OpenCode's project-wide list to the selected worktree.
// Never pass a prompt, stdin or session titles to the lookup or diagnostics.
func SessionArgs(ctx context.Context, executable, dir string) ([]string, error) {
	if !filepath.IsAbs(executable) || !filepath.IsAbs(dir) {
		return nil, problem("Use absolute UTF-8 paths for the terminal, OpenCode and working directory")
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, executable, "session", "list", "--format", "json", "--max-count", "10000")
	cmd.Dir = dir
	cmd.WaitDelay = time.Second
	data, err := cmd.Output()
	var sessions []struct {
		ID, Directory string
		Updated       int64
	}
	if err != nil || json.Unmarshal(data, &sessions) != nil || sessions == nil {
		return nil, problem("Cannot read OpenCode sessions. Check opencode session list --format json in the repository")
	}
	root, err := os.Stat(dir)
	if err != nil {
		return nil, problem("Repository directory unavailable")
	}
	var id string
	var latest int64
	for _, s := range sessions {
		if !filepath.IsAbs(s.Directory) || !sessionID.MatchString(s.ID) || id != "" && s.Updated <= latest {
			continue
		}
		if info, err := os.Stat(s.Directory); err == nil && os.SameFile(root, info) {
			id, latest = s.ID, s.Updated
		}
	}
	if id == "" {
		return nil, nil
	}
	return []string{"--session", id}, nil
}
