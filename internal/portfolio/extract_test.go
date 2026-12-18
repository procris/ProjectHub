package portfolio

import (
	"context"
	"fmt"
	. "github.com/procris/ProjectHub/internal/domain"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"
)

func put(t *testing.T, root, name, text string) {
	t.Helper()
	f := filepath.Join(root, name)
	if e := os.MkdirAll(filepath.Dir(f), 0700); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(f, []byte(text), 0600); e != nil {
		t.Fatal(e)
	}
}
func fixture(t *testing.T) (Catalog, string) {
	dir := t.TempDir()
	p := &Project{Stage: "active", Repos: []Repo{{ID: "backend", Path: dir}}}
	p.ID = "shop"
	return Catalog{Projects: []*Project{p}}, dir
}
func find(t *testing.T, c Catalog, x Index, raw string, n int) Report {
	t.Helper()
	q, e := Parse(raw, "")
	if e != nil {
		t.Fatal(e)
	}
	r := q.Search(c, x, "", "")
	if r.Count != n {
		t.Fatalf("%s: %d / %d %v", raw, r.Count, n, x.Problems)
	}
	return r
}
func TestStaticPython(t *testing.T) {
	c, d := fixture(t)
	for _, file := range []string{"vendor/a.py", ".venv/b.py", "out/c.py", "README.md", "ignored/a.py"} {
		put(t, d, file, "python")
	}
	put(t, d, ".gitignore", "ignored/\n")
	if runtime.GOOS != "windows" {
		outside := t.TempDir()
		put(t, outside, "test.py", "")
		if e := os.Symlink(outside, filepath.Join(d, "escape")); e != nil {
			t.Fatal(e)
		}
	}
	scan := func() Index { return Refresh(t.Context(), c, Index{}, Defaults()) }
	find(t, c, scan(), "lang:py", 0)
	put(t, d, "src/app.py", "raise Exception()")
	find(t, c, scan(), "lang:py", 1)
	put(t, d, "pyproject.toml", "[project]\ndependencies=['FastAPI==1.2.3']\n[tool.poetry.dependencies]\nFlask='3.2.1'\n")
	put(t, d, "requirements-dev.txt", "Django==4.2.5\nsome_pkg>=1\n")
	x := scan()
	for _, raw := range []string{"framework:flask version:3.x", "framework:django version:4.2.x", "framework:fastapi version:1.2.3", "dep:some-pkg version:unknown"} {
		find(t, c, x, raw, 1)
	}
}

const starterXML = `<dependencies><dependency><groupId>org.springframework.boot</groupId><artifactId>spring-boot-starter-web</artifactId></dependency></dependencies>`

