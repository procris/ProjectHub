package gitcli

import (
	"context"
	"errors"
	. "github.com/procris/ProjectHub/internal/domain"
	"strconv"
	"strings"
)

func Inventory(ctx context.Context, dir, sha string) ([]Delta, error) {
	if !SHA(sha) {
		return nil, badPaths
	}
	g := client{ctx: ctx, dir: dir}
	if e := g.root(); e != nil {
		return nil, e
	}
	typ, e := g.run("cat-file", "-t", sha)
	if e != nil || typ != "commit" {
		return nil, errors.New("MISSING_OBJECT")
	}
	raw, e := g.run("ls-tree", "-rlz", sha)
	if e != nil {
		return nil, e
	}
	var out []Delta
	for raw != "" {
		line, tail, ok := strings.Cut(raw, "\x00")
		if !ok {
			return nil, badPaths
		}
		raw = tail
		meta, path, ok := strings.Cut(line, "\t")
		parts := strings.Fields(meta)
		if !ok || len(parts) != 4 || !SHA(parts[2]) {
			return nil, badPaths
		}
		size, e := strconv.ParseInt(parts[3], 10, 64)
		if e != nil && parts[1] == "blob" {
			return nil, badPaths
		}
		out = append(out, Delta{Kind: "added", Path: path, Blob: parts[2], Mode: parts[0], Size: size})
	}
	return out, nil
}
func Blob(ctx context.Context, dir, id string, limit int64) ([]byte, error) {
	if !SHA(id) {
		return nil, badPaths
	}
	g := client{ctx: ctx, dir: dir}
	n, e := g.run("cat-file", "-s", id)
	if e != nil {
		return nil, e
	}
	size, e := strconv.ParseInt(n, 10, 64)
	if e != nil || size < 0 || size > limit {
		return nil, badPaths
	}
	raw, e := g.run("cat-file", "blob", id)
	if e != nil || int64(len(raw)) != size {
		return nil, badPaths
	}
	return []byte(raw), nil
}
func Direction(ctx context.Context, dir, base, tip string) (string, error) {
	if !SHA(base) || !SHA(tip) {
		return "", badPaths
	}
	g := client{ctx: ctx, dir: dir}
	for i, pair := range [][2]string{{base, tip}, {tip, base}} {
		_, e := g.run("merge-base", "--is-ancestor", pair[0], pair[1])
		if e == nil {
			return []string{"forward", "rewind"}[i], nil
		}
		if !exit(e, 1) {
			if shallow, err := g.run("rev-parse", "--is-shallow-repository"); err == nil && shallow == "true" {
				return "", errors.New("SHALLOW_HISTORY")
			}
			return "", e
		}
	}
	shallow, e := g.run("rev-parse", "--is-shallow-repository")
	if e != nil || shallow != "false" {
		return "", errors.New("SHALLOW_HISTORY")
	}
	return "diverged", nil
}
