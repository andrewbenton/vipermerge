package vipermerge

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/fsnotify/fsnotify"
	"github.com/spf13/viper"
)

// debounceInterval is how long the watcher waits after the first relevant
// event before re-resolving. Editors and atomic saves typically produce a
// burst of events for a single save, which should count as one change.
const debounceInterval = 500 * time.Millisecond

// watchState holds the runtime state of a running watcher. It is stored in
// Manager.watch for the duration of Watch and is not to be accessed directly.
type watchState struct {
	w    *fsnotify.Watcher
	stop chan struct{}
	done chan struct{}
}

// Watch resolves the configuration immediately (exactly as [Manager.Load]
// does) and, if that succeeds, starts watching every existing search
// directory and the directory of every literal file for changes to the
// config files.
//
// When a watched file changes, the configuration is re-resolved: a fresh
// viper instance is built by merging every existing path file and every
// literal file, and is atomically swapped into the manager. onChange is then
// called with a nil error. If a re-resolution fails (for example, a literal
// file was removed), the last successfully loaded configuration remains
// active and onChange is called with the error. onChange is called from the
// watcher's goroutine, so it is safe to call the manager's getters from it.
//
// The initial resolution merges into the currently managed instance
// (including one supplied via [WithViper]); each later reload replaces it.
// Watch performs the manager's single initial resolution, so a subsequent
// [Manager.Load] reports [ErrAlreadyLoaded]. Search paths and literals are
// fixed when Watch is called; directories that do not exist at that time are
// not watched.
func (m *Manager) Watch(onChange func(err error)) error {
	if onChange == nil {
		onChange = func(error) {}
	}

	m.resolveMu.Lock()
	defer m.resolveMu.Unlock()

	m.mu.RLock()
	watching := m.watch != nil
	m.mu.RUnlock()
	if watching {
		return ErrAlreadyWatching
	}
	if m.name == "" {
		return ErrEmptyName
	}

	w, err := fsnotify.NewWatcher()
	if err != nil {
		return fmt.Errorf("vipermerge: creating watcher: %w", err)
	}

	paths := m.searchPaths()
	literals := append([]string(nil), m.literals...)

	dirs := make(map[string]struct{})
	for _, dir := range paths {
		if dir := filepath.Clean(dir); dirExists(dir) {
			dirs[dir] = struct{}{}
		}
	}
	for _, file := range literals {
		if dir := filepath.Dir(filepath.Clean(file)); dirExists(dir) {
			dirs[dir] = struct{}{}
		}
	}
	for dir := range dirs {
		if err := w.Add(dir); err != nil {
			w.Close()
			return fmt.Errorf("vipermerge: watching %q: %w", dir, err)
		}
	}

	// The file names that trigger a reload: the config file name plus every
	// literal file name.
	names := make(map[string]struct{}, len(literals)+1)
	names[m.name+"."+m.configType] = struct{}{}
	for _, file := range literals {
		names[filepath.Base(filepath.Clean(file))] = struct{}{}
	}

	merged, err := resolve(m.v, m.name, m.configType, paths, literals)
	if err != nil {
		w.Close()
		return err
	}

	ws := &watchState{w: w, stop: make(chan struct{}), done: make(chan struct{})}
	m.mu.Lock()
	m.merged, m.loaded, m.watch = merged, true, ws
	m.mu.Unlock()

	go m.watchLoop(ws, paths, literals, names, onChange)
	return nil
}

// Close stops the watcher started by [Manager.Watch] and waits for it to
// finish. It is safe to call Close on a manager that is not watching, or more
// than once.
func (m *Manager) Close() error {
	m.mu.Lock()
	ws := m.watch
	m.watch = nil
	m.mu.Unlock()
	if ws == nil {
		return nil
	}
	close(ws.stop)
	<-ws.done
	return ws.w.Close()
}

func (m *Manager) watchLoop(ws *watchState, paths, literals []string, names map[string]struct{}, onChange func(error)) {
	trigger := make(chan struct{}, 1)

	pumpDone := make(chan struct{})
	go func() {
		for {
			select {
			case ev, ok := <-ws.w.Events:
				if !ok {
					return
				}
				if _, ok := names[filepath.Base(ev.Name)]; !ok {
					continue
				}
				if ev.Op&(fsnotify.Create|fsnotify.Write|fsnotify.Rename|fsnotify.Remove) == 0 {
					continue
				}
				select {
				case trigger <- struct{}{}:
				default:
				}
			case _, ok := <-ws.w.Errors:
				if !ok {
					return
				}
			case <-pumpDone:
				return
			}
		}
	}()
	defer close(pumpDone)
	defer close(ws.done)

	for {
		select {
		case <-trigger:
			select {
			case <-time.After(debounceInterval):
			case <-ws.stop:
				return
			}
			m.reload(paths, literals, onChange)
		case <-ws.stop:
			return
		}
	}
}

// reload re-resolves the configuration into a fresh viper instance and, on
// success, atomically swaps it into the manager. onChange is always called:
// with the error when re-resolution failed (the previous instance stays
// active), or with nil after a successful swap.
func (m *Manager) reload(paths, literals []string, onChange func(error)) {
	v := viper.New()
	merged, err := resolve(v, m.name, m.configType, paths, literals)
	if err != nil {
		onChange(err)
		return
	}
	m.mu.Lock()
	m.v, m.merged = v, merged
	m.mu.Unlock()
	onChange(nil)
}

func dirExists(dir string) bool {
	info, err := os.Stat(dir)
	return err == nil && info.IsDir()
}