func TestMavenRefresh(t *testing.T) {
	c, d := fixture(t)
	parent := `<project xmlns="http://maven.apache.org/POM/4.0.0"><groupId>x</groupId><artifactId>base</artifactId><properties><boot>3.2.5</boot></properties><dependencyManagement><dependencies><dependency><groupId>org.springframework.boot</groupId><artifactId>spring-boot-dependencies</artifactId><version>${boot}</version><scope>import</scope><type>pom</type></dependency></dependencies></dependencyManagement></project>`
	put(t, d, "pom.xml", parent)
	put(t, d, "other/go.mod", "module other")
	child := `<project><parent><groupId>x</groupId><artifactId>base</artifactId></parent>` + starterXML + `</project>`
	put(t, d, "service/pom.xml", child)
	scan := func(x Index) Index { return Refresh(t.Context(), c, x, Defaults()) }
	x := scan(Index{})
	raw := "framework:spring-boot version:3.x"
	r := find(t, c, x, raw, 1)
	if len(r.Results[0].Matches) != 1 || r.Results[0].Matches[0].Basis != "local_property" {
		t.Fatal(r)
	}
	if scan(x).Parsed != 0 {
		t.Fatal("cache")
	}
	f := filepath.Join(d, "pom.xml")
	st, _ := os.Stat(f)
	put(t, d, "pom.xml", strings.Replace(parent, "3.2.5", "2.7.8", 1))
	os.Chtimes(f, st.ModTime(), st.ModTime())
	x = scan(x)
	find(t, c, x, raw, 0)
	if x.Parsed != 2 || !reflect.DeepEqual(x.Rows, scan(Index{}).Rows) {
		t.Fatal(x.Parsed)
	}
	if e := os.Rename(f, f+".old"); e != nil {
		t.Fatal(e)
	}
	x = scan(x)
	find(t, c, x, "framework:spring-boot version:unknown", 1)
	put(t, d, "pom.xml", strings.Replace(child, "</parent>", "<relativePath>service/pom.xml</relativePath></parent>", 1))
	x = scan(x)
	if len(x.Problems["shop"]) == 0 {
		t.Fatal("cycle")
	}
	os.Remove(f)
	os.Remove(filepath.Join(d, "service/pom.xml"))
	find(t, c, scan(x), "framework:spring-boot", 0)
}
func TestStaticGradle(t *testing.T) {
	c, d := fixture(t)
	put(t, d, "gradle.properties", "boot=3.2.5")
	put(t, d, "gradle/libs.versions.toml", "[versions]\nboot='3.2.5'\n[plugins]\nspring-boot={ id='org.springframework.boot', version.ref='boot' }")
	put(t, d, "build.gradle", `plugins { id 'org.springframework.boot' version '4.0.0' apply false }
// id 'org.springframework.boot' version '3.2.5'
println("org.springframework.boot")`)
	put(t, d, "api/build.gradle.kts", `plugins { id("org.springframework.boot") version "$boot" }`)
	put(t, d, "ui/build.gradle", `plugins { alias(libs.plugins.spring.boot) }`)
	put(t, d, "other/build.gradle", `dependencies { implementation 'org.springframework.boot:spring-boot-starter-web:3.2.5' }`)
	put(t, d, "gradlew", "touch executed")
	x := Refresh(t.Context(), c, Index{}, Defaults())
	r := find(t, c, x, "framework:springboot version:3.x", 1)
	if len(r.Results[0].Matches) != 3 {
		t.Fatal(r.Results[0].Matches)
	}
	find(t, c, x, "framework:springboot version:4.x", 0)
	if _, e := os.Stat(filepath.Join(d, "executed")); !os.IsNotExist(e) {
		t.Fatal("ran script")
	}
}
func TestStaticNPM(t *testing.T) {
	c, d := fixture(t)
	put(t, d, "package.json", `{"dependencies":{"@scope/ui":"^3.1.0"}}`)
	for _, v := range []string{"3.2.5", "4.0.0"} {
		put(t, d, "package-lock.json", `{"lockfileVersion":3,"packages":{"":{"dependencies":{"@scope/ui":"^3.1.0"}},"node_modules/@scope/ui":{"version":"`+v+`"},"node_modules/react":{"version":"3.2.5"}}}`)
		x := Refresh(t.Context(), c, Index{}, Defaults())
		want := 0
		if v == "3.2.5" {
			want = 1
		}
		find(t, c, x, "dep:@scope/ui version:3.x", want)
		find(t, c, x, "dep:@scope/ui version:unknown", 1-want)
		find(t, c, x, "framework:react", 0)
	}
}
func TestIndexCoverage(t *testing.T) {
	c, d := fixture(t)
	put(t, d, "package.json", "{")
	put(t, d, "main.py", "")
	x := Refresh(t.Context(), c, Index{}, Defaults())
	if find(t, c, x, "lang:py", 1).Coverage.Complete {
		t.Fatal("malformed")
	}
	lim := Defaults()
	lim.Entries = 1
	find(t, c, Refresh(t.Context(), c, x, lim), "lang:py", 0)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	find(t, c, Refresh(ctx, c, x, Defaults()), "lang:py", 0)
	c.Projects[0].Repos[0].Path = filepath.Join(d, "missing")
	if find(t, c, Refresh(t.Context(), c, x, Defaults()), "lang:py", 0).Coverage.Complete {
		t.Fatal("missing")
	}
}
func TestParentAmbiguity(t *testing.T) {
	c, d := fixture(t)
	for _, name := range []string{"a", "b"} {
		other := "a"
		if name == "a" {
			other = "b"
		}
		put(t, d, name+"/pom.xml", `<project><artifactId>`+name+`</artifactId><parent><artifactId>`+other+`</artifactId><relativePath>../`+other+`/pom.xml</relativePath></parent>`+starterXML+`</project>`)
	}
	put(t, d, "p/pom.xml", `<project><parent><groupId>org.springframework.boot</groupId><artifactId>spring-boot-starter-parent</artifactId><version>3.2.5</version></parent><profiles><profile/></profiles></project>`)
	x := Refresh(t.Context(), c, Index{}, Defaults())
	r := find(t, c, x, "framework:springboot version:3.x", 0)
	if r.Unknown != 1 || !strings.Contains(strings.Join(r.Coverage.Unavailable, " "), "PARENT_CYCLE") {
		t.Fatal(r)
	}
}
func TestPortfolioScale(t *testing.T) {
	root := t.TempDir()
	var c Catalog
	for i := range 100 {
		p := &Project{Stage: "active"}
		p.ID = fmt.Sprintf("p%d", i)
		for j := range 2 {
			dir := filepath.Join(root, p.ID, fmt.Sprint(j))
			p.Repos = append(p.Repos, Repo{ID: fmt.Sprintf("r%d", j), Path: dir})
			for k := range 5 {
				put(t, dir, fmt.Sprintf("m%d/package.json", k), fmt.Sprintf(`{"name":"p%d-%d-%d","dependencies":{"react":"18.2.0"}}`, i, j, k))
			}
		}
		c.Projects = append(c.Projects, p)
	}
	var a, b runtime.MemStats
	runtime.ReadMemStats(&a)
	start := time.Now()
	x := Refresh(t.Context(), c, Index{}, Defaults())
	cold := time.Since(start)
	runtime.ReadMemStats(&b)
	t.Logf("cold %s allocs=%d bytes=%d reads=%d modules=%d", cold, b.Mallocs-a.Mallocs, b.TotalAlloc-a.TotalAlloc, x.Reads, x.Parsed)
	if x.Reads != 1000 || x.Parsed != 1000 {
		t.Fatal(x.Parsed)
	}
	// Force all live paths offline before exercising the immutable snapshot.
	if e := os.RemoveAll(root); e != nil {
		t.Fatal(e)
	}
	q, _ := Parse("framework:react version:18.x", "")
	runtime.ReadMemStats(&a)
	start = time.Now()
	for range 100 {
		if q.Search(c, x, "", "").Count != 100 {
			t.Fatal("results")
		}
	}
	warm := time.Since(start)
	runtime.ReadMemStats(&b)
	t.Logf("warm mean %s allocs=%d bytes=%d", warm/100, (b.Mallocs-a.Mallocs)/100, (b.TotalAlloc-a.TotalAlloc)/100)
}
