# vipermerge

`vipermerge` manages a [spf13/viper](https://github.com/spf13/viper) instance
whose configuration is resolved by **searching a set of directories** for a
config file and **merging everything it finds**, followed by any explicitly
provided **literal files**.

Viper itself searches multiple paths but loads only the *first* file it finds.
`vipermerge` layers instead: every existing config file across the search
paths is merged, later paths override earlier ones, and literal files you pass
in are merged after all path resolution, so they always win.

```
/etc/xdg/myapp/myapp.yaml   (system, XDG)     ─┐
/etc/myapp/myapp.yaml       (system)           │  merged in order,
$XDG_CONFIG_HOME/myapp/...  (user, XDG)        │  later overrides earlier
./myapp.yaml                (local directory)  ─┘
my-literal-file.yaml        (explicit, #1)     ─┐  merged after all paths,
other-literal-file.yaml     (explicit, #2)     ─┘  in the order given
```

## Install

```sh
go get github.com/andrewbenton/vipermerge
```

Requires Go 1.24+; depends on viper v1.21 and fsnotify v1.9.

## Usage

```go
package main

import (
	"fmt"
	"log"

	"github.com/andrewbenton/vipermerge"
)

func main() {
	m := vipermerge.New(
		"myapp", // look for myapp.<type>; required, no default
		vipermerge.WithType("yaml"),                  // default, shown for clarity
		vipermerge.WithLiterals("/run/myapp/extra.yaml"),
	)

	if err := m.Load(); err != nil {
		log.Fatal(err)
	}

	fmt.Println(m.GetString("listen"))
	fmt.Println(m.GetInt("workers"))

	var cfg struct {
		Listen  string   `mapstructure:"listen"`
		Workers int      `mapstructure:"workers"`
		Tags    []string `mapstructure:"tags"`
	}
	if err := m.Unmarshal(&cfg); err != nil {
		log.Fatal(err)
	}
	_ = cfg
}
```

If no search paths are given, the XDG-style defaults are used.

## Resolution model

1. **Search paths.** Taken from `WithPaths` / `AddPath`, or the defaults when
   none are set. Each path is checked in order for `<name>.<type>`. Every
   existing file is merged into the viper instance; files in later paths
   override files in earlier paths.
2. **Literal files.** Provided via `WithLiterals` / `AddLiteral`, merged
   after all search paths have been resolved, in the order given. Literal
   files override everything merged from search paths. A missing literal file
   is an error; a missing file in a search path is not.

## Default search paths

For config name `<name>`, in ascending precedence (later overrides earlier):

| # | Path                        | Notes                                     |
|---|-----------------------------|-------------------------------------------|
| 1 | `/etc/xdg/<name>`           | system, XDG                               |
| 2 | `/etc/<name>`               | system                                    |
| 3 | `$XDG_CONFIG_HOME/<name>`   | user, XDG; `~/.config/<name>` when unset  |
| 4 | `.`                         | current directory at `Load` time          |

So for name `myapp` and type `yaml` the looked-up files are
`/etc/xdg/myapp/myapp.yaml`, `/etc/myapp/myapp.yaml`,
`~/.config/myapp/myapp.yaml`, and `./myapp.yaml`.

All of this is overridable:

```go
m := vipermerge.New(
	"myapp",
	vipermerge.WithPaths("/opt/myapp/config", "/opt/myapp"), // replace defaults
)
m.AddPath("./etc") // append after the set above; found there, it wins
```

## Options

| Option                    | Default            | Meaning                                                        |
|---------------------------|--------------------|----------------------------------------------------------------|
| `New(name, opts …)`       | — (required)       | base name (without extension) looked up in every search path   |
| `WithType(typ)`           | `"yaml"`           | config format and file extension (`yaml`, `json`, `toml`, …)   |
| `WithPaths(paths ...)`    | XDG defaults       | search directories, replacing the defaults; no args = none     |
| `WithLiterals(files ...)` | none               | literal files merged after all path resolution, in order given |
| `WithViper(v)`            | fresh instance     | manage an existing viper instance instead of creating one (the manager applies its config type to it) |

## Watching for changes

Viper's own `WatchConfig` only watches a single active file, so `vipermerge`
implements watching itself on top of [fsnotify]. `Watch` resolves the
configuration once (as `Load` does) and then keeps it up to date:

```go
m := vipermerge.New("myapp", vipermerge.WithPaths(dirs...))
if err := m.Watch(func(err error) {
	if err != nil {
		log.Printf("reload failed, keeping last good config: %v", err)
		return
	}
	log.Printf("config reloaded: %v", m.MergedFiles())
}); err != nil {
	log.Fatal(err)
}
defer m.Close()
```

Semantics:

- Every *existing* search directory and the directory of every literal file
  is watched for create/write/rename/remove events on the config file name
  and every literal file name. Directories that do not exist when `Watch`
  is called are not watched.
- Events are debounced (500 ms), so a burst of events from one save triggers
  a single reload.
- Each reload re-runs the full resolution — a fresh viper instance with all
  found path files and all literal files merged — and atomically swaps it
  into the manager. Getters are safe to call (including from the callback)
  while a reload is in progress.
- If a reload fails (for example a literal file was removed), the last
  successfully loaded configuration remains active and the callback receives
  the error.
- `Watch` performs the manager's single initial resolution: a later `Load`
  reports `ErrAlreadyLoaded`. Paths and literals are fixed when `Watch` is
  called.
- `Close` stops the watcher and waits for it to finish; it is safe to call
  when not watching, or more than once.

## API

```go
func New(name string, opts ...Option) *Manager // name required

func (m *Manager) Load() error       // resolve and merge; call once
func (m *Manager) Watch(onChange func(err error)) error // resolve, then reload on change
func (m *Manager) Close() error      // stop the watcher; safe to call twice
func (m *Manager) AddPath(path)      // append a search dir (before Load/Watch)
func (m *Manager) AddLiteral(file)   // append a literal file (before Load/Watch)
func (m *Manager) Viper() *viper.Viper
func (m *Manager) SearchPaths() []string
func (m *Manager) MergedFiles() []string

// Accessors (delegate to the managed viper instance)
func (m *Manager) Get(key) any
func (m *Manager) GetString(key) string
func (m *Manager) GetInt(key) int
func (m *Manager) GetBool(key) bool
func (m *Manager) GetFloat64(key) float64
func (m *Manager) GetStringSlice(key) []string
func (m *Manager) GetStringMap(key) map[string]any
func (m *Manager) GetStringMapString(key) map[string]string
func (m *Manager) IsSet(key) bool
func (m *Manager) InConfig(key) bool
func (m *Manager) AllKeys() []string
func (m *Manager) AllSettings() map[string]any
func (m *Manager) Unmarshal(raw any, opts ...viper.DecoderConfigOption) error
```

### Errors

| Error              | When                                                            |
|--------------------|-----------------------------------------------------------------|
| `ErrNoConfig`      | no file found in any search path and no literal files provided  |
| `ErrAlreadyLoaded` | `Load` called more than once on the same Manager                |
| `ErrEmptyName`     | the config name is empty (e.g. `New("")`)                       |
| `ErrAlreadyWatching` | the Manager is already watching (`Close` it first)           |

Parse and I/O failures are wrapped with the offending file in the message.

## Notes

- `Load` and `Watch` are the entry points that do I/O; before one succeeds
  the managed instance reflects no configuration.
- A Manager's initial resolution happens exactly once (via `Load` or
  `Watch`). `Watch` keeps re-resolving on file changes; to re-resolve after
  changing paths or literals without watching, create a new Manager (or a
  new viper instance via `WithViper`).
- Merging is deep: maps from later files are merged into maps from earlier
  ones; scalars and slices from later files replace earlier values.
- Because the config type doubles as the file extension, `WithType("yml")`
  looks for `<name>.yml` and decodes it as YAML.

## Development

```sh
go test -race ./...
```

CI runs `go build`, `go vet` and `go test -race` on Go 1.24 (the minimum
version from `go.mod`) and current stable, plus a `gofmt` check, on pushes
and pull requests to `main`.

## License

[MIT](LICENSE)
