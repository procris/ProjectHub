package command

import (
	"encoding/json"
	. "github.com/procris/ProjectHub/internal/domain"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestReleaseVerifierTransport(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX fake verifier")
	}
	s, dirs := setup(t, 1)
	file(t, filepath.Join(s.Store.Home, "commands", "verify.md"), definition("verify", "repo", "sh", "[verify.sh]"))
	q := VerifyRequest{Stream: Stream{Project: "p", Repo: "a", Component: "default", Target: "production", Criterion: "deploy"}, Source: "ci", External: "job"}
	proof := Proof{Schema: 1, VerifyRequest: q, Outcome: "success", Version: "v1", SHA: strings.Repeat("a", 40), Released: s.Now().Add(-time.Minute), Evidence: "https://ci.invalid/1"}
	b, _ := json.Marshal(proof)
	valid := "printf '%s' '" + string(b) + "'"
	for i, body := range []string{valid + " >&2", "echo broken", valid + "\n" + valid, "head -c 70000 /dev/zero", strings.Replace(valid, "production", "staging", 1), valid} {
		file(t, filepath.Join(dirs[0], "verify.sh"), "read -r request\ncase \"$request\" in *sha*|*evidence*) exit 1;; esac\n"+body)
		p, e := s.Plan(t.Context(), Request{Project: "p", Name: "workspace/verify", Repos: []string{"a"}})
		if e != nil {
			t.Fatal(e)
		}
		result, e := s.Verify(t.Context(), p, q, approve)
		if (i == 5) != (e == nil) || e == nil && result.SHA != proof.SHA {
			t.Fatal(i, e, p.Blockers)
		}
		if i == 5 {
			file(t, filepath.Join(dirs[0], "verify.sh"), body+"\n# edited after review\n")
			if _, err := s.Verify(t.Context(), p, q, approve); err == nil {
				t.Fatal("changed script trusted")
			}
		}
	}
}
