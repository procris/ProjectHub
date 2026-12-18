package platform

import (
	"context"
	"errors"
	"fmt"
	. "github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/i18n"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

func Resolve(path string, roots map[string]string) (string, error) {
	if filepath.IsAbs(path) {
		return filepath.EvalSymlinks(path)
	}
	s, ok := strings.CutPrefix(path, "root://")
	k, rel, _ := strings.Cut(s, "/")
	if !ok || !ID(k) || rel != "" && !filepath.IsLocal(rel) {
		return "", errors.New(i18n.T("Unsafe path"))
	}
	if !filepath.IsAbs(roots[k]) {
		return "", fmt.Errorf(i18n.T("Configure root %s on this machine"), k)
	}
	base, e := filepath.EvalSymlinks(roots[k])
	if e != nil {
		return "", e
	}
	p, e := filepath.EvalSymlinks(filepath.Join(base, rel))
	if e != nil {
		return "", e
	}
	r, e := filepath.Rel(base, p)
	if e != nil || !filepath.IsLocal(r) {
		return "", errors.New(i18n.T("Link escapes the root"))
	}
	return p, nil
}

// DocumentPath accepts either a direct note path or a vault directory
// with a relative note name. Never pass the vault itself as context.
func DocumentPath(d Resource, roots map[string]string) (string, error) {
	path, err := Resolve(d.Path, roots)
	if err != nil || d.Type != "obsidian" {
		return path, err
	}
	st, err := os.Stat(path)
	if err != nil || !st.IsDir() {
		return path, err
	}
	note := d.Note
	if !filepath.IsLocal(note) {
		return "", errors.New(i18n.T("Unsafe path"))
	}
	if !strings.HasSuffix(strings.ToLower(note), ".md") {
		note += ".md"
	}
	return Resolve("root://vault/"+note, map[string]string{"vault": path})
}
func Address(d Resource, roots map[string]string) (string, error) {
	switch d.Type {
	case "obsidian":
		return strings.ReplaceAll("obsidian://open?vault="+url.QueryEscape(d.Vault)+"&file="+url.QueryEscape(d.Note), "+", "%20"), nil
	case "url":
		if HTTP(d.URL) {
			return d.URL, nil
		}
		return "", errors.New(i18n.T("Invalid URL"))
	default:
		return Resolve(d.Path, roots)
	}
}
func Open(ctx context.Context, address string, run func(context.Context, string) error) error {
	if !HTTP(address) && !strings.HasPrefix(address, "obsidian://open?") {
		if !filepath.IsAbs(address) {
			return errors.New(i18n.T("An absolute path is required"))
		}
		st, e := os.Stat(address)
		if e != nil {
			return e
		}
		if !st.IsDir() {
			ext := strings.ToLower(filepath.Ext(address))
			if !st.Mode().IsRegular() || !strings.Contains(" .md .txt .pdf .png .jpg .jpeg .webp .docx .xlsx .pptx .odt .csv .rst .json .yaml .yml ", " "+ext+" ") || ext == "" {
				return errors.New(i18n.T("This file type cannot be opened automatically"))
			}
		}
	}
	if run == nil {
		run = launch
	}
	return run(ctx, address)
}
