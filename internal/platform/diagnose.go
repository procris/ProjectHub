package platform

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/i18n"
)

// PathReport contains local details. Only Redacted is suitable for sharing.
// Root is the configured root until resolved. Candidate is the exact input
// to the final EvalSymlinks call; Resolved is populated only on success.
type PathReport struct {
	Raw, Root, Candidate, Resolved          string
	Failed, Operation, Category, Suggestion string
	Err                                     error
}

var repairs = map[string]string{
	"ok":               "",
	"unsafe-path":      "Edit repository path",
	"missing-mapping":  "Open machine roots",
	"missing-root":     "Check the root directory and machine mapping",
	"missing-child":    "Edit repository path",
	"dangling-link":    "Check the symbolic link target",
	"permission":       "Check directory permissions",
	"outside-root":     "Choose a repository inside the configured root",
	"resolution-error": "Check the repository path and links",
}

// PlainSourceDir requires a real directory outside a Git working tree.
// Broken .git links, bare repositories and unreadable markers need diagnostics.
func PlainSourceDir(dir string) bool {
	if !filepath.IsAbs(dir) {
		return false
	}
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return false
	}
	for root := dir; ; root = filepath.Dir(root) {
		if _, err := os.Lstat(filepath.Join(root, ".git")); !os.IsNotExist(err) {
			return false
		}
		if root == filepath.Dir(root) {
			break
		}
	}
	if _, err := os.Lstat(filepath.Join(dir, "HEAD")); !os.IsNotExist(err) {
		if _, err := os.Lstat(filepath.Join(dir, "objects")); !os.IsNotExist(err) {
			return false
		}
	}
	return true
}

// Diagnose performs the same resolution as Resolve, without changing the input.
func Diagnose(path string, roots map[string]string) PathReport {
	r := PathReport{Raw: path}
	p, err := r.resolve(roots)
	if err == nil {
		r.Resolved, r.Category, r.Operation = p, "ok", "resolve"
		return r
	}
	if r.Category == "" {
		r.filesystemFailure(err)
	}
	r.Err = fmt.Errorf("resolve: %w", err)
	r.Suggestion = i18n.T(repairs[r.Category])
	if filepath.Separator == '/' && r.Category == "missing-child" && strings.Contains(path, `\ `) {
		r.Suggestion = i18n.T("Check for a literal backslash before a space in the repository path")
	}
	return r
}

func (r *PathReport) filesystemFailure(err error) {
	path := r.Candidate
	if path == "" {
		path = r.Root
	}
	r.Operation, r.Failed = "resolve", path
	var pe *os.PathError
	if errors.As(err, &pe) {
		r.Operation, r.Failed = pe.Op, pe.Path
	}
	switch {
	case errors.Is(err, os.ErrPermission):
		r.Category = "permission"
	case errors.Is(err, os.ErrNotExist):
		r.Category = "missing-child"
		if r.Candidate == "" {
			r.Category = "missing-root"
		}
		if link := danglingComponent(path); link != "" {
			r.Category, r.Failed = "dangling-link", link
		}
	default:
		r.Category = "resolution-error"
	}
}

// EvalSymlinks may report a missing target component. Only blame a link
// when the link itself exists and following that exact prefix returns ENOENT.
func danglingComponent(path string) string {
	for i := len(filepath.VolumeName(path)) + 1; i <= len(path); i++ {
		if i < len(path) && !os.IsPathSeparator(path[i]) || os.IsPathSeparator(path[i-1]) {
			continue
		}
		info, err := os.Lstat(path[:i])
		if err != nil {
			break
		}
		if info.Mode()&os.ModeSymlink != 0 {
			if _, err := os.Stat(path[:i]); errors.Is(err, os.ErrNotExist) {
				return path[:i]
			}
		}
	}
	return ""
}

func (r PathReport) Redacted(repo string) string {
	if !domain.ID(repo) {
		repo = "<redacted>"
	}
	path := "<redacted>"
	if strings.HasPrefix(r.Raw, "root://") {
		path = "root://<root>/<redacted>"
	}
	category := r.Category
	if _, ok := repairs[category]; !ok {
		category = "unknown"
	}
	return fmt.Sprintf("ProjectHub v0.8.0 os=%s stage=resolve repo=%s path=%s category=%s",
		runtime.GOOS, repo, path, category)
}
