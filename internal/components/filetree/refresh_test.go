package filetree

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func flatNames(m Model) []string {
	var names []string
	for _, n := range m.flat[1:] {
		names = append(names, n.Name)
	}
	return names
}

func TestRefreshDirs_AddsAndRemovesEntriesKeepingExpansion(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "pkg"), 0755); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, filepath.Join(dir, "pkg", "a.go"))
	mustWrite(t, filepath.Join(dir, "old.go"))
	m := newTestModel(t, dir)
	m.expandPath(filepath.Join(dir, "pkg"))

	mustWrite(t, filepath.Join(dir, "new.go"))
	if err := os.Remove(filepath.Join(dir, "old.go")); err != nil {
		t.Fatal(err)
	}
	m.RefreshDirs([]string{dir})

	want := []string{"pkg", "a.go", "new.go"}
	if got := flatNames(m); !slices.Equal(got, want) {
		t.Fatalf("flat = %v, want %v", got, want)
	}
}

func TestRefreshDirs_RefreshesCollapsedLoadedDir(t *testing.T) {
	dir := t.TempDir()
	pkg := filepath.Join(dir, "pkg")
	if err := os.MkdirAll(pkg, 0755); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, filepath.Join(pkg, "a.go"))
	m := newTestModel(t, dir)
	m.expandPath(pkg)
	m.flat[1].Expanded = false
	m.rebuildFlat()

	mustWrite(t, filepath.Join(pkg, "b.go"))
	m.RefreshDirs([]string{pkg})
	if got := flatNames(m); !slices.Equal(got, []string{"pkg"}) {
		t.Fatalf("refresh expanded a collapsed dir: flat = %v", got)
	}
	m.expandPath(pkg)
	if got, want := flatNames(m), []string{"pkg", "a.go", "b.go"}; !slices.Equal(got, want) {
		t.Fatalf("flat after re-expand = %v, want %v", got, want)
	}
}

func TestRefreshDirs_ExpandedEmptyDirPicksUpNewFile(t *testing.T) {
	dir := t.TempDir()
	m := newTestModel(t, dir)
	if !slices.Contains(m.LoadedDirs(), dir) {
		t.Fatalf("LoadedDirs = %v, want the empty expanded root", m.LoadedDirs())
	}
	mustWrite(t, filepath.Join(dir, "a.go"))
	m.RefreshDirs([]string{dir})
	if got := flatNames(m); !slices.Equal(got, []string{"a.go"}) {
		t.Fatalf("flat = %v, want [a.go]", got)
	}
}

func TestRefreshDirs_KeepsSelectionOnSamePath(t *testing.T) {
	dir := t.TempDir()
	mustWrite(t, filepath.Join(dir, "b.go"))
	mustWrite(t, filepath.Join(dir, "c.go"))
	m := newTestModel(t, dir)
	m.selectPath(filepath.Join(dir, "c.go"))

	mustWrite(t, filepath.Join(dir, "a.go"))
	m.RefreshDirs([]string{dir})
	if got := m.flat[m.cursor].Path; got != filepath.Join(dir, "c.go") {
		t.Fatalf("selected = %q, want c.go", got)
	}
}

func TestRefreshDirs_ClampsCursorWhenSelectionRemoved(t *testing.T) {
	dir := t.TempDir()
	mustWrite(t, filepath.Join(dir, "a.go"))
	mustWrite(t, filepath.Join(dir, "b.go"))
	m := newTestModel(t, dir)
	m.selectPath(filepath.Join(dir, "b.go"))

	if err := os.Remove(filepath.Join(dir, "b.go")); err != nil {
		t.Fatal(err)
	}
	m.RefreshDirs([]string{dir})
	if m.cursor >= len(m.flat) {
		t.Fatalf("cursor %d out of range of %d rows", m.cursor, len(m.flat))
	}
}

func TestRefreshDirs_RepositionsInlineInput(t *testing.T) {
	dir := t.TempDir()
	pkg := filepath.Join(dir, "pkg")
	if err := os.MkdirAll(pkg, 0755); err != nil {
		t.Fatal(err)
	}
	m := newTestModel(t, dir)
	m.inlineInput = NewInlineInput(pkg, false)
	m.inlineInsertIdx = 2

	mustWrite(t, filepath.Join(dir, "a.go")) // sorts after pkg: pkg stays at row 1
	if err := os.MkdirAll(filepath.Join(dir, "aaa"), 0755); err != nil {
		t.Fatal(err)
	}
	m.RefreshDirs([]string{dir})
	if m.inlineInput == nil {
		t.Fatal("inline input was dropped")
	}
	if m.flat[m.inlineInsertIdx-1].Path != pkg {
		t.Fatalf("inline input row follows %q, want pkg", m.flat[m.inlineInsertIdx-1].Path)
	}
}

func TestReloadDir_KeepsExpandedSubdirs(t *testing.T) {
	dir := t.TempDir()
	pkg := filepath.Join(dir, "pkg")
	if err := os.MkdirAll(pkg, 0755); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, filepath.Join(pkg, "a.go"))
	m := newTestModel(t, dir)
	m.expandPath(pkg)

	mustWrite(t, filepath.Join(dir, "b.go"))
	m.reloadDir(dir)
	if got, want := flatNames(m), []string{"pkg", "a.go", "b.go"}; !slices.Equal(got, want) {
		t.Fatalf("flat = %v, want %v", got, want)
	}
}

// A directory deleted and recreated in one batch must not keep the old
// directory's children.
func TestRefreshDirs_RecreatedExpandedDirShowsNewListing(t *testing.T) {
	dir := t.TempDir()
	pkg := filepath.Join(dir, "pkg")
	if err := os.MkdirAll(pkg, 0755); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, filepath.Join(pkg, "old.go"))
	m := newTestModel(t, dir)
	m.expandPath(pkg)

	if err := os.RemoveAll(pkg); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(pkg, 0755); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, filepath.Join(pkg, "new.go"))
	m.ForgetChildren([]string{pkg, filepath.Join(pkg, "old.go")})
	m.RefreshDirs([]string{dir})

	want := []string{"pkg", "new.go"}
	if got := flatNames(m); !slices.Equal(got, want) {
		t.Fatalf("flat = %v, want %v", got, want)
	}
}
