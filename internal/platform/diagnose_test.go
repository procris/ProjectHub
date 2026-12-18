package platform

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestDiagnoseFailures(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "absent")
	roots := map[string]string{"dev": dir, "old": missing}
	for _, tc := range []struct{ raw, category, failed string }{
		{"root://none/repo", "missing-mapping", "none"},
		{"root://old/repo", "missing-root", "absent"},
		{"root://dev/absent/repo", "missing-child", "absent"},
		{filepath.Join(missing, "repo"), "missing-child", "absent"},
		{"root://dev/../repo", "unsafe-path", "repo"},
	} {
		r := Diagnose(tc.raw, roots)
		if r.Category != tc.category || r.Err == nil || r.Resolved != "" || r.Suggestion == "" ||
			r.Operation == "" || filepath.Base(r.Failed) != tc.failed {
			t.Fatalf("%+v", r)
		}
		_, err := Resolve(tc.raw, roots)
		if err == nil || !strings.HasSuffix(r.Err.Error(), err.Error()) {
			t.Fatalf("Resolve: %v; Diagnose: %v", err, r.Err)
		}
		if tc.failed == "absent" {
			var pe *os.PathError
			if !errors.As(r.Err, &pe) || !errors.Is(r.Err, os.ErrNotExist) || r.Operation != pe.Op || r.Failed != pe.Path {
				t.Fatal(r)
			}
		}
	}
	var r PathReport
	r.filesystemFailure(fmt.Errorf("wrapped: %w", &os.PathError{Op: "open", Path: dir, Err: os.ErrPermission}))
	if r.Category != "permission" || r.Operation != "open" || r.Failed != dir {
		t.Fatal(r)
	}
}

func TestDiagnoseLinks(t *testing.T) {
	dir := t.TempDir()
	roots := map[string]string{"dev": dir}
	for name, target := range map[string]string{"valid": ".", "broken": "absent", "outside": t.TempDir()} {
		if err := os.Symlink(target, filepath.Join(dir, name)); err != nil {
			t.Skip(err)
		}
	}
	for suffix, want := range map[string]string{
		"valid": "ok", "valid/missing": "missing-child", "broken/repo": "dangling-link", "outside": "outside-root",
	} {
		r := Diagnose("root://dev/"+suffix, roots)
		if r.Category != want || (r.Err == nil) != (want == "ok") ||
			(want == "ok" && r.Resolved != r.Root) || (want == "dangling-link" && filepath.Base(r.Failed) != "broken") {
			t.Fatalf("%+v", r)
		}
	}
}

func TestDiagnoseLiteralEscape(t *testing.T) {
	if filepath.Separator != '/' {
		t.Skip("backslash is a separator")
	}
	dir := t.TempDir()
	roots := map[string]string{"dev": dir}
	for _, name := range []string{"Мой проект", `Мой\ проект`, "Мой проект "} {
		path := filepath.Join(dir, name)
		raw := "root://dev/" + name
		before := Diagnose(raw, roots)
		if before.Category != "missing-child" || before.Raw != raw || filepath.Base(before.Candidate) != name {
			t.Fatal(before)
		}
		if err := os.Mkdir(path, 0700); err != nil {
			t.Fatal(err)
		}
		for _, input := range []string{raw, path} {
			r := Diagnose(input, roots)
			if r.Err != nil || r.Raw != input || filepath.Base(r.Resolved) != name || r.Suggestion != "" {
				t.Fatal(r)
			}
		}
	}
}

func TestRedactedPathReport(t *testing.T) {
	dir := t.TempDir()
	for _, raw := range []string{"root://private/secret", filepath.Join(dir, "secret")} {
		r := Diagnose(raw, map[string]string{"private": dir})
		got := r.Redacted("repo-id")
		for _, want := range []string{"v0.8.0", runtime.GOOS, "stage=resolve", "repo-id", "missing-child"} {
			if !strings.Contains(got, want) {
				t.Fatal(got)
			}
		}
		for _, private := range []string{"private", "secret", dir, r.Err.Error()} {
			if strings.Contains(got, private) {
				t.Fatal(got)
			}
		}
	}
}
