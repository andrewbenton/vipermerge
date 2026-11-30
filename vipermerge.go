// Package vipermerge manages a spf13/viper instance whose configuration is
// resolved by searching a set of directories for a config file and merging
// everything it finds, followed by any explicitly provided literal files.
//
// Resolution model:
//
//  1. The search paths are taken from the options, or, when none were given,
//     from the XDG-style defaults ([DefaultPaths]): /etc/xdg/<name>,
//     /etc/<name>, $XDG_CONFIG_HOME/<name> (or ~/.config/<name>), and the
//     current directory.
//  2. Every search path is checked in order for <name>.<type>. Each file that
//     exists is merged into the viper instance; files found in later paths
//     take precedence over files found in earlier paths.
//  3. After all search paths have been resolved, each literal file provided
//     by the caller is merged in the order given. Literal files take
//     precedence over everything merged from search paths.
package vipermerge

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"

	"github.com/spf13/viper"
)

// DefaultConfigType is the config format, and file extension, used when none
// is provided.
const DefaultConfigType = "yaml"

var (
	// ErrNoConfig is returned by Load when no config file was found in any
	// search path and no literal files were provided.
	ErrNoConfig = errors.New("vipermerge: no configuration found in any search path and no literal files provided")

	// ErrAlreadyLoaded is returned when Load is called more than once on the
	// same Manager.
	ErrAlreadyLoaded = errors.New("vipermerge: Load may only be called once per Manager")

	// ErrEmptyName is returned by Load when the config name is empty.
	ErrEmptyName = errors.New("vipermerge: config name must not be empty")

	// ErrAlreadyWatching is returned when Watch is called on a Manager that
	// is already watching.
	ErrAlreadyWatching = errors.New("vipermerge: Manager is already watching; Close it before calling Watch again")
)

// Manager manages a [viper.Viper] instance and the resolution of its
// configuration files.
//
// A Manager is built with [New] and configured with options, then its
// configuration is resolved exactly once with [Manager.Load] or [Manager.Watch].
//
// A Manager is safe for concurrent use: [Manager.Load] and [Manager.Watch]
// may be called from different goroutines (only one succeeds), and the
// getters (including [Manager.Unmarshal]) may be called while a reload is in
// progress.
type Manager struct {
	v           *viper.Viper
	name        string
	configType  string
	paths       []string
	useDefaults bool
	literals    []string
	loaded      bool
	merged      []string

	mu    sync.RWMutex
	watch *watchState

	// resolveMu serializes the initial resolution (Load and Watch) and any
	// mutation of paths/literals. It is separate from mu, which protects
	// the merged state and the current viper instance.
	resolveMu sync.Mutex
}

// New creates a Manager that owns a fresh viper instance and looks up the
// config file base name given by name (without extension) in every search
// path. An empty name is rejected by [Manager.Load] with [ErrEmptyName].
func New(name string, opts ...Option) *Manager {
	m := &Manager{
		v:           viper.New(),
		name:        name,
		configType:  DefaultConfigType,
		useDefaults: true,
	}
	for _, opt := range opts {
		opt(m)
	}
	m.v.SetConfigType(m.configType)
	return m
}

// Load resolves the search paths, merges every existing config file it finds
// (files in later paths override files in earlier paths), then merges each
// literal file in the order provided (literal files override everything
// merged from search paths).
//
// Load reports an error when a literal file is missing, a found file cannot
// be read or parsed, or nothing at all could be merged ([ErrNoConfig]).
func (m *Manager) Load() error {
	m.resolveMu.Lock()
	defer m.resolveMu.Unlock()

	m.mu.RLock()
	alreadyLoaded := m.loaded
	m.mu.RUnlock()
	if alreadyLoaded {
		return ErrAlreadyLoaded
	}
	if m.name == "" {
		return ErrEmptyName
	}

	merged, err := resolve(m.v, m.name, m.configType, m.searchPaths(), m.literals)
	if err != nil {
		return err
	}

	m.mu.Lock()
	m.merged, m.loaded = merged, true
	m.mu.Unlock()
	return nil
}

func (m *Manager) searchPaths() []string {
	if !m.useDefaults {
		return m.paths
	}
	paths := DefaultPaths(m.name)
	return append(paths, m.paths...)
}

