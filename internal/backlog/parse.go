package backlog

import (
	"bytes"
	"errors"
	"io"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/procris/ProjectHub/internal/domain"
	"go.yaml.in/yaml/v3"
)

var (
	badYAML    = errors.New("INVALID_YAML")
	secret     = regexp.MustCompile(`(?i)secret|token|password|credential|api.?key|private.?key|hook|script|command|onstatuschange|exec`)
	unsafeLink = regexp.MustCompile(`(?i)(?:^|[\s("'<])(?:javascript:|data:|file:|[a-z]:[\\/]|/|\.\.[\\/]|https?://[^/\s]+@)`)
	fieldName  = regexp.MustCompile(`^[\pL\pN_. -]{1,80}$`)
)

type fields map[string]any

func (f fields) text(key string) string { s, _ := f[key].(string); return strings.TrimSpace(s) }
func (f fields) list(key string) []string {
	if s := f.text(key); s != "" {
		return []string{s}
	}
	var out []string
	items, _ := f[key].([]any)
	for _, item := range items {
		if s, ok := item.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

// Keep scalars lexical (particularly timestamps and numeric-looking IDs).
// Never expand aliases, merge keys or application tags.
func decode(data []byte) (fields, error) {
	if len(data) > 128<<10 || !utf8.Valid(data) {
		return nil, badYAML
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	var doc yaml.Node
	if dec.Decode(&doc) != nil || len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode || dec.Decode(new(yaml.Node)) != io.EOF {
		return nil, badYAML
	}
	left := 4096
	var read func(*yaml.Node, int) (any, error)
	read = func(n *yaml.Node, depth int) (any, error) {
		left--
		if left < 0 || depth > 16 || n.Anchor != "" || n.Style&yaml.TaggedStyle != 0 {
			return nil, badYAML
		}
		switch n.Kind {
		case yaml.ScalarNode:
			if n.Tag == "!!null" {
				return "", nil
			}
			return n.Value, nil
		case yaml.MappingNode:
			m := fields{}
			for i := 0; i < len(n.Content); i += 2 {
				key := n.Content[i]
				if key.Kind != yaml.ScalarNode || key.Tag != "!!str" || key.Anchor != "" || !fieldName.MatchString(key.Value) {
					return nil, badYAML
				}
				if _, ok := m[key.Value]; ok {
					return nil, errors.New("DUPLICATE_KEY")
				}
				v, e := read(n.Content[i+1], depth+1)
				if e != nil {
					return nil, e
				}
				m[key.Value] = v
			}
			return m, nil
		case yaml.SequenceNode:
			a := []any{}
			for _, child := range n.Content {
				v, e := read(child, depth+1)
				if e != nil {
					return nil, e
				}
				a = append(a, v)
			}
			return a, nil
		}
		return nil, badYAML
	}
	v, e := read(doc.Content[0], 0)
	if e != nil {
		return nil, e
	}
	return v.(fields), nil
}

func parse(data []byte) (fields, string, error) {
	if !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
		return nil, "", badYAML
	}
	s := string(data)
	nl := "\n"
	if strings.HasPrefix(s, "---\r\n") {
		nl = "\r\n"
	}
	s, ok := strings.CutPrefix(s, "---"+nl)
	if !ok {
		return nil, "", errors.New("FRONT_MATTER")
	}
	head, body, ok := strings.Cut(s, nl+"---"+nl)
	if !ok {
		head, ok = strings.CutSuffix(s, nl+"---")
		if !ok {
			return nil, "", errors.New("FRONT_MATTER")
		}
	}
	f, e := decode([]byte(head))
	if e != nil {
		return nil, "", e
	}
	for _, k := range []string{"id", "title", "status", "priority", "created_date", "updated_date"} {
		if v, ok := f[k]; ok {
			if _, ok := v.(string); !ok || domain.Safe(f.text(k)) != f.text(k) {
				return nil, "", errors.New("INVALID_" + k)
			}
		}
	}
	if f.text("id") == "" || len(f.text("id")) > 256 || f.text("title") == "" {
		return nil, "", errors.New("INVALID_ID_OR_TITLE")
	}
	return f, criteria(body, nl), nil
}

func criteria(body, nl string) string {
	if !strings.Contains(body, "<!-- AC:BEGIN -->") {
		return body
	}
	lines := strings.Split(body, nl)
	if len(domain.CriteriaLines(lines)) > 0 {
		return body
	}
	fence := ""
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
		if s == "<!-- AC:BEGIN -->" {
			lines[i] = "## Acceptance Criteria" + nl + line
			break
		}
	}
	return strings.Join(lines, nl)
}

func sensitive(v any) bool {
	switch x := v.(type) {
	case fields:
		for k, v := range x {
			if secret.MatchString(k) || sensitive(v) {
				return true
			}
		}
	case []any:
		for _, v := range x {
			if sensitive(v) {
				return true
			}
		}
	case string:
		return unsafeLink.MatchString(x)
	}
	return false
}

func (p *Plan) metadata(file string, f fields) fields {
	out := fields{}
	for _, k := range slices.Sorted(maps.Keys(f)) {
		switch k {
		case "id", "title", "project_name", "statuses":
			continue
		}
		if secret.MatchString(k) || sensitive(f[k]) {
			p.warn(file, k, "UNSAFE_OMITTED")
			continue
		}
		switch k {
		case "status", "priority", "created_date", "updated_date", "labels", "assignee", "assignees", "parent_task_id", "parent", "dependencies":
		default:
			p.warn(file, k, "INERT_METADATA")
		}
		out[k] = f[k]
	}
	return out
}

func (p *Plan) date(file, key, raw string, fallback time.Time) time.Time {
	if raw == "" {
		return fallback
	}
	if t, e := time.Parse(time.RFC3339, raw); e == nil && !t.IsZero() {
		return t
	}
	for _, layout := range []string{"2006-01-02 15:04", "2006-01-02 15:04:05", "2006-01-02T15:04:05"} {
		if t, e := time.Parse(layout, raw); e == nil && !t.IsZero() {
			if p.options["timezone"] == "UTC" {
				return t
			}
			p.warn(file, key, "NAIVE_PRESERVED")
			return fallback
		}
	}
	p.warn(file, key, "RAW_DATE_PRESERVED")
	return fallback
}
