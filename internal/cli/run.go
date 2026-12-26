package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"github.com/procris/ProjectHub/internal/application"
	. "github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/gitcli"
	"github.com/procris/ProjectHub/internal/i18n"
	"github.com/procris/ProjectHub/internal/storage/markdown"
	"io"
	"strings"
	"time"
)

func help() string {
	return "ProjectHub v0.8.0 · phub [--home DIR] [" + i18n.T("command") + "]\n" +
		i18n.T("No command: interactive workspace. PHUB_HOME or ~/.projecthub.") +
		"\ninit   " + i18n.T("Create workspace") + "\ndoctor " + i18n.T("Diagnostics") + `
idea [--project ID] TITLE
batch list --json
batch show BATCH_ID --json
command list|history --project ID [--json]
command plan|run NAME --project ID [--repo ID] [--task ID] [--dry-run] [--message TEXT] [--json]
command show|resume RUN_ID [--json]
check [--project ID] [--json] [--notify]
search QUERY [--project ID] [--json]
discover --root ID [--root ID] [--depth N] [--exclude PATTERN] [--json]
resume --project ID [--json]
import backlog --source DIR --destination NEW_HOME [--json]
` + i18n.T("Discovery and import are previews. Apply in the catalog actions menu.") + "\n" + i18n.T("Search and previews: 0 complete, 1 partial or unresolved, 2 invalid or fatal.") + `
relationship list --project ID [--direction outgoing|incoming] [--json]
relationship show --project ID --link ID [--json]
relationship diff --project ID --link ID [--since reviewed|applied] [--json]
release status|plan --project ID --target TARGET [--item REPO/COMPONENT] [--save --fingerprint HASH] [--json]
release show|resume|cancel --campaign ID [--reason TEXT]
release start --campaign ID --item ID [--background]
release report --campaign ID --item ID --attempt ID --source SOURCE --event-id ID --result RESULT --occurred-at RFC3339 [--sha SHA --version VERSION --evidence URL]
release verify|confirm --campaign ID --report ID [--verifier COMMAND] [--released-at RFC3339]
release rollback --project ID --release ID --sha SHA --version VERSION --released-at RFC3339 --reason TEXT
job list|show|cancel|cleanup [--project ID] [--job ID] [--json]
release history --project ID [--repo ID] [--json]
release record --project ID [--repo ID] --target TARGET --version VERSION --sha SHA --released-at RFC3339 [--evidence URL] [--comment TEXT] --confirm
release void --project ID --id RELEASE_ID --reason TEXT --confirm
` + i18n.T("check: 0 clean, 1 needs attention, 2 error.")
}

type UI func(application.App) error

