package command

import (
	"errors"
	. "github.com/procris/ProjectHub/internal/domain"
	"strings"
)

func (x *execution) remote(t Participant) (string, error) {
	g := t.Git
	if !Ref(g.Ref) || g.URL == "" || g.Remote == "" {
		return "", errors.New("MISSING_UPSTREAM")
	}
	if err := x.log(EventRecord{Repo: t.ID, Step: "verify", State: "intent"}); err != nil {
		return "", err
	}
	resolved, e := config(x.ctx, t.Root, "ls-remote", "--get-url", "--", g.URL)
	if e != nil || resolved != g.URL {
		return "", drift
	}
	raw, e := x.git(t, "ls-remote", "--refs", "--exit-code", "--", g.URL, g.Ref)
	if e != nil {
		if e.Error() != "GIT_FAILED" {
			return "", e
		}
		return "", errors.New("REMOTE_UNCERTAIN")
	}
	sha, ref, ok := strings.Cut(raw, "\t")
	if !ok || ref != g.Ref || !SHA(sha) {
		return "", errors.New("REMOTE_UNCERTAIN")
	}
	return sha, x.log(EventRecord{Repo: t.ID, Step: "verify", State: "succeeded", Remote: sha})
}
func (x *execution) push() Result {
	type target struct {
		t         Participant
		head, old string
	}
	var todo []target
	var lines []string
	for _, t := range x.r.Plan.Participants {
		head, err := x.committed(t)
		if err != nil || head == "" {
			return x.stop(drift)
		}
		todo = append(todo, target{t, head, ""})
		lines = append(lines, t.ID+" "+head+" → "+t.Git.URL+" "+t.Git.Ref)
	}
	if !x.ask("verify", lines) {
		if x.ctx.Err() != nil {
			return x.stop(x.ctx.Err())
		}
		if x.resume && x.hasPush() {
			return x.finish("blocked", "COMMAND_PARTIAL")
		}
		return x.finish("finished_local", "")
	}
	if err := x.log(EventRecord{Step: "remote_review", State: "approved"}); err != nil {
		return x.stop(err)
	}
	lines = nil
	for i, v := range todo {
		t := v.t
		g := t.Git
		old, err := x.remote(t)
		if err != nil {
			return x.stop(err)
		}
		prior := x.last(t.ID, "push")
		_, contains := inspect(x.ctx, t.Root, "ancestor", v.head, old)
		if old == v.head || contains == nil {
			if prior.State != "succeeded" {
				if err = x.log(EventRecord{Repo: t.ID, Step: "push", State: "succeeded", Code: "VERIFIED", Head: v.head, Remote: old}); err != nil {
					return x.stop(err)
				}
			}
			continue
		}
		if prior.State == "succeeded" || prior.Remote != "" && prior.Remote != old || g.Cached != "" && g.Cached != old {
			return x.stop(drift)
		}
		if _, err = inspect(x.ctx, t.Root, "ancestor", old, v.head); err != nil {
			return x.stop(drift)
		}
		outgoing, err := inspect(x.ctx, t.Root, "range", old, v.head)
		if err != nil || outgoing == "" {
			return x.stop(drift)
		}
		todo[i].old = old
		lines = append(lines, t.ID+" · "+g.Remote+" · "+g.URL+" · "+g.Ref, old+" → "+v.head, outgoing)
	}
	if len(lines) == 0 {
		return x.finish("succeeded", "")
	}
	if !x.ask("push", lines) {
		if x.ctx.Err() != nil {
			return x.stop(x.ctx.Err())
		}
		if x.hasPush() {
			return x.finish("blocked", "COMMAND_PARTIAL")
		}
		return x.finish("finished_local", "")
	}
	if err := x.log(EventRecord{Step: "push_review", State: "approved"}); err != nil {
		return x.stop(err)
	}
	for _, v := range todo {
		if v.old == "" {
			continue
		}
		t := v.t
		g := t.Git
		old, err := x.remote(t)
		if err != nil {
			return x.stop(err)
		}
		head, err := x.committed(t)
		if err != nil || head != v.head || old != v.old {
			return x.stop(drift)
		}
		ev := EventRecord{Repo: t.ID, Step: "push", State: "intent", Head: head, Remote: old}
		if err = x.log(ev); err != nil {
			return x.stop(err)
		}
		_, pushErr := x.git(t, "push", "--no-follow-tags", "--recurse-submodules=no", "--", g.Remote, head+":"+g.Ref)
		if pushErr != nil && pushErr.Error() != "GIT_FAILED" {
			return x.stop(pushErr)
		}
		after, err := x.remote(t)
		if err != nil {
			return x.stop(err)
		}
		switch {
		case after == head:
			ev.State = "succeeded"
			ev.Remote = after
		case after == old && pushErr != nil:
			ev.State = "failed"
			ev.Code = "PUSH_REJECTED"
		default:
			return x.stop(errors.New("REMOTE_UNCERTAIN"))
		}
		if err = x.log(ev); err != nil {
			return x.stop(err)
		}
		if ev.State == "failed" {
			return x.stop(pushErr)
		}
	}
	return x.finish("succeeded", "")
}
func (x *execution) hasPush() bool {
	for _, e := range x.r.Events {
		if e.Step == "push" && e.State == "intent" {
			return true
		}
	}
	return false
}
