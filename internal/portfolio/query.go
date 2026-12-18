// Package portfolio separates immutable search evidence from filesystem refresh.
package portfolio

import (
	"fmt"
	. "github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/i18n"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

type Query struct {
	Raw, Phrase, Language, Framework, Dependency, Version, Repo, Stage, Text string
	Tags                                                                     []string
}
type Evidence struct {
	Project    string   `json:"project_id"`
	Repo       string   `json:"repo_id,omitempty"`
	Module     string   `json:"module,omitempty"`
	Ecosystem  string   `json:"ecosystem,omitempty"`
	Kind       string   `json:"kind"`
	Name       string   `json:"name"`
	Declared   string   `json:"declared,omitempty"`
	Version    string   `json:"version,omitempty"`
	Basis      string   `json:"basis"`
	Confidence string   `json:"confidence"`
	Path       string   `json:"path"`
	Locator    string   `json:"locator"`
	Supporting []string `json:"supporting,omitempty"`
	Hash       string   `json:"fingerprint"`
	Freshness  string   `json:"freshness"`
	Reason     string   `json:"reason"`
	Resource   string   `json:"resource_id,omitempty"`
	Count      int      `json:"count,omitempty"`
	Excerpt    string   `json:"-"`
}
type Document struct {
	Evidence
	Text string `json:"-"`
}
type Index struct {
	Rows          map[string][]Evidence
	Documents     map[string][]Document
	Problems      map[string][]string
	Cache         map[string][]Evidence
	Reads, Parsed int
}
type Result struct {
	ID      string     `json:"project_id"`
	Repos   []string   `json:"repository_ids"`
	Matches []Evidence `json:"matches"`
	Hints   []string   `json:"starter_hints,omitempty"`
}
type Coverage struct {
	Complete    bool     `json:"complete"`
	Unavailable []string `json:"unavailable"`
}
type Report struct {
	Schema     int      `json:"schema"`
	Query      string   `json:"query"`
	Results    []Result `json:"results"`
	Unresolved []Result `json:"unresolved"`
	Coverage   Coverage `json:"coverage"`
	Count      int      `json:"count"`
	Unknown    int      `json:"unknown_count"`
}

var keyPattern = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_-]*$`)
var stable = regexp.MustCompile(`^(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)$`)
var wildcard = regexp.MustCompile(`^(0|[1-9]\d*)(\.(0|[1-9]\d*))?\.x$`)
var nonstable = regexp.MustCompile(`(?i)^\d+\.\d+\.\d+([-._]?(alpha|beta|milestone|rc|snapshot|dev|m|pre)\b.*|[-._]?(alpha|beta|rc|m|dev)\d+.*|-[0-9A-Za-z.-]+)$`)

func Parse(raw, filter string) (Query, error) {
	q := Query{Raw: raw}
	fail := func(pos int, reason string) (Query, error) {
		return Query{}, fmt.Errorf(i18n.T("Position %d: %s"), utf8.RuneCountInString(raw[:pos])+1, i18n.T(reason))
	}
	var free []string
	structured := false
	for i := 0; i < len(raw); {
		r, n := utf8.DecodeRuneInString(raw[i:])
		if unicode.IsSpace(r) {
			i += n
			continue
		}
		start := i
		var token strings.Builder
		quoted, literal := false, raw[i] == '"'
		for i < len(raw) {
			r, n = utf8.DecodeRuneInString(raw[i:])
			if !quoted && unicode.IsSpace(r) {
				break
			}
			if r == '"' {
				quoted = !quoted
				i++
				continue
			}
			if quoted && r == '\\' {
				i++
				if i == len(raw) || raw[i] != '"' && raw[i] != '\\' {
					return fail(i-1, "Escape only quotes or backslashes")
				}
				r = rune(raw[i])
			}
			token.WriteRune(r)
			i += n
		}
		if quoted {
			return fail(start, "Close the quoted value")
		}
		value := token.String()
		key, v, ok := strings.Cut(value, ":")
		if literal || !ok || !keyPattern.MatchString(key) || strings.HasPrefix(v, "//") || len(key) == 1 && (strings.HasPrefix(v, "/") || strings.HasPrefix(v, `\`)) {
			free = append(free, value)
			continue
		}
		structured = true
		key = strings.ToLower(key)
		if strings.TrimSpace(v) == "" {
			return fail(start, "Supply a filter value")
		}
		var dst *string
		switch key {
		case "lang":
			dst = &q.Language
			v = strings.ToLower(v)
			switch v {
			case "py":
				v = "python"
			case "js":
				v = "javascript"
			case "ts":
				v = "typescript"
			case "golang":
				v = "go"
			}
		case "framework":
			dst = &q.Framework
			v = strings.ToLower(v)
			switch v {
			case "springboot", "spring boot":
				v = "spring-boot"
			case "next.js", "nextjs":
				v = "next"
			}
		case "dep":
			dst = &q.Dependency
		case "repo":
			dst = &q.Repo
		case "text":
			dst = &q.Text
			v = normalize(v)
		case "tag":
			q.Tags = append(q.Tags, strings.ToLower(v))
			continue
		case "stage":
			dst = &q.Stage
			if !slices.Contains([]string{"idea", "research", "active", "maintenance", "paused", "archived"}, v) || filter != "" && filter != "warnings" && filter != v {
				return fail(start, "Choose one valid stage or clear F")
			}
		case "version":
			dst = &q.Version
			if !stable.MatchString(v) && !wildcard.MatchString(v) && v != "unknown" {
				return fail(start, "Use 3.2.5, 3.x, 3.2.x or unknown")
			}
		default:
			return fail(start, "Unknown filter; quote literal text")
		}
		if *dst != "" {
			return fail(start, "Use this filter once")
		}
		*dst = v
	}
	if q.Framework != "" && q.Dependency != "" || q.Version != "" && q.Framework == "" && q.Dependency == "" {
		return fail(0, "Choose one framework or dependency for version")
	}
	q.Phrase = strings.ToLower(strings.Join(free, " "))
	if !structured && !strings.Contains(raw, `"`) {
		q.Phrase = strings.ToLower(raw)
	}
	if q.Stage == "" && filter != "warnings" {
		q.Stage = filter
	}
	return q, nil
}
func normalize(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), " ")) }
func (q Query) Metadata(p *Project, filter string) bool {
	if q.Stage != "" && q.Stage != p.Stage || q.Stage == "" && p.Stage == "archived" || filter == "warnings" && len(p.Reasons) == 0 {
		return false
	}
	for _, tag := range q.Tags {
		if !slices.ContainsFunc(p.Tags, func(v string) bool { return strings.EqualFold(tag, v) }) {
			return false
		}
	}
	return q.Phrase == "" || strings.Contains(strings.ToLower(strings.Join([]string{p.ID, p.Title, p.Next, strings.Join(p.Tags, " ")}, " ")), q.Phrase)
}
func (q Query) Code() bool {
	return q.Language != "" || q.Dependency != "" || q.Framework != "" || q.Repo != ""
}
func (q Query) version(e Evidence) (match, unknown bool) {
	if q.Version == "" {
		return true, false
	}
	if e.Version == "" {
		return q.Version == "unknown", q.Version != "unknown"
	}
	if !stable.MatchString(e.Version) {
		return false, false
	}
	if strings.HasSuffix(q.Version, ".x") {
		return strings.HasPrefix(e.Version, strings.TrimSuffix(q.Version, "x")), false
	}
	return q.Version == e.Version, false
}
func (r *Result) add(e Evidence) {
	if e.Repo != "" && !slices.Contains(r.Repos, e.Repo) {
		r.Repos = append(r.Repos, e.Repo)
	}
	r.Matches = append(r.Matches, e)
}
func (q Query) Search(c Catalog, x Index, filter, only string) Report {
	out := Report{Schema: 1, Query: q.Raw, Results: []Result{}, Unresolved: []Result{}, Coverage: Coverage{true, []string{}}}
	if len(c.Diagnostics) > 0 {
		out.Coverage.Unavailable = append(out.Coverage.Unavailable, "CATALOG_DIAGNOSTICS")
	}
	for _, p := range c.Projects {
		if only != "" && p.ID != only || !q.Metadata(p, filter) {
			continue
		}
		var repo string
		if q.Repo != "" {
			for _, r := range p.Repos {
				if !r.Inactive && r.ID == q.Repo {
					repo = r.ID
					break
				}
			}
			if repo == "" {
				for _, r := range p.Repos {
					if !r.Inactive && r.Title == q.Repo {
						if repo != "" {
							repo = ""
							out.Coverage.Unavailable = append(out.Coverage.Unavailable, p.ID+":AMBIGUOUS_REPO")
							break
						}
						repo = r.ID
					}
				}
			}
			if repo == "" {
				continue
			}
		}
		for _, problem := range x.Problems[p.ID] {
			if strings.HasPrefix(problem, "doc:") && q.Text != "" || !strings.HasPrefix(problem, "doc:") && q.Code() && (repo == "" || strings.HasPrefix(problem, repo+":")) {
				out.Coverage.Unavailable = append(out.Coverage.Unavailable, p.ID+":"+problem)
			}
		}
		row, unknown := Result{ID: p.ID, Repos: []string{}, Matches: []Evidence{}}, Result{ID: p.ID}
		if q.Text != "" {
			for _, doc := range x.Documents[p.ID] {
				if n := strings.Count(doc.Text, q.Text); n > 0 {
					e := doc.Evidence
					e.Count = n
					at := strings.Index(doc.Text, q.Text)
					s := doc.Text[max(0, at-45):min(len(doc.Text), at+100)]
					e.Excerpt = Safe(strings.ToValidUTF8(s, ""))
					row.add(e)
				}
			}
			if len(row.Matches) == 0 {
				continue
			}
		}
		rows := x.Rows[p.ID]
		if q.Language == "" && q.Framework == "" && q.Dependency == "" {
			rows = nil
		}
		langs := map[[2]string]bool{}
		if q.Language != "" {
			for _, e := range rows {
				if e.Kind == "language" && e.Name == q.Language {
					langs[[2]string{e.Repo, e.Module}] = true
				}
			}
		}
		matched := q.Language == "" && q.Framework == "" && q.Dependency == ""
		if matched && repo != "" {
			row.Repos = append(row.Repos, repo)
		}
		for _, e := range rows {
			if repo != "" && e.Repo != repo || q.Language != "" && !langs[[2]string{e.Repo, e.Module}] {
				continue
			}
			switch {
			case q.Framework != "":
				if e.Kind != "framework" || e.Name != q.Framework {
					continue
				}
			case q.Dependency != "":
				name := q.Dependency
				if e.Ecosystem == "python" {
					name = pythonName(name)
				}
				if e.Kind != "dependency" || e.Name != name {
					continue
				}
			case q.Language != "":
				if e.Kind != "language" || e.Name != q.Language {
					continue
				}
			default:
				continue
			}
			if ok, u := q.version(e); ok {
				row.add(e)
				matched = true
			} else if u {
				unknown.add(e)
			}
		}
		if len(unknown.Matches) > 0 {
			out.Unresolved = append(out.Unresolved, unknown)
		}
		if matched {
			for _, s := range p.Starters {
				for _, in := range s.Inputs {
					if in.Technology != "" {
						row.Hints = append(row.Hints, Safe(in.Technology+" "+in.Version+" "+in.Module))
					}
				}
			}
			out.Results = append(out.Results, row)
		}
	}
	slices.Sort(out.Coverage.Unavailable)
	out.Coverage.Complete = len(out.Coverage.Unavailable) == 0
	out.Count = len(out.Results)
	out.Unknown = len(out.Unresolved)
	return out
}

var separators = regexp.MustCompile(`[-_.]+`)

func pythonName(s string) string { return separators.ReplaceAllString(strings.ToLower(s), "-") }
func Describe(e Evidence) string {
	name := e.Name
	if name == "spring-boot" {
		name = "Spring Boot"
	}
	if e.Resource != "" {
		return fmt.Sprintf("%s · %s %s ×%d", e.Resource, e.Path, e.Locator, e.Count)
	}
	return Safe(strings.TrimSpace(name+" "+e.Version) + " · " + e.Repo + "/" + e.Module + " · " + e.Path + " " + e.Locator + " · " + e.Basis + " " + e.Reason)
}
