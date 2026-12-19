package actions

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func TestRegistry(t *testing.T) {
	saved := strings.Split("create task,create workspace-task,open project,open tasks,open board,open history,search projects,resume project", ",")
	seen := map[string]bool{}
	for _, a := range All {
		if a.Phrase == "" || a.ID != strings.ReplaceAll(a.Phrase, " ", ".") || a.Help == "" || a.Label == "" || a.Keys == "" || a.Page == "" || a.Context == "" || a.Preview == "" || a.Effect == "" {
			t.Errorf("incomplete metadata: %+v", a)
		}
		for _, key := range append([]string{a.Phrase, a.ID}, a.Aliases...) {
			got, ok := Lookup(strings.ToUpper(key))
			if seen[key] && a.ID != a.Phrase || !ok || got.ID != a.ID {
				t.Errorf("ambiguous %q", key)
			}
			seen[key] = true
		}
		if a.Saved != slices.Contains(saved, a.Phrase) {
			t.Errorf("saved: %s", a.ID)
		}
		defaults := map[string]string{}
		for _, arg := range a.Args {
			if arg.Default != "" {
				defaults[arg.Name] = arg.Default
			}
		}
		if err := Validate(a, defaults, true); err != nil {
			t.Errorf("%s: %v", a.ID, err)
		}
	}
	for _, phrase := range saved {
		if !seen[phrase] {
			t.Error(phrase)
		}
	}
	if All[0].Phrase != "create project" || All[1].Phrase != "create task" {
		t.Error("completion preference")
	}
	if _, ok := Lookup("create t"); ok {
		t.Error("prefix resolved")
	}
}

func TestValidate(t *testing.T) {
	a, _ := Lookup("create task")
	for _, bad := range []map[string]string{{"priority": "urgent"}, {"status": "closed"}, {"project": " "}, {"title": "a\x00b"}, {"confirm": "yes"}} {
		if Validate(a, bad, true) == nil {
			t.Errorf("accepted %v", bad)
		}
	}
	if err := Validate(a, map[string]string{"title": "Новая задача; $HOME", "body": "a\nb", "priority": "high", "status": "doing"}, false); err != nil {
		t.Fatal(err)
	}
	a.Args = []Arg{{Name: "input", Kind: "text", Required: true}}
	if Validate(a, nil, true) != nil || Validate(a, nil, false) == nil {
		t.Error("required field handling")
	}
}

func literal(e ast.Expr) string {
	if v, ok := e.(*ast.BasicLit); ok && v.Kind == token.STRING {
		s, _ := strconv.Unquote(v.Value)
		return s
	}
	return ""
}

func name(e ast.Expr) string {
	switch v := e.(type) {
	case *ast.Ident:
		return v.Name
	case *ast.SelectorExpr:
		return v.Sel.Name
	}
	return ""
}

// Count occurrences per function so a second use of an existing key on
// another page also requires review. Ignore comments, hints and test fixtures.
func bindings(t *testing.T) string {
	t.Helper()
	files, err := filepath.Glob("../tui/*.go")
	if err != nil || len(files) == 0 {
		t.Fatal("TUI sources missing", err)
	}
	var out strings.Builder
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), file, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		for _, decl := range f.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			// These switches decode mouse hit regions, display labels and
			// Markdown field names, respectively.
			if !ok || fn.Body == nil || fn.Name.Name == "mouse" || fn.Name.Name == "drawDialog" || fn.Name.Name == "commandFields" {
				continue
			}
			var keys []string
			record := func(e ast.Expr) {
				k := literal(e)
				if k == " " {
					k = "space"
				}
				if k != "" {
					keys = append(keys, k)
				}
			}
			isKey := func(e ast.Expr) bool { return slices.Contains([]string{"k", "key", "hotkey", "binding"}, name(e)) }
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				switch v := n.(type) {
				case *ast.SwitchStmt:
					if isKey(v.Tag) {
						for _, c := range v.Body.List {
							for _, e := range c.(*ast.CaseClause).List {
								record(e)
							}
						}
					}
				case *ast.BinaryExpr:
					if v.Op == token.EQL || v.Op == token.NEQ {
						if isKey(v.X) {
							record(v.Y)
						}
						if isKey(v.Y) {
							record(v.X)
						}
					}
				case *ast.IndexExpr:
					if name(v.X) == "actions" {
						record(v.Index)
					}
				case *ast.RangeStmt:
					if isKey(v.Key) && registersAction(v.Body) {
						if m, ok := v.X.(*ast.CompositeLit); ok {
							for _, e := range m.Elts {
								if kv, ok := e.(*ast.KeyValueExpr); ok {
									record(kv.Key)
								}
							}
						}
					}
				case *ast.CompositeLit:
					if mt, ok := v.Type.(*ast.MapType); ok {
						if _, ok := mt.Value.(*ast.FuncType); ok {
							for _, e := range v.Elts {
								if kv, ok := e.(*ast.KeyValueExpr); ok {
									record(kv.Key)
								}
							}
						}
					}
				case *ast.CallExpr:
					if slices.Contains([]string{"add", "bind", "hotkey"}, name(v.Fun)) && len(v.Args) > 1 {
						record(v.Args[0])
					}
				}
				return true
			})
			if len(keys) > 0 {
				slices.Sort(keys)
				fmt.Fprintf(&out, "%s:%s %s\n", filepath.Base(file), fn.Name, strings.Join(keys, " "))
			}
		}
	}
	return out.String()
}

