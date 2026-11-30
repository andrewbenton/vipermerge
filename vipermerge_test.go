package vipermerge

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/spf13/viper"
)

func writeFile(t *testing.T, dir, name, content string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, name)
	if err := os.WriteFile(file, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return file
}

func TestDefaultPaths(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", "/tmp/xdgtest")
	paths := DefaultPaths("myapp")
	want := []string{
		"/etc/xdg/myapp",
		"/etc/myapp",
		"/tmp/xdgtest/myapp",
		".",
	}
	if !reflect.DeepEqual(paths, want) {
		t.Fatalf("DefaultPaths = %v, want %v", paths, want)
	}

	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("HOME", "/home/tester")
	paths = DefaultPaths("myapp")
	want[2] = "/home/tester/.config/myapp"
	if !reflect.DeepEqual(paths, want) {
		t.Fatalf("DefaultPaths (HOME fallback) = %v, want %v", paths, want)
	}
}

func TestLoadMergesAllPathsInOrder(t *testing.T) {
	d1, d2, d3 := t.TempDir(), t.TempDir(), t.TempDir()
	writeFile(t, d1, "myapp.yaml", "alpha: one\nshared: d1\nnested:\n  a: 1\n  b: 2\n")
	writeFile(t, d2, "myapp.yaml", "shared: d2\nnested:\n  b: 22\n")
	writeFile(t, d3, "myapp.yaml", "shared: d3\n")

	m := New("myapp", WithPaths(d1, d2, d3))
	if err := m.Load(); err != nil {
		t.Fatal(err)
	}

	if got := m.GetString("shared"); got != "d3" {
		t.Errorf("shared = %q, want d3", got)
	}
	if got := m.GetString("alpha"); got != "one" {
		t.Errorf("alpha = %q, want one", got)
	}
	if got := m.GetInt("nested.a"); got != 1 {
		t.Errorf("nested.a = %d, want 1", got)
	}
	if got := m.GetInt("nested.b"); got != 22 {
		t.Errorf("nested.b = %d, want 22 (deep merge from d2)", got)
	}

	merged := m.MergedFiles()
	want := []string{
		filepath.Join(d1, "myapp.yaml"),
		filepath.Join(d2, "myapp.yaml"),
		filepath.Join(d3, "myapp.yaml"),
	}
	if !reflect.DeepEqual(merged, want) {
		t.Errorf("MergedFiles = %v, want %v", merged, want)
	}
}

func TestLiteralsMergedAfterPaths(t *testing.T) {
	d := t.TempDir()
	writeFile(t, d, "myapp.yaml", "a: path\nb: path\n")
	lit1 := writeFile(t, d, "override1.yaml", "b: lit1\nc: lit1\n")
	lit2 := writeFile(t, d, "override2.yaml", "c: lit2\n")

	m := New("myapp", WithPaths(d), WithLiterals(lit1, lit2))
	if err := m.Load(); err != nil {
		t.Fatal(err)
	}

	if got := m.GetString("a"); got != "path" {
		t.Errorf("a = %q, want path", got)
	}
	if got := m.GetString("b"); got != "lit1" {
		t.Errorf("b = %q, want lit1", got)
	}
	if got := m.GetString("c"); got != "lit2" {
		t.Errorf("c = %q, want lit2 (later literal wins)", got)
	}

	merged := m.MergedFiles()
	want := []string{filepath.Join(d, "myapp.yaml"), lit1, lit2}
	if !reflect.DeepEqual(merged, want) {
		t.Errorf("MergedFiles = %v, want %v", merged, want)
	}
}

func TestMissingLiteral(t *testing.T) {
	d := t.TempDir()
	writeFile(t, d, "myapp.yaml", "a: 1\n")
	missing := filepath.Join(d, "nope.yaml")

	m := New("myapp", WithPaths(d), WithLiterals(missing))
	err := m.Load()
	if err == nil {
		t.Fatal("Load succeeded, want error for missing literal")
	}
	if !strings.Contains(err.Error(), "literal file not found") {
		t.Errorf("error = %q, want mention of missing literal", err)
	}
}

func TestNoConfig(t *testing.T) {
	m := New("myapp", WithPaths(t.TempDir()))
	if err := m.Load(); !errors.Is(err, ErrNoConfig) {
		t.Fatalf("Load = %v, want ErrNoConfig", err)
	}
}

func TestTypeJSON(t *testing.T) {
	d := t.TempDir()
	writeFile(t, d, "myapp.json", `{"a": 1, "b": "x"}`)

	m := New("myapp", WithType("json"), WithPaths(d))
	if err := m.Load(); err != nil {
		t.Fatal(err)
	}
	if got := m.GetInt("a"); got != 1 {
		t.Errorf("a = %d, want 1", got)
	}
	if got := m.GetString("b"); got != "x" {
		t.Errorf("b = %q, want x", got)
	}
}

func TestTypeYML(t *testing.T) {
	d := t.TempDir()
	writeFile(t, d, "myapp.yml", "a: yml\n")

	m := New("myapp", WithType("yml"), WithPaths(d))
	if err := m.Load(); err != nil {
		t.Fatal(err)
	}
	if got := m.GetString("a"); got != "yml" {
		t.Errorf("a = %q, want yml", got)
	}
}

