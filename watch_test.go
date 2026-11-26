package vipermerge

import (
	"errors"
	"os"
	"testing"
	"time"
)

// awaitChange waits for the next change event matching wantErr, ignoring
// extra duplicate events (a single save can produce a burst). The deadline
// bounds the wait when no matching event ever arrives.
func awaitChange(t *testing.T, ch chan error, wantErr bool) error {
	t.Helper()
	deadline := time.After(10 * time.Second)
	for {
		select {
		case err := <-ch:
			if (err != nil) == wantErr {
				return err
			}
		case <-deadline:
			if wantErr {
				t.Fatal("timed out waiting for a reload error")
			}
			t.Fatal("timed out waiting for a reload")
			return nil
		}
	}
}

func TestWatchReloadsOnFileChange(t *testing.T) {
	d := t.TempDir()
	lit := writeFile(t, d, "extra.yaml", "b: lit1\n")
	writeFile(t, d, "myapp.yaml", "a: 1\nb: 1\n")

	m := New("myapp", WithPaths(d), WithLiterals(lit))
	changes := make(chan error, 16)
	if err := m.Watch(func(err error) { changes <- err }); err != nil {
		t.Fatal(err)
	}
	defer m.Close()

	if got := m.GetInt("a"); got != 1 {
		t.Fatalf("a = %d, want 1 (initial resolve)", got)
	}

	writeFile(t, d, "myapp.yaml", "a: 2\nb: 2\n")
	awaitChange(t, changes, false)
	if got := m.GetInt("a"); got != 2 {
		t.Fatalf("a = %d, want 2 after path file reload", got)
	}

	writeFile(t, d, "extra.yaml", "b: lit2\n")
	awaitChange(t, changes, false)
	if got := m.GetString("b"); got != "lit2" {
		t.Fatalf("b = %q, want lit2 after literal reload", got)
	}

	// Removing a literal file makes the reload fail; the last good
	// configuration must stay active.
	if err := os.Remove(lit); err != nil {
		t.Fatal(err)
	}
	if err := awaitChange(t, changes, true); err == nil {
		t.Fatal("wanted a reload error after removing a literal")
	}
	if got := m.GetString("b"); got != "lit2" {
		t.Fatalf("b = %q, want lit2 (last good config kept)", got)
	}

	// Restoring the literal recovers the manager.
	writeFile(t, d, "extra.yaml", "b: lit3\n")
	awaitChange(t, changes, false)
	if got := m.GetString("b"); got != "lit3" {
		t.Fatalf("b = %q, want lit3 after recovery", got)
	}
}

func TestWatchPerformsInitialLoad(t *testing.T) {
	d := t.TempDir()
	writeFile(t, d, "myapp.yaml", "a: 1\n")

	m := New("myapp", WithPaths(d))
	if err := m.Watch(func(error) {}); err != nil {
		t.Fatal(err)
	}
	defer m.Close()

	if got := m.GetInt("a"); got != 1 {
		t.Fatalf("a = %d, want 1", got)
	}
	if err := m.Load(); !errors.Is(err, ErrAlreadyLoaded) {
		t.Fatalf("Load after Watch = %v, want ErrAlreadyLoaded", err)
	}
}

func TestWatchTwice(t *testing.T) {
	d := t.TempDir()
	writeFile(t, d, "myapp.yaml", "a: 1\n")

	m := New("myapp", WithPaths(d))
	if err := m.Watch(func(error) {}); err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if err := m.Watch(func(error) {}); !errors.Is(err, ErrAlreadyWatching) {
		t.Fatalf("second Watch = %v, want ErrAlreadyWatching", err)
	}
}

func TestCloseWithoutWatch(t *testing.T) {
	m := New("myapp")
	if err := m.Close(); err != nil {
		t.Fatalf("first Close = %v, want nil", err)
	}
	if err := m.Close(); err != nil {
		t.Fatalf("second Close = %v, want nil", err)
	}
}
