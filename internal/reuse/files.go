package reuse

import (
	"context"
	"errors"
	"fmt"
	. "github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/gitcli"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

const MaxFiles = 500
const MaxBytes = 32 << 20

var Unsafe = errors.New("UNSAFE_TRANSFER")
var reserved = regexp.MustCompile(`^(con|prn|aux|nul|com[0-9]|lpt[0-9])(\.|$)`)

func Allowed(name string) bool {
	if !Relative(name) || !utf8.ValidString(name) || strings.ContainsAny(name, `<>|"*?`) || strings.IndexFunc(name, func(r rune) bool {
		return unicode.IsMark(r) || unicode.IsControl(r) || unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp) || unicode.Is(unicode.Hangul, r) && r < 0xAC00 || r >= 0xf900 && r <= 0xfaff || r >= 0x2f800 && r <= 0x2fa1f
	}) >= 0 {
		return false
	}
	for _, part := range strings.Split(strings.ToLower(name), "/") {
		if strings.TrimRight(part, ". ") != part || reserved.MatchString(part) || strings.HasPrefix(part, ".git") || strings.HasPrefix(part, ".phub") || strings.HasPrefix(part, ".env") || strings.Contains(part, "credential") || strings.Contains(part, "secret") || slices.Contains([]string{"hooks", ".projecthub", ".ssh", ".gnupg", ".aws", ".kube", ".docker", ".config", ".netrc", ".npmrc", ".pypirc", "id_rsa", "id_ed25519", "id_dsa", "id_ecdsa", "settings.md", "workspace.md"}, part) || slices.Contains([]string{".pem", ".key", ".p12", ".pfx", ".jks", ".keystore"}, path.Ext(part)) {
			return false
		}
	}
	return true
}

// Check each existing directory entry, including case aliases, before opening.
func Before(root *os.Root, name string) (string, error) {
	if !Allowed(name) {
		return "", Unsafe
	}
	dir := "."
	parts := strings.Split(name, "/")
	for i, part := range parts {
		d, e := root.Open(dir)
		if e != nil {
			return "", Unsafe
		}
		entries, e := d.ReadDir(-1)
		d.Close()
		if e != nil {
			return "", Unsafe
		}
		for _, entry := range entries {
			if entry.Name() != part && strings.EqualFold(entry.Name(), part) {
				return "", Unsafe
			}
		}
		dir = path.Join(dir, part)
		st, e := root.Lstat(dir)
		if os.IsNotExist(e) {
			return "absent", nil
		}
		if e != nil || st.Mode()&os.ModeSymlink != 0 {
			return "", Unsafe
		}
		if i < len(parts)-1 {
			if !st.IsDir() {
				return "", Unsafe
			}
			if _, e = root.Lstat(dir + "/.git"); !os.IsNotExist(e) {
				return "", Unsafe
			}
			continue
		}
		if !st.Mode().IsRegular() || st.Size() > MaxFile || st.Mode().Perm()&0111 != 0 {
			return "", Unsafe
		}
		file, e := root.Open(dir)
		if e != nil {
			return "", Unsafe
		}
		defer file.Close()
		current, e := file.Stat()
		if e != nil || !os.SameFile(st, current) {
			return "", Unsafe
		}
		b, e := io.ReadAll(io.LimitReader(file, MaxFile+1))
		if e != nil || int64(len(b)) != st.Size() {
			return "", Unsafe
		}
		return Digest(b), nil
	}
	return "", Unsafe
}
func Overlap(a, b string) bool {
	for _, pair := range [][2]string{{a, b}, {b, a}} {
		rel, e := filepath.Rel(pair[0], pair[1])
		if e == nil && filepath.IsLocal(rel) {
			return true
		}
	}
	return false
}
func Aliases(a, b string) bool {
	x, y := strings.Split(a, "/"), strings.Split(b, "/")
	for i := 0; i < min(len(x), len(y)); i++ {
		if !strings.EqualFold(x[i], y[i]) {
			return false
		}
		if x[i] != y[i] {
			return true
		}
	}
	return true
}
func Read(ctx context.Context, s Source, l Link, f CopyFile) ([]byte, error) {
	if !Allowed(f.Source) || f.Size > MaxFile || f.Size < 0 {
		return nil, Unsafe
	}
	if l.Resource != "" {
		if f.Source != l.Resource || !Allowed(filepath.Base(s.Dir)) {
			return nil, Unsafe
		}
		return ResourceBytes(s.Dir)
	}
	if f.Mode != "100644" || !s.Match(l, f.Source) {
		return nil, Unsafe
	}
	return gitcli.Blob(ctx, s.Dir, f.Blob, MaxFile)
}