func TestAddPathAndAddLiteral(t *testing.T) {
	d1, d2 := t.TempDir(), t.TempDir()
	writeFile(t, d1, "myapp.yaml", "a: 1\nb: 1\n")
	writeFile(t, d2, "myapp.yaml", "b: 2\n")
	lit := writeFile(t, d2, "extra.yaml", "b: 3\nc: 3\n")

	m := New("myapp")
	m.AddPath(d1)
	m.AddPath(d2)
	m.AddLiteral(lit)
	if err := m.Load(); err != nil {
		t.Fatal(err)
	}

	if got := m.GetInt("a"); got != 1 {
		t.Errorf("a = %d, want 1", got)
	}
	if got := m.GetInt("b"); got != 3 {
		t.Errorf("b = %d, want 3 (literal wins)", got)
	}
	if got := m.GetInt("c"); got != 3 {
		t.Errorf("c = %d, want 3", got)
	}
}

func TestUnmarshal(t *testing.T) {
	d := t.TempDir()
	writeFile(t, d, "myapp.yaml", "host: example.com\nport: 8080\n")

	m := New("myapp", WithPaths(d))
	if err := m.Load(); err != nil {
		t.Fatal(err)
	}

	var cfg struct {
		Host string `mapstructure:"host"`
		Port int    `mapstructure:"port"`
	}
	if err := m.Unmarshal(&cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.Host != "example.com" || cfg.Port != 8080 {
		t.Errorf("cfg = %+v, want {example.com 8080}", cfg)
	}
}

func TestLoadTwice(t *testing.T) {
	d := t.TempDir()
	writeFile(t, d, "myapp.yaml", "a: 1\n")

	m := New("myapp", WithPaths(d))
	if err := m.Load(); err != nil {
		t.Fatal(err)
	}
	if err := m.Load(); !errors.Is(err, ErrAlreadyLoaded) {
		t.Fatalf("second Load = %v, want ErrAlreadyLoaded", err)
	}
}

func TestDefaultsSearchLocalDirectory(t *testing.T) {
	d := t.TempDir()
	t.Chdir(d)
	writeFile(t, d, "myapp.yaml", "local: yes\n")

	// No WithPaths: default search paths include the current directory,
	// while the /etc and $XDG_CONFIG_HOME entries simply do not exist.
	m := New("myapp")
	if err := m.Load(); err != nil {
		t.Fatal(err)
	}
	if got := m.GetString("local"); got != "yes" {
		t.Errorf("local = %q, want yes", got)
	}
	if !strings.HasSuffix(m.MergedFiles()[0], "myapp.yaml") {
		t.Errorf("MergedFiles = %v, want local myapp.yaml", m.MergedFiles())
	}
}

func TestWithViper(t *testing.T) {
	d := t.TempDir()
	writeFile(t, d, "myapp.yaml", "a: 1\n")

	v := viper.New()
	m := New("myapp", WithViper(v), WithPaths(d))
	if err := m.Load(); err != nil {
		t.Fatal(err)
	}
	if m.Viper() != v {
		t.Error("Viper() did not return the injected instance")
	}
	if got := m.GetInt("a"); got != 1 {
		t.Errorf("a = %d, want 1", got)
	}
}

func TestEmptyName(t *testing.T) {
	m := New("")
	if err := m.Load(); !errors.Is(err, ErrEmptyName) {
		t.Fatalf("Load = %v, want ErrEmptyName", err)
	}
}

func TestWithPathsNoneOnlyLiterals(t *testing.T) {
	d := t.TempDir()
	lit := writeFile(t, d, "only.yaml", "a: literal\n")

	m := New("myapp", WithPaths(), WithLiterals(lit))
	if err := m.Load(); err != nil {
		t.Fatal(err)
	}
	if got := m.GetString("a"); got != "literal" {
		t.Errorf("a = %q, want literal", got)
	}
	if got := m.MergedFiles(); len(got) != 1 || got[0] != lit {
		t.Errorf("MergedFiles = %v, want [%s]", got, lit)
	}
}

func TestConcurrentLoads(t *testing.T) {
	d := t.TempDir()
	writeFile(t, d, "myapp.yaml", "a: 1\n")

	m := New("myapp", WithPaths(d))

	const n = 8
	errs := make(chan error, n)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- m.Load()
		}()
	}
	wg.Wait()
	close(errs)

	var loaded, already int
	for err := range errs {
		switch {
		case err == nil:
			loaded++
		case errors.Is(err, ErrAlreadyLoaded):
			already++
		default:
			t.Fatalf("unexpected error: %v", err)
		}
	}
	if loaded != 1 || already != n-1 {
		t.Fatalf("loaded = %d, already-loaded = %d; want 1 and %d", loaded, already, n-1)
	}
}

func TestConcurrentWatch(t *testing.T) {
	d := t.TempDir()
	writeFile(t, d, "myapp.yaml", "a: 1\n")

	m := New("myapp", WithPaths(d))

	const n = 8
	errs := make(chan error, n)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- m.Watch(func(error) {})
		}()
	}
	wg.Wait()
	close(errs)
	defer m.Close()

	var watching, already int
	for err := range errs {
		switch {
		case err == nil:
			watching++
		case errors.Is(err, ErrAlreadyWatching):
			already++
		default:
			t.Fatalf("unexpected error: %v", err)
		}
	}
	if watching != 1 || already != n-1 {
		t.Fatalf("watching = %d, already-watching = %d; want 1 and %d", watching, already, n-1)
	}
}
