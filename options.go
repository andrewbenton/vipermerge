package vipermerge

import "github.com/spf13/viper"

// Option configures a Manager returned by [New].
type Option func(*Manager)

// WithName sets the config file base name (without extension) that is looked
// up in every search path. Defaults to [DefaultName].
func WithName(name string) Option {
	return func(m *Manager) { m.name = name }
}

// WithPaths sets the search directories, replacing the XDG-style defaults
// ([DefaultPaths]). With no arguments, no directories are searched and only
// literal files are merged.
func WithPaths(paths ...string) Option {
	return func(m *Manager) {
		m.useDefaults = false
		m.paths = append([]string(nil), paths...)
	}
}

// WithType sets the config format, and file extension, e.g. "yaml", "json"
// or "toml". Defaults to [DefaultConfigType]. The type is applied to the
// managed viper instance, including one supplied via [WithViper].
func WithType(typ string) Option {
	return func(m *Manager) { m.configType = typ }
}

// WithLiterals sets the literal files that are merged after all search paths
// have been resolved, in the order given.
func WithLiterals(files ...string) Option {
	return func(m *Manager) {
		m.literals = append([]string(nil), files...)
	}
}

// WithViper makes the Manager manage an existing viper instance instead of a
// fresh one. A nil instance is ignored. The manager applies its own config
// type to the instance; use [WithType] to change it.
func WithViper(v *viper.Viper) Option {
	return func(m *Manager) {
		if v == nil {
			return
		}
		m.v = v
	}
}
