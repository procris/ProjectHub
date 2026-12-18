package portfolio

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"github.com/pelletier/go-toml/v2"
	"maps"
	"path"
	"slices"
	"strconv"
	"strings"
	"text/scanner"
)

const boot = "org.springframework.boot"

type coordinate struct {
	Group    string  `xml:"groupId"`
	Artifact string  `xml:"artifactId"`
	Version  string  `xml:"version"`
	Scope    string  `xml:"scope"`
	Type     string  `xml:"type"`
	Relative *string `xml:"relativePath"`
}
type pomFile struct {
	XMLName    xml.Name     `xml:"project"`
	Parent     coordinate   `xml:"parent"`
	Group      string       `xml:"groupId"`
	Artifact   string       `xml:"artifactId"`
	Version    string       `xml:"version"`
	Properties properties   `xml:"properties"`
	Deps       []coordinate `xml:"dependencies>dependency"`
	Managed    []coordinate `xml:"dependencyManagement>dependencies>dependency"`
	Profiles   []struct{}   `xml:"profiles>profile"`
}
type properties map[string]string

func (p *properties) UnmarshalXML(d *xml.Decoder, start xml.StartElement) error {
	*p = properties{}
	for {
		token, e := d.Token()
		if e != nil {
			return e
		}
		switch v := token.(type) {
		case xml.EndElement:
			return nil
		case xml.StartElement:
			var value string
			if err := d.DecodeElement(&value, &v); err != nil {
				return err
			}
			(*p)[v.Name.Local] = strings.TrimSpace(value)
		}
	}
}
func readPom(b []byte) (pomFile, error) {
	var p pomFile
	if bytes.Contains(b, []byte("<!DOCTYPE")) {
		return p, fmt.Errorf("unsafe XML")
	}
	err := xml.Unmarshal(b, &p)
	if p.XMLName.Space != "" && p.XMLName.Space != "http://maven.apache.org/POM/4.0.0" && p.XMLName.Space != "https://maven.apache.org/POM/4.0.0" {
		err = fmt.Errorf("namespace")
	}
	return p, err
}
func parentPath(file string, p coordinate) string {
	if p.Artifact == "" || p.Group == boot && p.Artifact == "spring-boot-starter-parent" {
		return ""
	}
	rel := "../pom.xml"
	if p.Relative != nil {
		rel = strings.TrimSpace(*p.Relative)
	}
	if rel == "" || strings.HasPrefix(rel, "/") || strings.ContainsAny(rel, ":\\") {
		return ""
	}
	f := path.Join(path.Dir(file), rel)
	if f == ".." || strings.HasPrefix(f, "../") {
		return ""
	}
	if path.Ext(f) != ".xml" {
		f = path.Join(f, "pom.xml")
	}
	return f
}
func relativeParent(file string, b []byte) string {
	p, _ := readPom(b)
	return parentPath(file, p.Parent)
}
func starter(g, a string) bool {
	return g == boot && (a == "spring-boot-starter" || strings.HasPrefix(a, "spring-boot-starter-"))
}
func (m *module) maven(file string) {
	var chain []pomFile
	var support []string
	props := properties{}
	seen := map[string]bool{}
	ambiguous := false
	for f := file; f != ""; {
		if seen[f] || len(chain) >= 16 {
			ambiguous = true
			m.problem(file, "PARENT_CYCLE")
			break
		}
		seen[f] = true
		p, e := readPom(m.tree.Files[f])
		if e != nil {
			m.problem(f, "INVALID_POM")
			ambiguous = true
			break
		}
		if len(chain) > 0 {
			wanted := chain[len(chain)-1].Parent
			if p.Artifact != wanted.Artifact || p.Group != "" && p.Group != wanted.Group || p.Version != "" && p.Version != wanted.Version {
				ambiguous = true
				m.problem(f, "PARENT_MISMATCH")
				break
			}
			support = append(support, f)
		}
		chain = append(chain, p)
		if len(p.Profiles) > 0 {
			ambiguous = true
		}
		for k, v := range p.Properties {
			if _, ok := props[k]; !ok {
				props[k] = v
			}
		}
		next := parentPath(f, p.Parent)
		if next != "" && m.tree.Files[next] == nil {
			ambiguous = true
			m.problem(file, "PARENT_UNAVAILABLE")
			break
		}
		f = next
	}
	if len(chain) == 0 {
		return
	}
	m.lang(file, "java", "manifest")
	resolve := func(raw string) (string, string) {
		if ambiguous {
			return "", "ambiguous"
		}
		v := strings.TrimSpace(raw)
		basis := "declaration"
		for range 16 {
			if !strings.HasPrefix(v, "${") || !strings.HasSuffix(v, "}") {
				break
			}
			basis = "local_property"
			v = props[v[2:len(v)-1]]
		}
		return v, basis
	}
	managed := ""
	for i, p := range chain {
		if p.Parent.Group == boot && p.Parent.Artifact == "spring-boot-starter-parent" {
			v, basis := resolve(p.Parent.Version)
			if managed == "" {
				managed = p.Parent.Version
			}
			m.record(file, "maven", "framework", "spring-boot", p.Parent.Version, v, basis, "parent/version", support...)
		}
		for _, d := range p.Managed {
			if d.Group == boot && d.Artifact == "spring-boot-dependencies" && d.Scope == "import" && d.Type == "pom" {
				v, basis := resolve(d.Version)
				m.record(file, "maven", "management", "spring-boot", d.Version, v, basis, fmt.Sprintf("parent[%d]/dependencyManagement", i), support...)
				if managed == "" {
					managed = d.Version
				} else if prior, _ := resolve(managed); prior != v {
					ambiguous = true
				}
			}
		}
	}
	for i, p := range chain {
		for j, d := range p.Deps {
			raw := d.Version
			if raw == "" && starter(d.Group, d.Artifact) {
				raw = managed
			}
			v, basis := resolve(raw)
			loc := fmt.Sprintf("parent[%d]/dependencies[%d]", i, j)
			m.dep(file, "maven", d.Group+"/"+d.Artifact, raw, v, basis, loc, support...)
			if starter(d.Group, d.Artifact) {
				m.record(file, "maven", "framework", "spring-boot", raw, v, basis, loc, support...)
			}
		}
	}
}

