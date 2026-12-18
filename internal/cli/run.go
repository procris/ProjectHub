package cli

import (
	"context"
	"encoding/json"
	"errors"
	"example.com/projecthub/internal/application"
	. "example.com/projecthub/internal/domain"
	"example.com/projecthub/internal/gitcli"
	"example.com/projecthub/internal/i18n"
	"example.com/projecthub/internal/storage/markdown"
	"flag"
	"fmt"
	"io"
	"strings"
	"time"
)

func help() string {
	return "ProjectHub v0.3.0 · phub [--home DIR] [" + i18n.T("command") + "]\n" +
		i18n.T("No command: interactive workspace. PHUB_HOME or ~/.projecthub.") +
		"\ninit   " + i18n.T("Create workspace") + "\ndoctor " + i18n.T("Diagnostics") + `
idea [--project ID] TITLE
command list|history --project ID [--json]
command plan|run NAME --project ID [--repo ID] [--task ID] [--dry-run] [--message TEXT] [--json]
command show|resume RUN_ID [--json]
check [--project ID] [--json]
release history --project ID [--repo ID] [--json]
release record --project ID --repo ID --target TARGET --version VERSION --sha SHA --released-at RFC3339 [--evidence URL] [--comment TEXT] --confirm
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
	ev := Event{}
	switch cmd {
	case "idea":
		fs.StringVar(&project, "project", "", "")
	case "check", "release history":
		fs.BoolVar(&machine, "json", false, "")
		if cmd != "check" {
			fs.StringVar(&repo, "repo", "", "")
		}
	case "release record":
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
			projects = append(projects, map[string]any{"id": p.ID, "title": p.Title, "reasons": p.Reasons, "repositories": repos})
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
	if ev.Kind == "release" {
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