// Build enumerates immutable source inventories. A non-nil selection limits
// a relationship transfer to the net changes since adoption.
func (x *Index) Build(ctx context.Context, plan Starter, dest string, selection []Delta) (Starter, error) {
	plan.Files = nil
	plan.Conflicts = nil
	plan.State = "ready"
	plan.Policy = 1
	var root *os.Root
	var e error
	if dest != "" {
		root, e = os.OpenRoot(dest)
		if e != nil {
			return plan, Unsafe
		}
		defer root.Close()
	}
	hints := map[string]string{}
	seen := map[string]bool{}
	var total int64
	bindings := []string{dest}
	for _, row := range plan.Inputs {
		l := row.Link
		if seen[l.Scope()] || !l.Valid() || l.Consumer != plan.Project || row.ID != l.ID {
			return plan, Unsafe
		}
		seen[l.Scope()] = true
		if row.Technology != "" {
			key := strings.ToLower(row.Module + ":" + row.Technology)
			version := strings.ToLower(strings.TrimSpace(row.Version))
			if version == "" || strings.ContainsAny(version, "*^~$?<>| ") || slices.Contains([]string{"latest", "unknown", "next", "canary", "x", "dynamic"}, version) || strings.HasSuffix(version, ".x") || hints[key] != "" && hints[key] != row.Version {
				if choice := plan.Choices["version:"+key]; choice.Action != "manual" || strings.TrimSpace(choice.Reason) == "" {
					plan.Conflicts = append(plan.Conflicts, "version:"+key)
				}
			}
			hints[key] = row.Version
		}
		s, e := x.Resolve(ctx, l)
		if e != nil {
			return plan, e
		}
		bindings = append(bindings, s.Binding)
		if l.Mode == "reference" {
			continue
		}
		if l.Initial == "" || dest != "" && Overlap(s.Dir, dest) {
			return plan, Unsafe
		}
		if l.InitialRelease != "" && x.Projects[l.Source].Voided(l.InitialRelease) {
			return plan, Unsafe
		}
		var files []Delta
		if l.Resource != "" {
			if l.Initial != s.Revision {
				return plan, errors.New("PIN_UNAVAILABLE")
			}
			files = []Delta{{Path: l.Resource, Blob: l.Initial, Size: s.Size, Mode: "100644", Kind: "digest"}}
		} else {
			tree, e := x.inventory(ctx, s.Dir, l.Initial)
			if e != nil {
				return plan, e
			}
			for _, d := range tree.files {
				if s.Match(l, d.Path) {
					files = append(files, d)
				}
			}
		}
		if selection != nil {
			files = selection
		}
		for _, d := range files {
			if len(plan.Files) >= MaxFiles {
				return plan, errors.New("TRANSFER_LIMIT")
			}
			name := d.Path
			if l.Resource != "" {
				name = filepath.Base(s.Dir)
			}
			f := CopyFile{Input: row.ID, Source: d.Path, Destination: path.Join(l.Destination, name), Size: d.Size, Mode: d.Mode, Blob: d.Blob}
			choice := plan.Choices[f.Key()]
			if choice.Path != "" {
				f.Destination = choice.Path
			}
			if choice.Action == "remap" && choice.Path == "" {
				return plan, Unsafe
			}
			switch {
			case choice.Action == "omit" || choice.Action == "manual" || choice.Action == "keep":
				if strings.TrimSpace(choice.Reason) == "" {
					return plan, Unsafe
				}
				f.Kind = choice.Action
				f.Reason = choice.Reason
			case d.Kind == "deleted":
				f.Kind = "manual deletion"
			case !Allowed(f.Destination) || !Allowed(f.Source) || !Allowed(name) || d.Mode != "100644" || d.Size > MaxFile:
				f.Kind = "blocked"
			default:
				total += d.Size
				if total > MaxBytes {
					return plan, errors.New("TRANSFER_LIMIT")
				}
				data, e := Read(ctx, s, l, f)
				if e != nil {
					return plan, e
				}
				f.After = Digest(data)
				f.Before = "absent"
				if root != nil {
					f.Before, e = Before(root, f.Destination)
				}
				if prior, ok := x.Installed[f.Destination]; ok && e == nil && f.Before == prior.After {
					f.Before = prior.Before
				}
				switch {
				case e != nil:
					f.Kind = "blocked"
				case f.Before == f.After:
					f.Kind = "identical"
				case f.Before == "absent":
					f.Kind = "add"
				case choice.Action == "replace":
					f.Kind = "replace"
				default:
					f.Kind = "conflict"
				}
				for _, other := range plan.Files {
					if slices.Contains([]string{"manual", "omit", "keep", "manual deletion"}, other.Kind) || !Aliases(other.Destination, f.Destination) {
						continue
					}
					if other.Destination == f.Destination && other.After == f.After && other.Kind != "blocked" {
						f.Kind = "shared"
					} else {
						f.Kind = "conflict"
					}
					break
				}
			}
			if f.Kind == "conflict" || f.Kind == "blocked" {
				plan.Conflicts = append(plan.Conflicts, fmt.Sprintf("%s %s → %s", f.Kind, f.Key(), f.Destination))
			}
			plan.Files = append(plan.Files, f)
		}
	}
	if len(plan.Conflicts) > 0 {
		plan.State = "draft"
	}
	plan.Binding = Seal(bindings)
	plan.Fingerprint = plan.Seal()
	return plan, nil
}
