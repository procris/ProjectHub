// Package i18n provides the interface language for one phub process.
// English source strings double as keys and as the fallback translation.
package i18n

import (
	"bytes"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"time"
	"unicode"

	"go.yaml.in/yaml/v3"
)

//go:embed packs/ru.yaml
var russian []byte

type Pack struct {
	Code     string
	Name     string
	Plural   string
	Messages map[string]string
}

var english = Pack{Code: "en", Name: "English"}
var active atomic.Pointer[Pack]
var codePattern = regexp.MustCompile(`^[a-z]{2,3}(-[a-z0-9]{2,8})*$`)
var verbs = regexp.MustCompile(`%[sdvw%]`)

func ValidCode(s string) bool { return len(s) <= 32 && codePattern.MatchString(s) }

// Published dictionaries are immutable: scans can finish while the user
// switches the language. The TUI requests a fresh scan after a switch.
func Use(p Pack) { active.Store(&p) }
func Current() Pack {
	if p := active.Load(); p != nil {
		return *p
	}
	return english
}
func T(key string) string {
	if value := Current().Messages[key]; value != "" {
		return value
	}
	return key
}
func Month(month time.Month, short bool) string {
	key := "January February March April May June July August September October November December"
	if short {
		key = "Jan Feb Mar Apr May Jun Jul Aug Sep Oct Nov Dec"
	}
	months := strings.Fields(T(key))
	if len(months) != 12 {
		months = strings.Fields(key)
	}
	return months[month-1]
}

func Count(n int, one, many string) string {
	p := Current()
	word := many
	if n == 1 {
		word = one
	}
	if p.Plural == "slavic" && (n%100 < 11 || n%100 > 14) {
		switch n % 10 {
		case 1:
			word = one
		case 2, 3, 4:
			if p.Messages[many+".few"] != "" {
				word = many + ".few"
			}
		}
	}
	if translated := p.Messages[word]; translated != "" {
		word = translated
	} else if n != 1 {
		word = many
	}
	return fmt.Sprintf("%d %s", n, word)
}

func unsafeText(s string) bool {
	return strings.IndexFunc(s, func(r rune) bool { return unicode.IsControl(r) && r != '\n' || unicode.In(r, unicode.Bidi_Control) }) >= 0
}
func parse(code string, data []byte) (Pack, error) {
	var p Pack
	d := yaml.NewDecoder(bytes.NewReader(data))
	d.KnownFields(true)
	if err := d.Decode(&p); err != nil {
		return Pack{}, err
	}
	if d.Decode(new(any)) != io.EOF || !ValidCode(code) || code != p.Code || strings.TrimSpace(p.Name) == "" || unsafeText(p.Name) || strings.Contains(p.Name, "\n") || len(p.Messages) == 0 || !slices.Contains([]string{"", "simple", "slavic"}, p.Plural) {
		return Pack{}, errors.New(T("Invalid language pack"))
	}
	for k, v := range p.Messages {
		// Never accept a translator-supplied width, index, or extra argument.
		if strings.TrimSpace(v) == "" || unsafeText(v) || unsafeText(k) || strings.Count(k, "\n") != strings.Count(v, "\n") ||
			strings.Count(v, "%") != strings.Count(k, "%") || !slices.Equal(verbs.FindAllString(k, -1), verbs.FindAllString(v, -1)) {
			return Pack{}, fmt.Errorf("%s: %q", T("Invalid language pack"), k)
		}
	}
	return p, nil
}

func Load(home string) ([]Pack, []string) {
	packs := []Pack{english}
	var problems []string
	add := func(code string, data []byte) {
		p, err := parse(code, data)
		if err != nil {
			problems = append(problems, code+".yaml: "+err.Error())
			return
		}
		packs = append(packs, p)
	}
	if russianError == nil {
		packs = append(packs, russianPack)
	} else {
		problems = append(problems, russianError.Error())
	}
	root, err := os.OpenRoot(home)
	if errors.Is(err, fs.ErrNotExist) {
		return packs, problems
	}
	if err != nil {
		return packs, append(problems, err.Error())
	}
	defer root.Close()
	files, err := fs.ReadDir(root.FS(), "languages")
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		problems = append(problems, err.Error())
	}
	for _, file := range files {
		code, ok := strings.CutSuffix(file.Name(), ".yaml")
		if !ok {
			continue
		}
		info, err := file.Info()
		if err != nil || !info.Mode().IsRegular() || info.Size() > 1<<20 || !ValidCode(code) || code == "en" || code == "ru" {
			problems = append(problems, file.Name()+": "+T("Invalid language pack"))
			continue
		}
		data, err := root.ReadFile("languages/" + file.Name())
		if err != nil {
			problems = append(problems, err.Error())
			continue
		}
		add(code, data)
	}
	return packs, problems
}

func Select(packs []Pack, code string) error {
	for _, p := range packs {
		if p.Code == code {
			Use(p)
			return nil
		}
	}
	Use(english)
	return fmt.Errorf(T("Unknown language pack: %s"), code)
}

// Install copies a validated data file only. Existing files are never replaced.
func Install(home, path string) error {
	name := filepath.Base(path)
	code, ok := strings.CutSuffix(name, ".yaml")
	if !filepath.IsAbs(path) || !ok || !ValidCode(code) || code == "en" || code == "ru" {
		return errors.New(T("Invalid language pack"))
	}
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() > 1<<20 {
		return errors.New(T("Invalid language pack"))
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if _, err = parse(code, data); err != nil {
		return err
	}
	root, err := os.OpenRoot(home)
	if err != nil {
		return err
	}
	defer root.Close()
	if err = root.MkdirAll("languages", 0700); err != nil {
		return err
	}
	dest := "languages/" + name
	file, err := root.OpenFile(dest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	_, err = file.Write(data)
	if err == nil {
		err = file.Sync()
	}
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		root.Remove(dest)
	}
	return err
}

func WorkspaceTitle(title string) string {
	if title == "Personal projects" || title != "" && title == russianPack.Messages["Personal projects"] {
		return T("Personal projects")
	}
	return title
}

var russianPack, russianError = parse("ru", russian)
