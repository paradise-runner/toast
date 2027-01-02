package app

import (
	"os"
	"path/filepath"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/paradise-runner/toast/internal/config"
)

const headingDoc = "# One\n\ntext\n\n## Two\n\nmore\n"

func openHeadingDoc(t *testing.T) *Model {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "post.md")
	if err := os.WriteFile(path, []byte(headingDoc), 0644); err != nil {
		t.Fatalf("setup: %v", err)
	}
	m := newTestApp(t, dir)
	openFile(t, m, path)
	return m
}

// TestHeadingPicker_JumpsToHeading also covers the preview: it hides the
// editor, so it has to close for the jump to be visible.
func TestHeadingPicker_JumpsToHeading(t *testing.T) {
	m := openHeadingDoc(t)
	_ = m.runAction(config.ActionMarkdownPreview)
	if !m.previewOpen {
		t.Fatal("setup: expected the preview to be open")
	}
	_ = m.runAction(config.ActionGoToHeading)
	_ = m.handleKey(tea.KeyPressMsg{Code: tea.KeyDown})
	cmd := m.handleKey(tea.KeyPressMsg{Code: tea.KeyEnter})
	if cmd == nil {
		t.Fatal("expected a selection")
	}
	_, _ = m.Update(cmd())
	if got := m.editor.CursorLine(); got != 4 {
		t.Fatalf("cursor line = %d, want 4", got)
	}
	if m.previewOpen || m.headingPicker.IsOpen() || m.focus != FocusEditor {
		t.Fatalf("preview open %v, picker open %v, focus %v", m.previewOpen, m.headingPicker.IsOpen(), m.focus)
	}
}

func TestHeadingPicker_KeepsInputFromTheEditor(t *testing.T) {
	m := openHeadingDoc(t)
	m.setFocus(FocusEditor)
	_ = m.runAction(config.ActionGoToHeading)
	_ = m.handleKey(tea.KeyPressMsg{Code: 't', Text: "t"})
	_, _ = m.Update(tea.PasteMsg{Content: "wo"})
	if got := m.editor.Content(); got != headingDoc {
		t.Fatalf("input reached the buffer: %q", got)
	}
	cmd := m.handleKey(tea.KeyPressMsg{Code: tea.KeyEnter})
	if cmd == nil {
		t.Fatal("expected the query \"two\" to match a heading")
	}

	_ = m.runAction(config.ActionGoToHeading)
	_ = m.handleKey(tea.KeyPressMsg{Code: tea.KeyEscape})
	if m.headingPicker.IsOpen() {
		t.Fatal("escape should close the picker")
	}
	_ = m.runAction(config.ActionGoToHeading)
	_ = m.handleMouseClick(tea.MouseClickMsg{Button: tea.MouseLeft, X: 1, Y: 1})
	if m.headingPicker.IsOpen() {
		t.Fatal("a click should close the picker")
	}
}