type token struct {
	value   string
	line    int
	literal bool
}

func tokens(b []byte) []token {
	var s scanner.Scanner
	s.Init(bytes.NewReader(b))
	s.Error = func(*scanner.Scanner, string) {}
	s.Mode = scanner.ScanIdents | scanner.ScanStrings | scanner.ScanRawStrings | scanner.ScanChars | scanner.ScanComments | scanner.SkipComments
	var out []token
	for k := s.Scan(); k != scanner.EOF; k = s.Scan() {
		v := s.TokenText()
		lit := k == scanner.String || k == scanner.Char || k == scanner.RawString
		if lit && len(v) >= 2 {
			v = v[1 : len(v)-1]
		}
		out = append(out, token{v, s.Position.Line, lit})
		if len(out) > 100000 {
			return nil
		}
	}
	return out
}
func (m *module) gradle(file string, b []byte) {
	ts := tokens(b)
	if len(ts) == 0 {
		if len(bytes.TrimSpace(b)) > 0 {
			m.problem(file, "GRADLE_SYNTAX")
		}
		return
	}
	props := map[string]string{}
	aliases := map[string]string{}
	var support []string
	for d := m.dir; ; d = path.Dir(d) {
		f := path.Join(d, "gradle.properties")
		if data := m.tree.Files[f]; data != nil {
			support = append(support, f)
			for _, line := range strings.Split(string(data), "\n") {
				k, v, ok := strings.Cut(line, "=")
				k = strings.TrimSpace(k)
				if ok && props[k] == "" {
					props[k] = strings.TrimSpace(v)
				}
			}
		}
		f = path.Join(d, "gradle/libs.versions.toml")
		if data := m.tree.Files[f]; data != nil {
			var cat struct {
				Versions map[string]string
				Plugins  map[string]map[string]any
			}
			if toml.Unmarshal(data, &cat) != nil {
				m.problem(f, "INVALID_CATALOG")
			} else {
				support = append(support, f)
				for _, k := range slices.Sorted(maps.Keys(cat.Plugins)) {
					plugin := cat.Plugins[k]
					if plugin["id"] != boot {
						continue
					}
					v, _ := plugin["version"].(string)
					if ref, ok := plugin["version"].(map[string]any); ok {
						v = cat.Versions[fmt.Sprint(ref["ref"])]
					}
					name := strings.NewReplacer("-", ".", "_", ".").Replace(k)
					if _, exists := aliases[name]; exists {
						v = ""
					}
					aliases[name] = v
				}
			}
		}
		if d == "." {
			break
		}
	}
	at := func(i int) token {
		if i < 0 || i >= len(ts) {
			return token{}
		}
		return ts[i]
	}
	var blocks []string
	for i, t := range ts {
		if t.literal {
			continue
		}
		if t.value == "{" {
			blocks = append(blocks, at(i-1).value)
			continue
		}
		if t.value == "}" {
			if len(blocks) > 0 {
				blocks = blocks[:len(blocks)-1]
			}
			continue
		}
		if len(blocks) != 1 {
			continue
		}
		j := i + 1
		if at(j).value == "(" {
			j++
		}
		raw, basis, loc := "", "declaration", strconv.Itoa(t.line)
		kind := "framework"
		name := "spring-boot"
		switch {
		case blocks[0] == "plugins" && t.value == "id" && at(j).literal && at(j).value == boot:
			j++
			if at(j).value == ")" {
				j++
			}
			if at(j).value == "version" {
				j++
				if at(j).value == "(" {
					j++
				}
				raw = at(j).value
				if !at(j).literal {
					raw = "$" + raw
				}
				j++
			}
		case blocks[0] == "plugins" && t.value == "alias":
			var parts []string
			for ; j < len(ts) && at(j).value != ")" && len(parts) < 30; j++ {
				parts = append(parts, at(j).value)
			}
			alias := strings.Join(parts, "")
			if !strings.HasPrefix(alias, "libs.plugins.") {
				continue
			}
			var ok bool
			raw, ok = aliases[strings.TrimPrefix(alias, "libs.plugins.")]
			if !ok {
				continue
			}
			basis = "catalog"
			j++
		case blocks[0] == "dependencies" && slices.Contains([]string{"api", "implementation", "compileOnly", "runtimeOnly", "testImplementation"}, t.value) && at(j).literal:
			parts := strings.Split(at(j).value, ":")
			if len(parts) < 2 {
				continue
			}
			if len(parts) == 3 {
				raw = parts[2]
			}
			name = parts[0] + "/" + parts[1]
			kind = "dependency"
			j++
		default:
			continue
		}
		if at(j).value == ")" {
			j++
		}
		if at(j).value == "apply" && (at(j+1).value == "false" || at(j+2).value == "false") {
			kind = "management"
		}
		v := raw
		if strings.HasPrefix(raw, "$") {
			v = props[strings.Trim(raw, "${}")]
			basis = "local_property"
		}
		if at(j).value == "+" {
			v = ""
		}
		m.record(file, "gradle", kind, name, raw, v, basis, loc, support...)
		if group, artifact, ok := strings.Cut(name, "/"); kind == "dependency" && ok && starter(group, artifact) {
			m.record(file, "gradle", "framework", "spring-boot", raw, v, basis, loc, support...)
		}
	}
}
