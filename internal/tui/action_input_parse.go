package tui

import (
	"fmt"
	"slices"
	"strings"
	"unicode"

	"github.com/procris/ProjectHub/internal/actions"
	"github.com/procris/ProjectHub/internal/i18n"
)

// Offsets are rune indices in the committed line, including any delimiters.
type actionToken struct {
	value      string
	start, end int
	quoted     bool
}

func actionError(pos int, message string) error {
	return fmt.Errorf(i18n.T("Column %d: %s"), pos+1, message)
}

// Only quoted values interpret escapes, and only for the delimiter or a
// backslash. In particular punctuation, paths and substitutions stay data.
func lexAction(line []rune) ([]actionToken, error) {
	var tokens []actionToken
	for i := 0; i < len(line); {
		if unicode.IsSpace(line[i]) {
			i++
			continue
		}
		t := actionToken{start: i}
		var b strings.Builder
		var quote rune
		for i < len(line) {
			r := line[i]
			if r == 0 {
				return tokens, actionError(i, i18n.T("NUL is not allowed"))
			}
			if quote != 0 {
				if r == quote {
					quote = 0
					i++
					if i < len(line) && !unicode.IsSpace(line[i]) {
						return tokens, actionError(i, i18n.T("Expected a space"))
					}
					break
				}
				if r == '\\' && i+1 < len(line) && (line[i+1] == quote || line[i+1] == '\\') {
					i++
					r = line[i]
				}
			} else if unicode.IsSpace(r) {
				break
			} else if r == '"' || r == '\'' {
				if i != t.start {
					return tokens, actionError(i, i18n.T("Unexpected quote"))
				}
				quote, t.quoted = r, true
				i++
				continue
			}
			b.WriteRune(r)
			i++
		}
		t.value, t.end = b.String(), i
		tokens = append(tokens, t)
		if quote != 0 {
			return tokens, actionError(t.start, i18n.T("Unclosed quote"))
		}
	}
	return tokens, nil
}

func actionPhrase(tokens []actionToken) (actions.Action, int, bool) {
	var words []string
	for _, t := range tokens {
		if t.quoted || strings.HasPrefix(t.value, "--") {
			break
		}
		words = append(words, strings.ToLower(t.value))
	}
	// Try exact phrases only. Extra positional arguments are never ignored.
	for n := min(len(words), maxActionWords); n > 0; n-- {
		if a, ok := actions.Lookup(strings.Join(words[:n], " ")); ok {
			return a, n, true
		}
	}
	return actions.Action{}, 0, false
}

var maxActionWords = func() int {
	n := 1
	for _, a := range actions.All {
		for _, phrase := range slices.Concat([]string{a.Phrase}, a.Aliases) {
			n = max(n, len(strings.Fields(phrase)))
		}
	}
	return n
}()

func actionFlag(a actions.Action, t actionToken) (actions.Arg, bool) {
	for _, arg := range a.Args {
		if !t.quoted && strings.EqualFold(t.value, "--"+arg.Name) {
			return arg, true
		}
	}
	return actions.Arg{}, false
}

func parseAction(line []rune) (actions.Action, map[string]string, error) {
	tokens, err := lexAction(line)
	if err != nil {
		return actions.Action{}, nil, err
	}
	a, n, ok := actionPhrase(tokens)
	if !ok {
		pos := 0
		if len(tokens) > 0 {
			pos = tokens[len(tokens)-1].start
		}
		return a, nil, actionError(pos, i18n.T("Unknown or incomplete action · ? All commands"))
	}
	args := map[string]string{}
	for i := n; i < len(tokens); i += 2 {
		t := tokens[i]
		arg, ok := actionFlag(a, t)
		if !ok {
			return a, nil, actionError(t.start, i18n.T("Unsupported argument")+": "+t.value)
		}
		if _, exists := args[arg.Name]; exists {
			return a, nil, actionError(t.start, i18n.T("Repeated argument")+": "+t.value)
		}
		if i+1 == len(tokens) || !tokens[i+1].quoted && strings.HasPrefix(tokens[i+1].value, "--") {
			return a, nil, actionError(t.end, i18n.T("Expected a value")+": "+t.value)
		}
		value := tokens[i+1]
		args[arg.Name] = value.value
		if err := actions.Validate(a, args, true); err != nil {
			message := i18n.T(err.Error())
			if len(arg.Values) > 0 {
				message = t.value + ": " + i18n.T("Expected a value") + " · " + strings.Join(arg.Values, " | ")
			}
			return a, nil, actionError(value.start, message)
		}
	}
	return a, args, nil
}

// Complete exactly one token. Keep registry order except for the two
// documented defaults and exact matches.
func actionOptions(tokens []actionToken, prefix string, projects []string) []string {
	var options []string
	seen := map[string]bool{}
	lower := strings.ToLower(prefix)
	add := func(word string) {
		if !strings.HasPrefix(strings.ToLower(word), lower) || seen[word] {
			return
		}
		seen[word] = true
		options = append(options, word)
	}
	if a, n, ok := actionPhrase(tokens); ok {
		tail := tokens[n:]
		if len(tail)%2 != 0 {
			arg, _ := actionFlag(a, tail[len(tail)-1])
			for _, value := range arg.Values {
				add(value)
			}
			if arg.Name == "project" {
				for _, id := range projects {
					if strings.HasPrefix(id, prefix) {
						add(id)
					}
				}
			}
			return options
		}
		for _, arg := range a.Args {
			used := slices.ContainsFunc(tail, func(t actionToken) bool { return !t.quoted && strings.EqualFold(t.value, "--"+arg.Name) })
			if !used {
				add("--" + arg.Name)
			}
		}
	}
	if len(tokens) >= maxActionWords {
		return options
	}
	preferred := ""
	if len(tokens) == 0 {
		preferred = "create"
	} else if len(tokens) == 1 && strings.EqualFold(tokens[0].value, "create") {
		preferred = "project"
	}
	for _, a := range actions.All {
		for _, phrase := range slices.Concat([]string{a.Phrase}, a.Aliases) {
			words := strings.Fields(phrase)
			if len(words) > len(tokens) && slices.EqualFunc(tokens, words[:len(tokens)], func(t actionToken, s string) bool { return !t.quoted && strings.EqualFold(t.value, s) }) {
				add(words[len(tokens)])
			}
		}
	}
	for i, word := range options {
		if word == preferred || strings.EqualFold(word, prefix) {
			options[0], options[i] = word, options[0]
			if strings.EqualFold(word, prefix) {
				break
			}
		}
	}
	return options
}
