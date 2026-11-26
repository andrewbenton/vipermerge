package vipermerge

import (
	"os"
	"path/filepath"
)

// DefaultPaths returns the default XDG-style search directories for a config
// file base name, in ascending precedence order (files found in later
// directories override files found in earlier ones):
//
//   - /etc/xdg/<name>
//   - /etc/<name>
//   - $XDG_CONFIG_HOME/<name>, or ~/.config/<name> when XDG_CONFIG_HOME is
//     unset or empty
//   - the current directory
func DefaultPaths(name string) []string {
	paths := []string{
		filepath.Join("/etc/xdg", name),
		filepath.Join("/etc", name),
	}
	if dir, err := os.UserConfigDir(); err == nil && dir != "" {
		paths = append(paths, filepath.Join(dir, name))
	}
	paths = append(paths, ".")
	return paths
}
