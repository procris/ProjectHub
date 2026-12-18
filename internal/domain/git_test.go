package domain

import (
	"strings"
	"testing"
)

func TestGitPrefixCollision(t *testing.T) {
	a, b := "12345678"+strings.Repeat("a", 32), "12345678"+strings.Repeat("b", 32)
	r := Repo{Scan: Scan{Last: Event{SHA: a}, Log: []Commit{{SHA: b, Abbrev: b[:7]}}}}
	if r.Prefix(a) != a[:9] || r.Prefix(b) != b[:9] {
		t.Fatalf("ambiguous prefixes %q %q", r.Prefix(a), r.Prefix(b))
	}
	r.Last = Event{}
	if r.Prefix(b) != b[:7] || r.Prefix(strings.Repeat("c", 40)) != "cccccccc" {
		t.Fatal("expected Git abbreviation and eight-digit fallback")
	}
}
