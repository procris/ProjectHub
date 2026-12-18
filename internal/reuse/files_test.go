package reuse

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPortableDestinations(t *testing.T) {
	for _, s := range []string{"../a", "/etc/passwd", "C:\\a", "a/.git/config", "hooks/post-commit", ".env.local", "a/id_rsa", "a/key.pem", ".aws/config", "NUL.txt", "a.. ", "e\u0301", "a/.projecthub/config"} {
		if Allowed(s) {
			t.Error(s)
		}
	}
	for _, pair := range [][2]string{{"Foo", "foo"}, {"dir", "dir/file"}, {"dir/a", "Dir/b"}, {"a/雪", "a/雪"}} {
		if !Aliases(pair[0], pair[1]) {
			t.Error(pair)
		}
	}
	dir := t.TempDir()
	root, e := os.OpenRoot(dir)
	if e != nil {
		t.Fatal(e)
	}
	defer root.Close()
	if e = os.WriteFile(filepath.Join(dir, "File"), []byte(strings.Repeat("x", MaxFile+1)), 0600); e != nil {
		t.Fatal(e)
	}
	for _, s := range []string{"File", "file", "File/a"} {
		if _, e = Before(root, s); e == nil {
			t.Fatal(s)
		}
	}
}
