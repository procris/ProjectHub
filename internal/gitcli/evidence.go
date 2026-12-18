package gitcli

import (
	"context"
	"errors"
	"strings"
)

// Evidence exposes a narrow read-only vocabulary, retaining client.run's
// protocol, hook, filter, environment and optional-lock restrictions.
func Evidence(ctx context.Context, dir string, op string, args ...string) (string, error) {
	g := client{ctx: ctx, dir: dir}
	switch op {
	case "pristine":
		return g.run("status", "--porcelain=v1", "-z", "--ignored", "--untracked-files=all", "--ignore-submodules=none")
	case "root":
		return "", g.root()
	case "filters", "checkout-filters":
		pattern := `^filter\..*\.(clean|process)$`
		if op == "checkout-filters" {
			pattern = `^filter\..*\.(clean|process|smudge)$`
		}
		v, e := g.run("config", "--name-only", "--get-regexp", pattern)
		if exit(e, 1) {
			return "", nil
		}
		return v, e
	case "status":
		return g.run("status", "--porcelain=v1", "-z", "--untracked-files=all", "--ignore-submodules=none", "--renames")
	case "index":
		return g.run("ls-files", "--stage", "-z")
	case "common":
		return g.run("rev-parse", "--path-format=absolute", "--git-common-dir")
	case "dir":
		return g.run("rev-parse", "--absolute-git-dir")
	case "branch":
		return g.run("symbolic-ref", "-q", "HEAD")
	case "head":
		return g.run("rev-parse", "--verify", "--end-of-options", args[0])
	case "upstream":
		return g.run("for-each-ref", "--format=%(upstream:remotename)%00%(upstream:remoteref)%00%(upstream)", args[0])
	case "ancestor":
		return g.run("merge-base", "--is-ancestor", args[0], args[1])
	case "range":
		return g.run("rev-list", "--reverse", args[0]+".."+args[1])
	case "commit":
		return g.run("show", "-s", "--format=%P%x00%T%x00%B", "HEAD")
	case "tree":
		return g.run("ls-tree", "-r", "-z", "HEAD")
	case "original":
		return g.run("cat-file", "blob", "HEAD:"+args[0])
	case "diff":
		return g.run("diff", "--no-ext-diff", "--no-textconv", "--no-color", "--cached", "--")
	case "blob":
		if !strings.HasPrefix(args[0], "-") {
			return g.run("hash-object", "--no-filters", "--", args[0])
		}
	}
	return "", errors.New("UNSUPPORTED_INSPECTION")
}
