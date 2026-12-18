package application

import (
	"context"
	"errors"
	. "github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/i18n"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"
)

func desktop(ctx context.Context, text string) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if runtime.GOOS != "linux" || exec.CommandContext(ctx, "/usr/bin/notify-send", "ProjectHub", text).Run() != nil {
		return errors.New(i18n.T("Desktop unavailable; check notify-send or disable desktop alerts"))
	}
	return nil
}
func (a App) Notify(ctx context.Context, cat Catalog, now time.Time) error {
	cfg := a.Config.Notifications
	h := now.Hour()
	if !cfg.Desktop || now.Before(cfg.SnoozeUntil) || cfg.QuietStart < cfg.QuietEnd && h >= cfg.QuietStart && h < cfg.QuietEnd || cfg.QuietStart > cfg.QuietEnd && (h >= cfg.QuietStart || h < cfg.QuietEnd) {
		return nil
	}
	send := a.Desktop
	if send == nil {
		send = desktop
	}
	cache, e := os.UserCacheDir()
	if e != nil {
		return e
	}
	dir := filepath.Join(cache, "projecthub", "alerts", Seal(a.Home))
	if e = os.MkdirAll(dir, 0700); e != nil {
		return e
	}
	for _, p := range cat.Projects {
		if p.Stage == "archived" {
			continue
		}
		for _, r := range p.Reasons {
			target, _ := r.Facts["target"].(string)
			if cfg.Targets != "" && !slices.Contains(strings.Split(cfg.Targets, ","), target) {
				continue
			}
			key := Seal([]any{p.ID, r.Code, r.Repo, r.Task, r.Resource, target, r.Facts["component_id"], r.Facts["criterion"], r.Facts["campaign_id"], r.Facts["item_id"], r.Facts["state"], r.Facts["run_id"], r.Facts["job_id"], r.Facts["tip"], r.Facts["released"]})
			if link, ok := r.Facts["link_id"].(string); ok {
				key = Seal([]any{p.ID, r.Code, link, r.Facts["generation"], r.Facts["observation_id"]})
			}
			path := filepath.Join(dir, key)
			if e = os.Mkdir(path+".lock", 0700); os.IsExist(e) {
				continue
			} else if e != nil {
				return e
			}
			e = func() error {
				defer os.Remove(path + ".lock")
				if b, e := os.ReadFile(path); e == nil {
					at, e := time.Parse(time.RFC3339Nano, string(b))
					if e != nil {
						return e
					}
					if cfg.RepeatHours == 0 || now.Sub(at) < time.Duration(cfg.RepeatHours)*time.Hour {
						return nil
					}
				} else if !os.IsNotExist(e) {
					return e
				}
				if e := send(ctx, i18n.T("Attention")+" · "+r.Code); e != nil {
					return e
				}
				return os.WriteFile(path, []byte(now.Format(time.RFC3339Nano)), 0600)
			}()
			if e != nil {
				return e
			}
		}
	}
	return nil
}
