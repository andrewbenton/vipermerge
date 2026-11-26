package vipermerge_test

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/andrewbenton/vipermerge"
)

func ExampleManager() {
	dir, err := os.MkdirTemp("", "vipermerge")
	if err != nil {
		panic(err)
	}
	defer os.RemoveAll(dir)
	if err := os.WriteFile(filepath.Join(dir, "demo.yaml"),
		[]byte("greeting: hello\ncount: 3\n"), 0o644); err != nil {
		panic(err)
	}

	m := vipermerge.New(vipermerge.WithName("demo"), vipermerge.WithPaths(dir))
	if err := m.Load(); err != nil {
		panic(err)
	}
	fmt.Println(m.GetString("greeting"), m.GetInt("count"))
	// Output: hello 3
}
