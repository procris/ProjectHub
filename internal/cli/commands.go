package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"github.com/procris/ProjectHub/internal/application"
	"github.com/procris/ProjectHub/internal/command"
	. "github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/i18n"
	"io"
	"os"
	"os/signal"
	"strings"
)

func commands(ctx context.Context, a application.App, args []string, in io.Reader, terminal bool, out, stderr io.Writer) int {
	fail := func(v any) int { fmt.Fprintln(stderr, Safe(fmt.Sprint(v))); return 2 }
	invalid := i18n.T("Invalid command arguments")
	if len(args) == 0 {
		return fail(invalid)
	}
	action, args := args[0], args[1:]
	var key string
	switch action {
	case "show", "resume", "plan", "run":
		if len(args) == 0 || strings.HasPrefix(args[0], "-") {
			return fail(invalid)
		}
		key, args = args[0], args[1:]
	case "list", "history":
	default:
		return fail(invalid)
	}
	var q command.Request
	var task string
	var dry, machine bool
	f := flag.NewFlagSet("command", flag.ContinueOnError)
	f.SetOutput(io.Discard)
	f.BoolVar(&machine, "json", false, "")
	if action != "show" && action != "resume" {
		f.StringVar(&q.Project, "project", "", "")
	}
	if action == "run" || action == "plan" {
		q.Name = key
		f.StringVar(&task, "task", "", "")
		f.Func("repo", "", func(v string) error { q.Repos = append(q.Repos, v); return nil })
		f.Func("file", "", func(v string) error { q.Files = append(q.Files, v); return nil })
		f.Func("no-bump", "", func(v string) error { q.SkipBump = append(q.SkipBump, v); return nil })
		q.Branches = map[string]string{}
		f.Func("branch", "", func(v string) error { k, val, _ := strings.Cut(v, "="); q.Branches[k] = val; return nil })
		if action == "run" {
			f.BoolVar(&dry, "dry-run", false, "")
		}
	}
	if action == "run" || action == "plan" || action == "resume" {
		f.StringVar(&q.Message, "message", "", "")
	}
	if f.Parse(args) != nil || f.NArg() != 0 {
		return fail(invalid)
	}
	if task != "" {
		q.Task = &command.TaskRef{Scope: "project", Owner: q.Project, ID: task}
	}
	printData := func(data any, lines []string) int {
		if machine {
			if e := json.NewEncoder(out).Encode(data); e != nil {
				return fail(e)
			}
		} else {
			for _, line := range lines {
				fmt.Fprintln(out, Safe(line))
			}
		}
		return 0
	}
	s := a.Commands
	var plan command.Plan
	var result command.Result
	var err error
	switch action {
	case "list", "history":
		p := a.Load().Find(q.Project)
		if p == nil {
			return fail(invalid)
		}
		var lines []string
		if action == "list" {
			entries := s.List(p)
			for i, e := range entries {
				lines = append(lines, e.Key+" · "+e.Title+" "+e.Problem)
				entries[i].Text = ""
				entries[i].Description = ""
			}
			return printData(map[string]any{"schema": 1, "project_id": q.Project, "commands": entries}, lines)
		}
		runs := s.History(q.Project)
		for _, r := range runs {
			lines = append(lines, r.ID+" · "+r.Title+" · "+r.State)
		}
		return printData(map[string]any{"schema": 1, "project_id": q.Project, "runs": runs}, lines)
	case "show", "resume":
		result, err = s.Show(key)
		if err != nil {
			return fail(err)
		}
		if action == "show" {
			return printData(result, result.Lines())
		}
		plan = result.Plan
	default:
		plan, err = s.Plan(ctx, q)
		if err != nil {
			return fail(err)
		}
		if dry || action == "plan" || len(plan.Blockers) > 0 || len(plan.Participants) == 0 {
			if code := printData(plan, plan.Lines()); code != 0 {
				return code
			}
			if len(plan.Blockers) > 0 {
				return 1
			}
			return 0
		}
	}
	if !terminal || in == nil {
		fmt.Fprintln(stderr, i18n.T("Interactive approval required"))
		return 1
	}
	ctx, cancel := signal.NotifyContext(ctx, os.Interrupt)
	defer cancel()
	reader := bufio.NewReader(in)
	approve := command.ConfirmRisks(func(ctx context.Context, r command.Review) bool {
		for _, line := range r.Lines() {
			fmt.Fprintln(stderr, Safe(line))
		}
		fmt.Fprintln(stderr, i18n.T("Type yes to approve, or Enter to decline."))
		answer := make(chan bool, 1)
		go func() { v, e := reader.ReadString('\n'); answer <- e == nil && strings.TrimSpace(v) == "yes" }()
		select {
		case <-ctx.Done():
			return false
		case ok := <-answer:
			return ok
		}
	})
	progress := func(p command.Progress) { fmt.Fprintln(stderr, p.Run, p.Repo, p.Step, Safe(p.Output)) }
	if action == "resume" {
		result = s.Resume(ctx, key, q.Message, approve, progress)
	} else {
		result = s.Execute(ctx, plan, approve, progress)
	}
	if code := printData(result, result.Lines()); code != 0 {
		return code
	}
	if ctx.Err() != nil || result.State == "cancelled" {
		return 130
	}
	if result.State == "succeeded" || result.State == "finished_local" || result.State == "skipped" {
		return 0
	}
	return 1
}
