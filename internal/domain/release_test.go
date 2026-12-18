package domain

import (
	"testing"
	"time"
)

func TestClassify(t *testing.T) {
	for _, c := range []struct {
		observations Comparison
		expected     string
	}{
		{Comparison{Failed: true}, "unknown"}, {Comparison{Empty: true}, "empty"}, {Comparison{Tip: "b"}, "first_pending"}, {Comparison{Base: "b", Tip: "b"}, "current"}, {Comparison{Base: "a", Tip: "b", Ahead: true, Files: 2}, "pending"}, {Comparison{Base: "a", Tip: "b", Ahead: true}, "equivalent"}, {Comparison{Base: "a", Tip: "b", Behind: true}, "ref_behind"}, {Comparison{Base: "a", Tip: "b", Complete: true}, "diverged"}, {Comparison{Base: "a", Tip: "b"}, "unknown"},
	} {
		if got := Classify(Policy{Enabled: true, Initial: "never"}, c.observations); got != c.expected {
			t.Errorf("%+v => %s", c, got)
		}
		if Classify(Policy{}, c.observations) != "disabled" {
			t.Error("контроль отключён")
		}
	}
}
func TestGroups(t *testing.T) {
	p := Project{}
	p.ID = "demo"
	for i, s := range []string{"current", "first_pending", "unknown"} {
		r := Repo{ID: []string{"a", "b", "c"}[i], Release: Policy{Enabled: true, Target: "production"}}
		r.State = s
		p.Repos = append(p.Repos, r)
	}
	p.Repos[0].Release.Target = "package"
	p.Explain()
	if len(p.Reasons) != 2 || p.Reasons[0].Code != "FIRST_RELEASE_PENDING" {
		t.Fatal(p.Reasons)
	}
	p.Repos[0].Release.Target = "production"
	p.Explain()
	if len(p.Reasons) != 2 || p.Reasons[0].Code != "PARTIAL_RELEASE" || p.Reasons[1].Code != "RELEASE_UNKNOWN" {
		t.Fatal(p.Reasons)
	}
	r := p.Repos[0]
	r.Release.Criterion = "deploy"
	e := Event{Doc: Doc{ID: "first", Kind: "release"}, Target: "production", Criterion: "deploy", Repo: "a", SHA: "x", Released: time.Now()}
	other := e
	other.ID = "second"
	other.SHA = "y"
	p.Events = []Event{e, other}
	if _, conflict := p.Latest(r); !conflict {
		t.Fatal("ожидался конфликт")
	}
	p.Events = append(p.Events, Event{Doc: Doc{Kind: "release_void"}, ReleaseID: "first"})
	if got, conflict := p.Latest(r); conflict || got.ID != "second" {
		t.Fatal(got, conflict)
	}
}
