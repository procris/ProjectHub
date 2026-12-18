package command

import (
	"path/filepath"
	"strings"
	"testing"
)

// Captured before module migration using the serializer at 829f89de.
func TestLegacyCommandJournalV03(t *testing.T) {
	s, _ := setup(t, 0)
	root := filepath.Join(s.Store.Home, "runs", "legacy")
	raw := `---
schema: 1
kind: command_run
id: legacy
---
{"schema":1,"run_id":"legacy","project_id":"sample","command_id":"workspace/check","state":"running","code":"","plan":{"schema":1,"request":{"project_id":"sample","command":"workspace/check"},"project_id":"sample","command_id":"workspace/check","title":"Check","source_hash":"af2bdbe1aa9b6ec1e2ade1d694f41fc71a831d0268e9891562113d8a62add1bf","steps":["process"],"participants":[{"repo_id":"workspace","title":"workspace","root":"/example","programs":[{"Stage":"process","Key":"workspace/check","Exe":"/bin/true","Script":"","Dir":"/example","Hash":"1310ca2c8932dbd118668bd97442558a3e1f546b5e15c69699dfbd6024f548d8","Allow":null}]}],"skipped":[],"blockers":[],"fingerprint":"c7140dfce8e2ed92501881a2f25a3f1ccbe0d5bc5a9f9f66782933f1bb4e39c0"},"events":null,"at":"2023-11-14T22:13:20Z"}
`
	path := filepath.Join(root, "run.md")
	file(t, path, raw)
	file(t, filepath.Join(root, "events", "00000001.md"), `---
schema: 1
kind: command_step
id: 00000001
---
{"sequence":1,"run_id":"legacy","step":"local","attempt":1,"state":"approved","at":"2023-11-14T22:13:20Z","Head":"","Tree":"","Parent":"","Remote":""}
`)
	file(t, filepath.Join(root, "events", "00000002.md"), `---
schema: 1
kind: command_step
id: 00000002
---
{"sequence":2,"run_id":"legacy","repo_id":"workspace","step":"process/0","attempt":1,"state":"intent","at":"2023-11-14T22:13:20Z","Head":"","Tree":"","Parent":"","Remote":""}
`)
	if r, e := s.Show("legacy"); e != nil || len(r.Events) != 2 || r.State != "uncertain" || len(s.History("sample")) != 1 {
		t.Fatal(e, r)
	}
	if r := s.Resume(t.Context(), "legacy", "", approve, nil); r.Code != "COMMAND_DRIFT" || readText(t, path) != raw {
		t.Fatal(r)
	}
	file(t, path, strings.Replace(raw, "/example", "/changed", 1))
	if _, e := s.Show("legacy"); e == nil {
		t.Fatal("seal")
	}
}
