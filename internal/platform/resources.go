package platform

import (
	"context"
	"errors"
	. "example.com/projecthub/internal/domain"
	"fmt"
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
		return "", errors.New("небезопасный путь")
	}
	if !filepath.IsAbs(roots[k]) {
		return "", fmt.Errorf("Настройте корень %s на этой машине", k)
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
		return "", errors.New("ссылка выходит за границы корня")
	}
	return p, nil
}
func Address(d Resource, roots map[string]string) (string, error) {
	switch d.Type {
	case "obsidian":
		return strings.ReplaceAll("obsidian://open?vault="+url.QueryEscape(d.Vault)+"&file="+url.QueryEscape(d.Note), "+", "%20"), nil
	case "url":
		if HTTP(d.URL) {
			return d.URL, nil
		}
		return "", errors.New("недопустимый URL")
	default:
		return Resolve(d.Path, roots)
	}
}
func Open(ctx context.Context, address string, run func(context.Context, string) error) error {
	if !HTTP(address) && !strings.HasPrefix(address, "obsidian://open?") {
		if !filepath.IsAbs(address) {
			return errors.New("нужен абсолютный путь")
		}
		st, e := os.Stat(address)
		if e != nil {
			return e
		}
		if !st.IsDir() {
			ext := strings.ToLower(filepath.Ext(address))
			if !st.Mode().IsRegular() || !strings.Contains(" .md .txt .pdf .png .jpg .jpeg .webp .docx .xlsx .pptx .odt .csv .rst .json .yaml .yml ", " "+ext+" ") || ext == "" {
				return errors.New("тип файла не разрешён для автоматического открытия")
			}
		}
	}
	if run == nil {
		run = launch
	}
	return run(ctx, address)
}