// resolve merges into target the configuration found in paths (later paths
// override earlier ones) and in literals (merged after all paths, in the
// order given). It returns the merged files in merge order and an error if
// nothing could be merged or a file cannot be read or parsed.
func resolve(target *viper.Viper, name, configType string, paths, literals []string) ([]string, error) {
	target.SetConfigType(configType)

	merged := make([]string, 0, len(paths)+len(literals))

	for _, dir := range paths {
		file := filepath.Join(dir, name+"."+configType)
		ok, err := mergeIfPresent(target, file)
		if err != nil {
			return nil, err
		}
		if ok {
			merged = append(merged, file)
		}
	}

	for _, file := range literals {
		data, err := os.ReadFile(file)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil, fmt.Errorf("vipermerge: literal file not found: %q", file)
			}
			return nil, fmt.Errorf("vipermerge: reading literal file %q: %w", file, err)
		}
		if err := mergeInto(target, data, file); err != nil {
			return nil, err
		}
		merged = append(merged, file)
	}

	if len(merged) == 0 {
		return nil, ErrNoConfig
	}
	return merged, nil
}

func mergeIfPresent(v *viper.Viper, file string) (bool, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return false, nil
		}
		return false, fmt.Errorf("vipermerge: reading %q: %w", file, err)
	}
	if err := mergeInto(v, data, file); err != nil {
		return false, err
	}
	return true, nil
}

func mergeInto(v *viper.Viper, data []byte, file string) error {
	if err := v.MergeConfig(bytes.NewReader(data)); err != nil {
		return fmt.Errorf("vipermerge: merging %q: %w", file, err)
	}
	return nil
}

// AddPath appends a search directory after the current set (the defaults, or
// the paths given to [WithPaths]), so files found in it override files found
// in earlier directories. It must be called before Load or Watch; once the
// configuration has been resolved, calls are ignored.
func (m *Manager) AddPath(path string) {
	m.resolveMu.Lock()
	defer m.resolveMu.Unlock()
	if m.isResolved() {
		return
	}
	m.paths = append(m.paths, path)
}

// AddLiteral appends a literal file to be merged after all search paths have
// been resolved, after any literals already provided. It must be called
// before Load or Watch; once the configuration has been resolved, calls are
// ignored.
func (m *Manager) AddLiteral(file string) {
	m.resolveMu.Lock()
	defer m.resolveMu.Unlock()
	if m.isResolved() {
		return
	}
	m.literals = append(m.literals, file)
}

func (m *Manager) isResolved() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.loaded || m.watch != nil
}

// vLocked returns the currently managed viper instance.
func (m *Manager) vLocked() *viper.Viper {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.v
}

// Viper returns the managed viper instance as of the time of the call. While
// the manager is being watched, a later reload replaces it; use the Manager's
// getters for a view that stays consistent with the current state.
func (m *Manager) Viper() *viper.Viper { return m.vLocked() }

// SearchPaths returns the directories that will be (or were) searched by
// Load, in order.
func (m *Manager) SearchPaths() []string {
	return append([]string(nil), m.searchPaths()...)
}

// MergedFiles returns the files merged by Load or Watch, in merge order. It
// is empty before the configuration has been resolved.
func (m *Manager) MergedFiles() []string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return append([]string(nil), m.merged...)
}

// Get returns the value for the given key, or nil if it is not set.
func (m *Manager) Get(key string) any { return m.vLocked().Get(key) }

// GetString returns the value as a string.
func (m *Manager) GetString(key string) string { return m.vLocked().GetString(key) }

// GetInt returns the value as an int.
func (m *Manager) GetInt(key string) int { return m.vLocked().GetInt(key) }

// GetBool returns the value as a bool.
func (m *Manager) GetBool(key string) bool { return m.vLocked().GetBool(key) }

// GetFloat64 returns the value as a float64.
func (m *Manager) GetFloat64(key string) float64 { return m.vLocked().GetFloat64(key) }

// GetStringSlice returns the value as a []string.
func (m *Manager) GetStringSlice(key string) []string { return m.vLocked().GetStringSlice(key) }

// GetStringMap returns the value as a map[string]any.
func (m *Manager) GetStringMap(key string) map[string]any { return m.vLocked().GetStringMap(key) }

// GetStringMapString returns the value as a map[string]string.
func (m *Manager) GetStringMapString(key string) map[string]string {
	return m.vLocked().GetStringMapString(key)
}

// IsSet reports whether the key has a value from any source.
func (m *Manager) IsSet(key string) bool { return m.vLocked().IsSet(key) }

// InConfig reports whether the key is present in the merged configuration
// files.
func (m *Manager) InConfig(key string) bool { return m.vLocked().InConfig(key) }

// AllKeys returns all keys holding a value, including keys from lower
// precedence sources.
func (m *Manager) AllKeys() []string { return m.vLocked().AllKeys() }

// AllSettings returns the full merged configuration as a map.
func (m *Manager) AllSettings() map[string]any { return m.vLocked().AllSettings() }

// Unmarshal unmarshals the merged configuration into raw, honouring viper's
// DecoderConfigOptions.
func (m *Manager) Unmarshal(raw any, opts ...viper.DecoderConfigOption) error {
	return m.vLocked().Unmarshal(raw, opts...)
}
