package app

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/paradise-runner/toast/internal/messages"
	"github.com/paradise-runner/toast/internal/watcher"
)

func TestDirsChangedOnDisk_RefreshesTreeAndDebouncesGitStatus(t *testing.T) {
	dir := t.TempDir()
	m := newTestApp(t, dir)
	if err := os.WriteFile(filepath.Join(dir, "new.go"), nil, 0644); err != nil {
		t.Fatal(err)
	}

	_, cmd := m.Update(messages.DirsChangedOnDiskMsg{Dirs: []string{dir}})
	if got := m.fileTree.LoadedDirs(); len(got) != 1 {
		t.Fatalf("LoadedDirs = %v", got)
	}
	m.fileTree.RestoreState(nil, "new.go", 0)
	if got := m.fileTree.SelectedPath(); got != "new.go" {
		t.Fatalf("new.go not in the tree after refresh (selected %q)", got)
	}
	if cmd == nil {
		t.Fatal("expected a debounced git status command")
	}
	first := m.gitStatusGen
	_, _ = m.Update(messages.FileChangedOnDiskMsg{Path: filepath.Join(dir, "new.go")})
	if m.gitStatusGen != first+1 {
		t.Fatalf("gitStatusGen = %d, want %d", m.gitStatusGen, first+1)
	}
	if _, cmd := m.Update(messages.GitStatusTickMsg{Generation: first}); cmd != nil {
		t.Fatal("stale git status tick ran git status")
	}
	if _, cmd := m.Update(messages.GitStatusTickMsg{Generation: m.gitStatusGen}); cmd == nil {
		t.Fatal("current git status tick did not run git status")
	}
}

func TestSyncTreeWatches_TracksLoadedDirs(t *testing.T) {
	dir := t.TempDir()
	pkg := filepath.Join(dir, "pkg")
	if err := os.MkdirAll(pkg, 0755); err != nil {
		t.Fatal(err)
	}
	m := newTestApp(t, dir)
	w, err := watcher.New(func(tea.Msg) {})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(w.Close)
	m.watcher = w

	m.syncTreeWatches()
	if !m.treeWatched[dir] || m.treeWatched[pkg] {
		t.Fatalf("treeWatched = %v, want only the root", m.treeWatched)
	}
	m.fileTree.RestoreState([]string{"pkg"}, "", 0)
	m.syncTreeWatches()
	if !m.treeWatched[pkg] {
		t.Fatalf("treeWatched = %v, want pkg after expanding it", m.treeWatched)
	}
	if err := os.Remove(pkg); err != nil {
		t.Fatal(err)
	}
	m.fileTree.RefreshDirs([]string{dir})
	m.syncTreeWatches()
	if m.treeWatched[pkg] {
		t.Fatalf("treeWatched = %v, want pkg dropped after removal", m.treeWatched)
	}
}

// waitDirsMsg returns the next DirsChangedOnDiskMsg from ch, or fails.
func waitDirsMsg(t *testing.T, ch chan tea.Msg) messages.DirsChangedOnDiskMsg {
	t.Helper()
	deadline := time.After(2 * time.Second)
	for {
		select {
		case msg := <-ch:
			if d, ok := msg.(messages.DirsChangedOnDiskMsg); ok {
				return d
			}
		case <-deadline:
			t.Fatal("no DirsChangedOnDiskMsg")
		}
	}
}

// Deleting and recreating an expanded directory must show the new listing
// and keep the sidebar watching the recreated directory.
func TestDirsChangedOnDisk_RecreatedExpandedDirIsReloadedAndWatched(t *testing.T) {
	dir := t.TempDir()
	pkg := filepath.Join(dir, "pkg")
	if err := os.MkdirAll(pkg, 0755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(pkg, "old.go"))
	m := newTestApp(t, dir)
	ch := make(chan tea.Msg, 64)
	w, err := watcher.New(func(msg tea.Msg) { ch <- msg })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(w.Close)
	m.watcher = w
	m.fileTree.RestoreState([]string{"pkg"}, "", 0)
	m.syncTreeWatches()

	if err := os.RemoveAll(pkg); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(pkg, 0755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(pkg, "new.go"))
	m.Update(waitDirsMsg(t, ch))

	m.fileTree.RestoreState([]string{"pkg"}, "pkg/new.go", 0)
	if got := m.fileTree.SelectedPath(); got != "pkg/new.go" {
		t.Fatalf("pkg/new.go not in the tree after refresh (selected %q)", got)
	}
	m.fileTree.RestoreState([]string{"pkg"}, "pkg/old.go", 0)
	if got := m.fileTree.SelectedPath(); got == "pkg/old.go" {
		t.Fatal("pkg/old.go still in the tree after its directory was recreated")
	}

	// Drain events from the recreate, then check the new directory is watched.
	for {
		select {
		case <-ch:
			continue
		case <-time.After(300 * time.Millisecond):
		}
		break
	}
	writeFile(t, filepath.Join(pkg, "later.go"))
	if got := waitDirsMsg(t, ch); !slices.Contains(got.Dirs, pkg) {
		t.Fatalf("DirsChangedOnDiskMsg = %+v, want %s: recreated directory is not watched", got, pkg)
	}
}
