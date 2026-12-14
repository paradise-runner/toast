package watcher

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/paradise-runner/toast/internal/messages"
)

func newTestWatcher(t *testing.T) (*Watcher, chan tea.Msg) {
	t.Helper()
	ch := make(chan tea.Msg, 64)
	w, err := New(func(msg tea.Msg) { ch <- msg })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(w.Close)
	return w, ch
}

// waitDirs returns the next DirsChangedOnDiskMsg, or nil after timeout.
func waitDirs(ch chan tea.Msg, timeout time.Duration) *messages.DirsChangedOnDiskMsg {
	deadline := time.After(timeout)
	for {
		select {
		case msg := <-ch:
			if d, ok := msg.(messages.DirsChangedOnDiskMsg); ok {
				return &d
			}
		case <-deadline:
			return nil
		}
	}
}

func TestWatcher_CoalescesCreatesIntoOneDirsMsg(t *testing.T) {
	dir := t.TempDir()
	w, ch := newTestWatcher(t)
	if err := w.Watch(dir); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"a", "b", "c"} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0644); err != nil {
			t.Fatal(err)
		}
	}
	got := waitDirs(ch, 2*time.Second)
	if got == nil || !slices.Equal(got.Dirs, []string{dir}) {
		t.Fatalf("DirsChangedOnDiskMsg = %+v, want [%s]", got, dir)
	}
	if extra := waitDirs(ch, 3*dirDebounce); extra != nil {
		t.Fatalf("burst produced a second message: %+v", extra)
	}
}

func TestWatcher_UnwatchIsReferenceCounted(t *testing.T) {
	dir := t.TempDir()
	w, ch := newTestWatcher(t)
	for range 2 {
		if err := w.Watch(dir); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Unwatch(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "a"), nil, 0644); err != nil {
		t.Fatal(err)
	}
	if waitDirs(ch, 2*time.Second) == nil {
		t.Fatal("no event after dropping one of two references")
	}

	if err := w.Unwatch(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "b"), nil, 0644); err != nil {
		t.Fatal(err)
	}
	if got := waitDirs(ch, 3*dirDebounce); got != nil {
		t.Fatalf("event after the last reference was dropped: %+v", got)
	}
}

// A watched directory that is deleted and recreated is reported in Removed,
// and watching it again after dropping the reference covers the new directory.
func TestWatcher_RecreatedDirIsWatchedAgain(t *testing.T) {
	dir := t.TempDir()
	pkg := filepath.Join(dir, "pkg")
	if err := os.Mkdir(pkg, 0755); err != nil {
		t.Fatal(err)
	}
	w, ch := newTestWatcher(t)
	for _, p := range []string{dir, pkg} {
		if err := w.Watch(p); err != nil {
			t.Fatal(err)
		}
	}

	if err := os.Remove(pkg); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(pkg, 0755); err != nil {
		t.Fatal(err)
	}
	got := waitDirs(ch, 2*time.Second)
	if got == nil || !slices.Contains(got.Removed, pkg) {
		t.Fatalf("DirsChangedOnDiskMsg = %+v, want %s in Removed", got, pkg)
	}

	if err := w.Unwatch(pkg); err != nil {
		t.Fatal(err)
	}
	if err := w.Watch(pkg); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pkg, "a"), nil, 0644); err != nil {
		t.Fatal(err)
	}
	got = waitDirs(ch, 2*time.Second)
	if got == nil || !slices.Equal(got.Dirs, []string{pkg}) {
		t.Fatalf("DirsChangedOnDiskMsg = %+v, want [%s] from the recreated directory", got, pkg)
	}
}
