package command

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"errors"
	. "github.com/procris/ProjectHub/internal/domain"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

var semver = regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)
var badVersion = errors.New("UNRESOLVED_VERSION")

// NextPatch increments the patch component of a numeric major.minor.patch version.
func NextPatch(value string) (string, error) {
	m := semver.FindStringSubmatch(value)
	if m == nil {
		return "", badVersion
	}
	n, e := strconv.ParseUint(m[3], 10, 63)
	if e != nil {
		return "", badVersion
	}
	return m[1] + "." + m[2] + "." + strconv.FormatUint(n+1, 10), nil
}

type span struct {
	start, end int
	value      string
}

// Record offsets rather than reserializing package metadata or POMs.
func jsonFields(b []byte) (map[string]span, error) {
	d := json.NewDecoder(bytes.NewReader(b))
	fields := map[string]span{}
	var visit func(string, int) error
	visit = func(path string, depth int) error {
		if depth > 128 {
			return badVersion
		}
		tok, e := d.Token()
		if e != nil {
			return badVersion
		}
		switch tok {
		case json.Delim('{'):
			seen := map[string]bool{}
			for d.More() {
				key, e := d.Token()
				k, ok := key.(string)
				if e != nil || !ok || seen[k] {
					return badVersion
				}
				seen[k] = true
				child := path + "/" + strings.ReplaceAll(k, "/", "~1")
				if child == "/workspaces" {
					return badVersion
				}
				if e := visit(child, depth+1); e != nil {
					return e
				}
			}
			_, e = d.Token()
		case json.Delim('['):
			for d.More() {
				if e := visit(path+"/[]", depth+1); e != nil {
					return e
				}
			}
			_, e = d.Token()
		default:
			end := int(d.InputOffset())
			if v, ok := tok.(string); ok {
				fields[path] = span{end - len(v) - 1, end - 1, v}
			} else if n, ok := tok.(float64); ok {
				fields[path] = span{value: strconv.FormatFloat(n, 'g', -1, 64)}
			}
		}
		return e
	}
	if visit("", 0) != nil {
		return nil, badVersion
	}
	if _, err := d.Token(); err != io.EOF {
		return nil, badVersion
	}
	return fields, nil
}
func pomField(b []byte) (span, error) {
	dec := xml.NewDecoder(bytes.NewReader(b))
	var stack []string
	fields := map[string]span{}
	for {
		start := int(dec.InputOffset())
		token, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return span{}, badVersion
		}
		switch v := token.(type) {
		case xml.StartElement:
			stack = append(stack, v.Name.Local)
			if strings.Join(stack, "/") == "project/modules" {
				return span{}, badVersion
			}
		case xml.EndElement:
			stack = stack[:len(stack)-1]
		case xml.CharData:
			key := strings.Join(stack, "/")
			if key != "project/version" && key != "project/properties/revision" {
				continue
			}
			value := strings.TrimSpace(string(v))
			if value == "" {
				continue
			}
			if _, ok := fields[key]; ok {
				return span{}, badVersion
			}
			offset := bytes.Index(b[start:int(dec.InputOffset())], []byte(value))
			if offset < 0 {
				return span{}, badVersion
			}
			fields[key] = span{start + offset, start + offset + len(value), value}
		}
	}
	field := fields["project/version"]
	if field.value == "${revision}" {
		field = fields["project/properties/revision"]
	}
	return field, nil
}
func versionInput(dir, path string) ([]byte, error) {
	if !filepath.IsLocal(path) || filepath.ToSlash(filepath.Clean(path)) != path || strings.HasPrefix(path, ".git/") || privatePath.MatchString(path) {
		return nil, badVersion
	}
	full := filepath.Join(dir, path)
	canonical, e := filepath.EvalSymlinks(full)
	if e != nil || canonical != full {
		return nil, badVersion
	}
	info, e := os.Stat(full)
	if e != nil || !info.Mode().IsRegular() || info.Size() > 32<<20 {
		return nil, badVersion
	}
	b, e := os.ReadFile(full)
	if e != nil {
		return nil, badVersion
	}
	return b, nil
}
func versions(t *Participant, v VersionPolicy) error {
	return computeVersions(t, v, versionInput)
}
func computeVersions(t *Participant, v VersionPolicy, read func(string, string) ([]byte, error)) error {
	if v.Adapter == "none" || v.Strategy == "none" {
		return nil
	}
	if v.Strategy != "" && v.Strategy != "patch" {
		return badVersion
	}
	path := v.Path
	if path == "" {
		path = map[string]string{"version": "VERSION", "VERSION": "VERSION", "npm": "package.json", "maven": "pom.xml"}[v.Adapter]
	}
	paths := []string{path}
	if v.Adapter == "npm" {
		if v.Lockfile != "" {
			paths = append(paths, v.Lockfile)
		} else if _, err := os.Stat(filepath.Join(t.Root, filepath.Dir(path), "package-lock.json")); !os.IsNotExist(err) {
			return badVersion
		}
	}
	if v.Adapter == "external" {
		paths = v.Files
		if len(paths) == 0 || v.Command == "" || !regexp.MustCompile(`^[0-9][0-9A-Za-z.+_-]*$`).MatchString(v.Current) || !regexp.MustCompile(`^[0-9][0-9A-Za-z.+_-]*$`).MatchString(v.Next) || v.Current == v.Next {
			return badVersion
		}
	}
	for i, path := range paths {
		if slices.Contains(paths[:i], path) {
			return badVersion
		}
		for _, f := range t.Git.Files {
			if f.Path == path || f.Old == path {
				return errors.New("MANUAL_VERSION_EDIT")
			}
		}
		b, e := read(t.Root, path)
		if e != nil {
			return e
		}
		var spans []span
		switch v.Adapter {
		case "version", "VERSION":
			s := strings.TrimSuffix(strings.TrimSuffix(string(b), "\n"), "\r")
			spans = []span{{0, len(s), s}}
		case "npm":
			fields, err := jsonFields(b)
			if err != nil {
				return badVersion
			}
			spans = []span{fields["/version"]}
			if i > 0 {
				switch fields["/lockfileVersion"].value {
				case "2", "3":
					spans = append(spans, fields["/packages//version"])
				case "1":
				default:
					return badVersion
				}
			}
		case "maven":
			f, err := pomField(b)
			if err != nil {
				return err
			}
			spans = []span{f}
		case "external":
			if bytes.Count(b, []byte(v.Current)) != 1 {
				return badVersion
			}
			start := bytes.Index(b, []byte(v.Current))
			spans = []span{{start, start + len(v.Current), v.Current}}
			t.Current = v.Current
			t.Next = v.Next
		default:
			return badVersion
		}
		if i == 0 && v.Adapter != "external" {
			t.Current = spans[0].value
			t.Next, e = NextPatch(t.Current)
			if e != nil {
				return e
			}
		}
		slices.SortFunc(spans, func(a, b span) int { return b.start - a.start })
		before := digest(b)
		for _, s := range spans {
			if s.value != t.Current || s.start < 0 || s.end <= s.start || s.end > len(b) || string(b[s.start:s.end]) != s.value {
				return badVersion
			}
			b = slices.Replace(b, s.start, s.end, []byte(t.Next)...)
		}
		t.Changes = append(t.Changes, Edit{path, before, digest(b), b})
	}
	return nil
}
