package gitcli

import (
	"context"
	"errors"
	. "github.com/procris/ProjectHub/internal/domain"
	"strconv"
	"strings"
)

var badPaths = errors.New("INVALID_PATH_EVIDENCE")

func WorkingPaths(raw string) ([]FileChange, error) {
	var out []FileChange
	for raw != "" {
		line, rest, ok := strings.Cut(raw, "\x00")
		if !ok || len(line) < 4 {
			return nil, badPaths
		}
		raw = rest
		f := FileChange{Kind: line[:2], Path: line[3:], Tracked: line[:2] != "??"}
		f.Staged = f.Tracked && line[0] != ' '
		f.Unstaged = line[1] != ' '
		if strings.ContainsAny(f.Kind, "RC") {
			f.Old, raw, ok = strings.Cut(raw, "\x00")
			if !ok || f.Old == "" {
				return nil, badPaths
			}
		}
		out = append(out, f)
	}
	return out, nil
}
func Compare(ctx context.Context, dir, base, tip string) ([]FileChange, error) {
	if !SHA(base) || !SHA(tip) {
		return nil, badPaths
	}
	g := client{ctx: ctx, dir: dir}
	if err := g.root(); err != nil {
		return nil, err
	}
	diff := func(mode string) (string, error) {
		return g.run("diff", "--no-ext-diff", "--no-textconv", "--find-renames", "--ignore-submodules=none", mode, "-z", base, tip, "--")
	}
	names, e := diff("--name-status")
	if e != nil {
		return nil, e
	}
	stats, e := diff("--numstat")
	if e != nil {
		return nil, e
	}
	var out []FileChange
	for names != "" {
		kind, rest, ok := strings.Cut(names, "\x00")
		if !ok || kind == "" {
			return nil, badPaths
		}
		path, tail, ok := strings.Cut(rest, "\x00")
		if !ok {
			return nil, badPaths
		}
		names = tail
		f := FileChange{Base: base, Tip: tip, Kind: kind, Path: path, Tracked: true}
		line, remain, ok := strings.Cut(stats, "\x00")
		if !ok {
			return nil, badPaths
		}
		stats = remain
		parts := strings.SplitN(line, "\t", 3)
		if len(parts) != 3 {
			return nil, badPaths
		}
		if kind[0] == 'R' || kind[0] == 'C' {
			f.Old = path
			f.Path, names, ok = strings.Cut(names, "\x00")
			if !ok || parts[2] != "" || !strings.HasPrefix(stats, path+"\x00"+f.Path+"\x00") {
				return nil, badPaths
			}
			stats = stats[len(path)+len(f.Path)+2:]
		} else if parts[2] != path {
			return nil, badPaths
		}
		f.Binary = parts[0] == "-" && parts[1] == "-"
		if !f.Binary {
			f.Plus, e = strconv.Atoi(parts[0])
			if e != nil {
				return nil, badPaths
			}
			f.Minus, e = strconv.Atoi(parts[1])
			if e != nil {
				return nil, badPaths
			}
			f.Stats = true
		}
		out = append(out, f)
	}
	if stats != "" {
		return nil, badPaths
	}
	return out, nil
}