func Run(ctx context.Context, args []string, out, stderr io.Writer, ui UI) int {
	return RunInput(ctx, args, nil, false, out, stderr, ui)
}
func RunInput(ctx context.Context, args []string, in io.Reader, terminal bool, out, stderr io.Writer, ui UI) int {
	fail := func(err any) int { fmt.Fprintln(stderr, Safe(fmt.Sprint(err))); return 2 }
	global := flag.NewFlagSet("phub", flag.ContinueOnError)
	global.SetOutput(io.Discard)
	home := global.String("home", "", "")
	parseErr := global.Parse(args)
	a, e := application.New(*home)
	if e != nil {
		return fail(e)
	}
	a.Configure()
	for _, problem := range a.ConfigProblems {
		fmt.Fprintln(stderr, Safe(problem))
	}
	if errors.Is(parseErr, flag.ErrHelp) {
		fmt.Fprintln(out, help())
		return 0
	}
	if parseErr != nil {
		return fail(parseErr)
	}
	args = global.Args()
	if len(args) == 0 {
		if e := ui(a); e != nil {
			return fail(e)
		}
		return 0
	}
	cmd, args := args[0], args[1:]
	if cmd == "batch" {
		if _, err := a.ReadOnly(); err != nil {
			return fail(err)
		}
		var data any
		switch {
		case len(args) == 2 && args[0] == "list" && args[1] == "--json":
			views, err := a.Batches()
			if err != nil {
				return fail(err)
			}
			data = map[string]any{"schema": 1, "batches": views}
		case len(args) == 3 && args[0] == "show" && args[2] == "--json":
			v, err := a.Batch(args[1])
			if err != nil {
				return fail(err)
			}
			data = v
		default:
			return fail("batch list | show BATCH_ID --json")
		}
		if err := json.NewEncoder(out).Encode(data); err != nil {
			return fail(err)
		}
		return 0
	}
	if cmd == "search" {
		return searchCLI(ctx, a, args, out, stderr)
	}
	if cmd == "discover" || cmd == "resume" || cmd == "import" {
		return previewCLI(ctx, a, cmd, args, out, stderr)
	}
	if cmd == "relationship" {
		return relationships(ctx, a, args, out, stderr)
	}
	if cmd == "_worker" {
		if a.Jobs.Worker(ctx, in) != nil {
			return 1
		}
		return 0
	}
	if len(args) > 0 && (cmd == "job" || cmd == "release" && args[0] != "record" && args[0] != "history" && args[0] != "void") {
		return coordinate(ctx, a, cmd+" "+args[0], args[1:], in, terminal, out, stderr)
	}
	if cmd == "command" {
		return commands(ctx, a, args, in, terminal, out, stderr)
	}
	if cmd == "release" && len(args) > 0 {
		cmd += " " + args[0]
		args = args[1:]
	}
	fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	var project, repo, date, comment string
	var machine, confirm bool
	var notify bool
	if cmd == "check" {
		fs.BoolVar(&notify, "notify", false, "")
	}
	ev := Event{}
	if cmd == "release history" || cmd == "release record" || cmd == "release void" {
		fs.StringVar(&ev.Component, "component", "", "")
	}
	switch cmd {
	case "idea":
		fs.StringVar(&project, "project", "", "")
	case "check", "release history":
		fs.BoolVar(&machine, "json", false, "")
		if cmd != "check" {
			fs.StringVar(&repo, "repo", "", "")
		}
	case "release record":
		fs.StringVar(&ev.Criterion, "criterion", "", "")
		fs.StringVar(&ev.Artifact, "artifact", "", "")
		ev.Doc = markdown.Fresh("release")
		for k, v := range map[string]*string{"repo": &ev.Repo, "target": &ev.Target, "version": &ev.Version, "sha": &ev.SHA, "released-at": &date, "comment": &comment, "evidence": &ev.Evidence} {
			fs.StringVar(v, k, "", "")
		}
	case "release void":
		ev.Doc = markdown.Fresh("release_void")
		fs.StringVar(&ev.ReleaseID, "id", "", "")
		fs.StringVar(&ev.Reason, "reason", "", "")
	case "init", "doctor":
	default:
		return fail(i18n.T("Unknown command · phub --help"))
	}
	if cmd == "check" || strings.HasPrefix(cmd, "release ") {
		fs.StringVar(&project, "project", "", "")
	}
	if ev.Kind != "" {
		fs.BoolVar(&confirm, "confirm", false, "")
	}
	if e = fs.Parse(args); errors.Is(e, flag.ErrHelp) {
		fmt.Fprintln(out, help())
		return 0
	} else if e != nil {
		return fail(e)
	}
	if cmd == "idea" {
		if fs.NArg() != 1 || fs.NFlag() > 0 && !ID(project) {
			return fail(i18n.T("Expected idea [--project ID] TITLE"))
		}
		id, err := a.Capture(project, fs.Arg(0), "", time.Now().UTC())
		if err != nil {
			return fail(err)
		}
		fmt.Fprintln(out, id)
		return 0
	}
	if fs.NArg() != 0 {
		return fail(i18n.T("Unexpected arguments"))
	}
	if cmd == "init" {
		if e := a.Init(); e != nil {
			return fail(e)
		}
		fmt.Fprintln(out, Safe(a.Home))
		return 0
	}
	if cmd == "doctor" || cmd == "check" {
		c := a.Scan(ctx, project)
		if notify {
			if err := a.Notify(ctx, c, time.Now()); err != nil {
				c.Diagnostics = append(c.Diagnostics, err.Error())
			}
		}
		code := 0
		if cmd == "doctor" {
			git, err := gitcli.Version(ctx)
			if err != nil {
				c.Diagnostics = append(c.Diagnostics, Safe(err.Error()))
			}
			fmt.Fprintln(out, Safe(a.Home), a.Machine, Safe(git))
			for k, v := range c.Machine.Roots {
				fmt.Fprintln(out, k, Safe(v))
			}
		}
		projects := []any{}
		for _, p := range c.Projects {
			if p.Stage == "archived" && project == "" && cmd == "check" {
				continue
			}
			if len(p.Reasons) > 0 {
				code = 1
			}
			repos := []any{}
			for _, r := range p.Active() {
				repos = append(repos, map[string]any{"id": r.ID, "state": r.State, "ref": r.Ref, "tip": r.Tip, "head": r.Head, "branch": r.Branch, "staged": r.Staged, "unstaged": r.Unstaged, "untracked": r.Untracked, "files": r.Files, "commits": r.Count})
			}
			var streams []any
			for _, r := range p.Streams {
				if r.Release.Enabled && !r.WithoutGit() {
					streams = append(streams, map[string]any{"stream": r.Stream(p.ID), "state": r.State, "tip": r.Tip, "released_sha": r.Last.SHA, "released_version": r.Last.Version, "released_at": r.Last.Released, "release_id": r.Last.ID, "problem": r.Problem, "commits": r.Count, "files": r.Files})
				}
			}
			projects = append(projects, map[string]any{"id": p.ID, "title": p.Title, "reasons": p.Reasons, "repositories": repos, "streams": streams, "campaigns": p.Campaigns, "relationships": p.Uses})
			if !machine {
				for _, r := range p.Reasons {
					fmt.Fprintln(out, p.ID, r.Code, Safe(r.Message), "·", r.Action)
				}
			}
		}
		if machine {
			if e = json.NewEncoder(out).Encode(map[string]any{"schema": 1, "checked_at": c.Checked, "projects": projects, "diagnostics": c.Diagnostics}); e != nil {
				return fail(e)
			}
		}
		if len(c.Diagnostics) > 0 {
			for _, d := range c.Diagnostics {
				fmt.Fprintln(stderr, Safe(d))
			}
			return 2
		}
		if cmd == "doctor" {
			return 0
		}
		return code
	}
	if !ID(project) {
		return fail(i18n.T("--project ID is required"))
	}
	c := a.Load()
	p := c.Find(project)
	if p == nil {
		return fail(i18n.T("Project not found"))
	}
	if cmd == "release history" {
		if repo != "" && p.Repo(repo) == nil {
			return fail(i18n.T("Repository not found"))
		}
		events := application.History(p, repo)
		if ev.Component != "" {
			ids := map[string]bool{}
			for _, event := range events {
				if event.Kind == "release" && DefaultComponent(event.Component) == ev.Component {
					ids[event.ID] = true
				}
			}
			var filtered []Event
			for _, event := range events {
				if ids[event.ID] || ids[event.ReleaseID] {
					filtered = append(filtered, event)
				}
			}
			events = filtered
		}
		if machine {
			if e = json.NewEncoder(out).Encode(events); e != nil {
				return fail(e)
			}
		} else {
			for _, v := range events {
				fmt.Fprintln(out, Safe(application.Describe(v)))
			}
		}
		if p.Invalid {
			return fail(i18n.T("Corrupt release history · phub doctor"))
		}
		return 0
	}
	if !confirm {
		return fail(i18n.T("Recording requires --confirm. This does not deploy anything."))
	}
	if ev.Kind == "release_void" && ev.Component != "" {
		found := false
		for _, f := range p.Events {
			if f.ID == ev.ReleaseID && DefaultComponent(f.Component) == ev.Component {
				found = true
			}
		}
		if !found {
			return fail("STREAM_MISMATCH")
		}
	}
	if ev.Kind == "release" {
		if repos := p.Active(); ev.Repo == "" && len(repos) == 1 {
			ev.Repo = repos[0].ID
		}
		ev.Body = comment
		ev.Released, e = time.Parse(time.RFC3339, date)
		if e != nil {
			return fail(e)
		}
	}
	id, e := a.Record(ctx, p, c.Machine.Roots, ev)
	if e != nil {
		return fail(e)
	}
	fmt.Fprintln(out, id)
	return 0
}