func registersAction(body *ast.BlockStmt) bool {
	found := false
	ast.Inspect(body, func(n ast.Node) bool {
		if index, ok := n.(*ast.IndexExpr); ok && name(index.X) == "actions" {
			found = true
		}
		return !found
	})
	return found
}

func TestActionMap(t *testing.T) {
	const path = "../../docs/action-map.md"
	var b strings.Builder
	b.WriteString(`# Built-in action map

Use the phrase or stable ID to look up an operation. Keys show the normal
entry point within the named page. A route opens its owning workflow when a
selection, draft or confirmation is needed. A project argument selects one
target; checked projects belong to the selection review. Only rows marked **yes**
are available as saved internal actions.

` + "`TestRegistry` checks metadata and lookup. `TestValidate` checks argument validation.\n" +
		"`TestActionMap` checks every row and the keyboard inventory below. These are\n" +
		"inventory checks; executing the TUI workflows requires separate integration tests.\n\n" +
		"| Binding | Page | ID | Phrase | Arguments | Required context | Route / result | Effect | Saved | Test |\n" +
		"|---|---|---|---|---|---|---|---|---|---|\n")
	known := map[string]bool{}
	for _, a := range All {
		var args []string
		for _, arg := range a.Args {
			kind := arg.Kind
			if len(arg.Values) > 0 {
				kind = strings.Join(arg.Values, "/")
			}
			if arg.Default != "" {
				kind += " (default " + arg.Default + ")"
			}
			args = append(args, "--"+arg.Name+" "+kind)
		}
		save := "—"
		if a.Saved {
			save = "yes"
		}
		fmt.Fprintf(&b, "| %s | %s | `%s` | `%s` | %s | %s | %s | %s | %s | TestRegistry |\n", a.Keys, a.Page, a.ID, a.Phrase, strings.Join(args, "; "), a.Context, a.Help, a.Effect, save)
		for _, k := range strings.Fields(strings.ToLower(a.Keys)) {
			known[k] = true
		}
	}
	b.WriteString(`
## Keyboard inventory

Arrows, Home/End, PgUp/PgDn, Tab/Shift+Tab, Alt+1–5 and g then 1–5
move the cursor, scroll or focus controls. Text entry, paste, deletion,
completion and editor navigation stay with the active input. Enter/Space
choose an option, Ctrl+S submits the active draft for validation or review,
F3 opens the full dialog error, and Esc dismisses the active view.
These controls cannot supply consent through arguments.
The table lists context-specific operations on those keys separately.

The following source inventory tracks key comparisons, switch cases and
dialog registrations, including repeated uses and input mechanics. Review
each change against the table before regenerating with
` + "`UPDATE_ACTION_MAP=1 go test ./internal/actions -run TestActionMap -count=1`.\n\n```text\n")
	snapshot := bindings(t)
	b.WriteString(snapshot)
	b.WriteString("```\n")
	missing := map[string]bool{}
	for _, line := range strings.Split(strings.TrimSpace(snapshot), "\n") {
		for _, k := range strings.Fields(line)[1:] {
			if !known[k] && !slices.Contains(strings.Fields("up down home end pgup pgdown shift+tab g ctrl+home ctrl+end delete backspace ctrl+s ctrl+a ctrl+u f3"), k) {
				missing[k] = true
			}
		}
	}
	if len(missing) > 0 {
		t.Errorf("unmapped keys: %v", slices.Sorted(maps.Keys(missing)))
	}
	if os.Getenv("UPDATE_ACTION_MAP") == "1" {
		if err := os.WriteFile(path, []byte(b.String()), 0644); err != nil {
			t.Fatal(err)
		}
	}
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(content) != b.String() {
		old := strings.Split(string(content), "\n")
		for i, line := range strings.Split(b.String(), "\n") {
			if i >= len(old) || line != old[i] {
				t.Fatalf("review action-map.md:%d; current inventory: %s", i+1, line)
			}
		}
		t.Fatal("stale action map")
	}
}
