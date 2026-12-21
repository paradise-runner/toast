package editor

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/paradise-runner/toast/internal/buffer"
	"github.com/paradise-runner/toast/internal/clipboard"
	"github.com/paradise-runner/toast/internal/config"
	"github.com/paradise-runner/toast/internal/messages"
	"github.com/paradise-runner/toast/internal/syntax"
	"github.com/paradise-runner/toast/internal/theme"
)

// TestMain keeps clipboard access hermetic: Paste() must fall back to the
// internal store instead of shelling out to pbpaste/xclip, so tests never
// read or depend on the developer's real system clipboard.
func TestMain(m *testing.M) {
	clipboard.SetPasteFunc(func() (string, bool) { return "", false })
	os.Exit(m.Run())
}

// newTestModel builds a minimal editor model with the given content.
func newTestModel(content string) Model {
	m := New(nil, config.Config{})
	m.buf = buffer.NewEditBuffer(content)
	return m
}

func newThemedTestModel(t *testing.T, content string) Model {
	t.Helper()
	tm, err := theme.NewManager("toast-dark", "")
	if err != nil {
		t.Fatalf("theme setup: %v", err)
	}
	m := New(tm, config.Config{})
	m.buf = buffer.NewEditBuffer(content)
	m.path = "test.txt"
	m.viewWidth = 40
	m.viewHeight = 5
	m.recomputeGutterWidth()
	return m
}

// newTestModelWithPath builds a test model with a buffer ID and path set.
// Used by Task 3 save tests.
func newTestModelWithPath(content, path string, bufferID int) Model {
	m := newTestModel(content)
	m.path = path
	m.bufferID = bufferID
	return m
}

func TestSave_EmitsFileSavingMsg(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.txt")
	if err := os.WriteFile(path, []byte("hello\n"), 0644); err != nil {
		t.Fatalf("setup: %v", err)
	}

	m := newTestModelWithPath("hello\n", path, 1)
	cmd := m.save()
	if cmd == nil {
		t.Fatal("save() returned nil cmd")
	}

	// Execute the batch and collect all messages.
	// tea.Batch returns a single Cmd; we need to run it.
	// For a batch, the returned Cmd wraps multiple Cmds — run it directly.
	msg := cmd()

	// The first message from a Batch is a tea.BatchMsg ([]tea.Cmd).
	batchMsg, ok := msg.(tea.BatchMsg)
	if !ok {
		t.Fatalf("expected tea.BatchMsg, got %T", msg)
	}
	if len(batchMsg) != 2 {
		t.Fatalf("expected exactly 2 cmds in batch, got %d", len(batchMsg))
	}

	// The first cmd in the batch should synchronously return FileSavingMsg.
	savingMsg := batchMsg[0]()
	if _, ok := savingMsg.(messages.FileSavingMsg); !ok {
		t.Fatalf("expected FileSavingMsg as first cmd result, got %T", savingMsg)
	}
	fsmsg := savingMsg.(messages.FileSavingMsg)
	if fsmsg.BufferID != 1 {
		t.Fatalf("FileSavingMsg.BufferID = %d, want 1", fsmsg.BufferID)
	}
	if fsmsg.Path != path {
		t.Fatalf("FileSavingMsg.Path = %q, want %q", fsmsg.Path, path)
	}

	// The second cmd is the async write; run it and expect FileSavedMsg.
	savedMsg := batchMsg[1]()
	if fsm, ok := savedMsg.(messages.FileSavedMsg); !ok {
		t.Fatalf("expected FileSavedMsg as second cmd result, got %T", savedMsg)
	} else if fsm.Path != path {
		t.Fatalf("FileSavedMsg.Path = %q, want %q", fsm.Path, path)
	}
}

func TestSelectionRange_NoSelection(t *testing.T) {
	m := newTestModel("hello\nworld\n")
	_, _, active := m.selectionRange()
	if active {
		t.Fatal("expected no active selection")
	}
}

func TestSelectionRangeForLineUsesRawLineOffsets(t *testing.T) {
	m := newTestModel("0123456789abcdef\n")
	anchor := cursorPos{line: 0, col: 2}
	m.selectionAnchor = &anchor
	m.cursor = cursorPos{line: 0, col: 14}

	// The visible slice starts at byte 8. The renderer still needs the
	// selection expressed in raw line coordinates, not slice coordinates.
	r := m.selectionRangeForLine(0, 8, 16)
	if r == nil || *r != [2]int{8, 14} {
		t.Fatalf("selection range = %v, want [8 14]", r)
	}
}

func TestSelectionRangeForWrappedChunkUsesRawLineOffsets(t *testing.T) {
	m := newTestModel("0123456789abcdef\n")
	anchor := cursorPos{line: 0, col: 2}
	m.selectionAnchor = &anchor
	m.cursor = cursorPos{line: 0, col: 14}

	// A wrapped chunk beginning at byte 8 must receive [8,14], so the
	// highlighter and selection renderer agree on the same coordinate system.
	r := m.selectionRangeForLine(0, 8, 12)
	if r == nil || *r != [2]int{8, 12} {
		t.Fatalf("selection range = %v, want [8 12]", r)
	}
}

func TestCursorScreenPositionUsesCellWidthForEmoji(t *testing.T) {
	m := newThemedTestModel(t, "a🙂b\n")
	m.cursor = cursorPos{line: 0, col: len("a🙂")}

	v := m.View()
	if v.Cursor == nil {
		t.Fatal("expected cursor")
	}

	wantX := m.gutterWidth + 3
	if v.Cursor.Position.X != wantX {
		t.Fatalf("cursor X = %d, want %d", v.Cursor.Position.X, wantX)
	}
}

func TestScreenToBufferUsesCellWidthForEmoji(t *testing.T) {
	m := newTestModel("a🙂b\n")
	m.viewWidth = 40
	m.viewHeight = 5
	m.recomputeGutterWidth()

	_, col := m.screenToBuffer(m.gutterWidth+3, 0)
	if col != len("a🙂") {
		t.Fatalf("col at visual cell after emoji = %d, want %d", col, len("a🙂"))
	}
}

func TestCursorScreenPositionExpandsTabs(t *testing.T) {
	m := newThemedTestModel(t, "\tcall()\n")
	m.cursor = cursorPos{line: 0, col: 1}

	view := m.View()
	if view.Cursor == nil {
		t.Fatal("expected cursor")
	}
	if got, want := view.Cursor.Position.X, m.gutterWidth+4; got != want {
		t.Fatalf("cursor X after tab = %d, want %d", got, want)
	}
	if strings.ContainsRune(view.Content, '\t') {
		t.Fatal("rendered editor content must expand tabs to spaces")
	}
}

func TestScreenToBufferUsesExpandedTabCells(t *testing.T) {
	m := newTestModel("\talpha\n")
	m.viewWidth = 40
	m.viewHeight = 5
	m.recomputeGutterWidth()

	for cell := 0; cell < 4; cell++ {
		_, col := m.screenToBuffer(m.gutterWidth+cell, 0)
		if col != 0 {
			t.Fatalf("col inside expanded tab at cell %d = %d, want 0", cell, col)
		}
	}
	_, col := m.screenToBuffer(m.gutterWidth+4, 0)
	if col != 1 {
		t.Fatalf("col after expanded tab = %d, want 1", col)
	}
}

func TestMouseDragSelectionStaysAlignedAfterTab(t *testing.T) {
	m := newTestModel("\talpha beta\n")
	m.focused = true
	m.viewWidth = 40
	m.viewHeight = 5
	m.recomputeGutterWidth()

	updated, _ := m.Update(tea.MouseClickMsg{Button: tea.MouseLeft, X: m.gutterWidth + 4, Y: 0})
	m = updated.(Model)
	updated, _ = m.Update(tea.MouseMotionMsg{Button: tea.MouseLeft, X: m.gutterWidth + 9, Y: 0})
	m = updated.(Model)

	start, end, active := m.selectionRange()
	if !active || start != (cursorPos{line: 0, col: 1}) || end != (cursorPos{line: 0, col: 6}) {
		t.Fatalf("selection after tab = %v..%v active=%v, want {0,1}..{0,6}", start, end, active)
	}
}

func TestConfiguredTabWidthControlsCursorAndHitTesting(t *testing.T) {
	tm, err := theme.NewManager("toast-dark", "")
	if err != nil {
		t.Fatalf("theme setup: %v", err)
	}
	m := New(tm, config.Config{Editor: config.EditorConfig{TabWidth: 2}})
	m.buf = buffer.NewEditBuffer("\tx\n")
	m.path = "test.go"
	m.viewWidth = 20
	m.viewHeight = 3
	m.recomputeGutterWidth()
	m.cursor = cursorPos{line: 0, col: 1}

	view := m.View()
	if got, want := view.Cursor.Position.X, m.gutterWidth+2; got != want {
		t.Fatalf("cursor X with tab_width=2 = %d, want %d", got, want)
	}
	_, col := m.screenToBuffer(m.gutterWidth+2, 0)
	if col != 1 {
		t.Fatalf("hit-test col with tab_width=2 = %d, want 1", col)
	}
}

func TestSelectionRange_ForwardSingleLine(t *testing.T) {
	m := newTestModel("hello\nworld\n")
	anchor := cursorPos{line: 0, col: 1}
	m.selectionAnchor = &anchor
	m.cursor = cursorPos{line: 0, col: 4}
	start, end, active := m.selectionRange()
	if !active {
		t.Fatal("expected active selection")
	}
	if start != (cursorPos{0, 1}) || end != (cursorPos{0, 4}) {
		t.Fatalf("unexpected range: %v %v", start, end)
	}
}

func TestSelectionRange_BackwardSingleLine(t *testing.T) {
	m := newTestModel("hello\nworld\n")
	anchor := cursorPos{line: 0, col: 4}
	m.selectionAnchor = &anchor
	m.cursor = cursorPos{line: 0, col: 1}
	start, end, active := m.selectionRange()
	if !active {
		t.Fatal("expected active selection")
	}
	if start != (cursorPos{0, 1}) || end != (cursorPos{0, 4}) {
		t.Fatalf("unexpected range: %v %v", start, end)
	}
}

func TestSelectionRange_MultiLine(t *testing.T) {
	m := newTestModel("hello\nworld\n")
	anchor := cursorPos{line: 0, col: 3}
	m.selectionAnchor = &anchor
	m.cursor = cursorPos{line: 1, col: 2}
	start, end, active := m.selectionRange()
	if !active {
		t.Fatal("expected active selection")
	}
	if start != (cursorPos{0, 3}) || end != (cursorPos{1, 2}) {
		t.Fatalf("unexpected range: %v %v", start, end)
	}
}

func TestSelectedText_SingleLine(t *testing.T) {
	m := newTestModel("hello\nworld\n")
	anchor := cursorPos{line: 0, col: 1}
	m.selectionAnchor = &anchor
	m.cursor = cursorPos{line: 0, col: 4}
	got := m.selectedText()
	if got != "ell" {
		t.Fatalf("expected 'ell', got %q", got)
	}
}

func TestSelectedText_MultiLine(t *testing.T) {
	m := newTestModel("hello\nworld\n")
	anchor := cursorPos{line: 0, col: 3}
	m.selectionAnchor = &anchor
	m.cursor = cursorPos{line: 1, col: 2}
	got := m.selectedText()
	if got != "lo\nwo" {
		t.Fatalf("expected 'lo\\nwo', got %q", got)
	}
}

func TestDeleteSelection_SingleLine(t *testing.T) {
	m := newTestModel("hello\nworld\n")
	anchor := cursorPos{line: 0, col: 1}
	m.selectionAnchor = &anchor
	m.cursor = cursorPos{line: 0, col: 4}
	deleted := m.deleteSelection()
	if deleted != "ell" {
		t.Fatalf("expected deleted='ell', got %q", deleted)
	}
	if m.selectionAnchor != nil {
		t.Fatal("expected anchor cleared after delete")
	}
	if m.cursor != (cursorPos{0, 1}) {
		t.Fatalf("expected cursor at {0,1}, got %v", m.cursor)
	}
	if m.buf.String() != "ho\nworld\n" {
		t.Fatalf("unexpected buffer: %q", m.buf.String())
	}
}

func TestDeleteSelection_MultiLine(t *testing.T) {
	m := newTestModel("hello\nworld\n")
	anchor := cursorPos{line: 0, col: 3}
	m.selectionAnchor = &anchor
	m.cursor = cursorPos{line: 1, col: 2}
	deleted := m.deleteSelection()
	if deleted != "lo\nwo" {
		t.Fatalf("expected 'lo\\nwo', got %q", deleted)
	}
	if m.buf.String() != "helrld\n" {
		t.Fatalf("unexpected buffer: %q", m.buf.String())
	}
	if m.cursor != (cursorPos{0, 3}) {
		t.Fatalf("expected cursor at {0,3}, got %v", m.cursor)
	}
}

func TestDeleteSelection_NoOp_WhenNoSelection(t *testing.T) {
	m := newTestModel("hello\n")
	deleted := m.deleteSelection()
	if deleted != "" {
		t.Fatalf("expected empty deleted, got %q", deleted)
	}
	if m.buf.String() != "hello\n" {
		t.Fatal("buffer should be unchanged")
	}
}

// ── Task 2: Keyboard selection tests ─────────────────────────────────────────

func TestShiftRight_SetsAnchorAndMovesCursor(t *testing.T) {
	m := newTestModel("hello\n")
	m.focused = true
	m.cursor = cursorPos{0, 0}
	m2, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyRight, Mod: tea.ModShift})
	em := m2.(Model)
	if em.selectionAnchor == nil {
		t.Fatal("expected anchor set")
	}
	if *em.selectionAnchor != (cursorPos{0, 0}) {
		t.Fatalf("expected anchor at {0,0}, got %v", *em.selectionAnchor)
	}
	if em.cursor != (cursorPos{0, 1}) {
		t.Fatalf("expected cursor at {0,1}, got %v", em.cursor)
	}
}

func TestShiftLeft_ExtendsSelectionBackward(t *testing.T) {
	m := newTestModel("hello\n")
	m.focused = true
	m.cursor = cursorPos{0, 3}
	anchor := cursorPos{0, 3}
	m.selectionAnchor = &anchor
	m2, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyLeft, Mod: tea.ModShift})
	em := m2.(Model)
	if em.cursor != (cursorPos{0, 2}) {
		t.Fatalf("expected cursor at {0,2}, got %v", em.cursor)
	}
	if em.selectionAnchor == nil || *em.selectionAnchor != (cursorPos{0, 3}) {
		t.Fatalf("expected anchor at {0,3}, got %v", em.selectionAnchor)
	}
}

// ── Task 1: Option+Arrow word movement tests ──────────────────────────────────

func TestOptionLeft_MovesWordLeft(t *testing.T) {
	m := newTestModel("hello world\n")
	m.focused = true
	m.cursor = cursorPos{0, 11} // end of "world"
	m2, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyLeft, Mod: tea.ModAlt})
	em := m2.(Model)
	if em.cursor != (cursorPos{0, 6}) {
		t.Fatalf("expected cursor at {0,6} (start of 'world'), got %v", em.cursor)
	}
	if em.selectionAnchor != nil {
		t.Fatal("expected no selection")
	}
}

func TestOptionRight_MovesWordRight(t *testing.T) {
	m := newTestModel("hello world\n")
	m.focused = true
	m.cursor = cursorPos{0, 0}
	m2, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyRight, Mod: tea.ModAlt})
	em := m2.(Model)
	if em.cursor != (cursorPos{0, 5}) {
		t.Fatalf("expected cursor at {0,5} (byte offset past 'hello', before space), got %v", em.cursor)
	}
	if em.selectionAnchor != nil {
		t.Fatal("expected no selection")
	}
}

func TestCmdDown_EmptyBuffer_NoPanic(t *testing.T) {
	m := newTestModel("")
	m.focused = true
	m.Update(tea.KeyPressMsg{Code: tea.KeyDown, Mod: tea.ModSuper})
	// Should not panic; no assertions needed beyond not panicking
}

func TestShiftCmdRight_ExtendsExistingSelection(t *testing.T) {
	m := newTestModel("hello world\n")
	m.focused = true
	// Start with anchor already set from a prior selection
	anchor := cursorPos{0, 3}
	m.selectionAnchor = &anchor
	m.cursor = cursorPos{0, 5}
	m2, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyRight, Mod: tea.ModSuper | tea.ModShift})
	em := m2.(Model)
	// Anchor should remain at original position, not reset
	if em.selectionAnchor == nil {
		t.Fatal("expected anchor preserved")
	}
	if *em.selectionAnchor != (cursorPos{0, 3}) {
		t.Fatalf("expected anchor preserved at {0,3}, got %v", *em.selectionAnchor)
	}
	expectedCol := m.lineContentLen(0)
	if em.cursor != (cursorPos{0, expectedCol}) {
		t.Fatalf("expected cursor at {0,%d}, got %v", expectedCol, em.cursor)
	}
}

func TestShiftOptionLeft_SelectsWordLeft(t *testing.T) {
	m := newTestModel("hello world\n")
	m.focused = true
	m.cursor = cursorPos{0, 11}
	m2, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyLeft, Mod: tea.ModAlt | tea.ModShift})
	em := m2.(Model)
	if em.selectionAnchor == nil {
		t.Fatal("expected anchor set")
	}
	if *em.selectionAnchor != (cursorPos{0, 11}) {
		t.Fatalf("expected anchor at {0,11}, got %v", *em.selectionAnchor)
	}
	if em.cursor != (cursorPos{0, 6}) {
		t.Fatalf("expected cursor at {0,6}, got %v", em.cursor)
	}
}

func TestShiftOptionRight_SelectsWordRight(t *testing.T) {
	m := newTestModel("hello world\n")
	m.focused = true
	m.cursor = cursorPos{0, 0}
	m2, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyRight, Mod: tea.ModAlt | tea.ModShift})
	em := m2.(Model)
	if em.selectionAnchor == nil {
		t.Fatal("expected anchor set")
	}
	if *em.selectionAnchor != (cursorPos{0, 0}) {
		t.Fatalf("expected anchor at {0,0}, got %v", *em.selectionAnchor)
	}
	if em.cursor != (cursorPos{0, 5}) {
		t.Fatalf("expected cursor at {0,5}, got %v", em.cursor)
	}
}

// ── Alt+b / Alt+f legacy fallback (Ghostty, macOS Terminal) ────────────────────

func TestAltB_MovesWordLeft(t *testing.T) {
	m := newTestModel("hello world\n")
	m.focused = true
	m.cursor = cursorPos{0, 11} // end of "world"
	m2, _ := m.Update(tea.KeyPressMsg{Code: 'b', Mod: tea.ModAlt})
	em := m2.(Model)
	if em.cursor != (cursorPos{0, 6}) {
		t.Fatalf("expected cursor at {0,6} (start of 'world'), got %v", em.cursor)
	}
	if em.selectionAnchor != nil {
		t.Fatal("expected no selection")
	}
}

func TestAltF_MovesWordRight(t *testing.T) {
	m := newTestModel("hello world\n")
	m.focused = true
	m.cursor = cursorPos{0, 0}
	m2, _ := m.Update(tea.KeyPressMsg{Code: 'f', Mod: tea.ModAlt})
	em := m2.(Model)
	if em.cursor != (cursorPos{0, 5}) {
		t.Fatalf("expected cursor at {0,5} (end of 'hello'), got %v", em.cursor)
	}
	if em.selectionAnchor != nil {
		t.Fatal("expected no selection")
	}
}

func TestCtrlA_JumpsToLineStart(t *testing.T) {
	m := newTestModel("hello world\n")
	m.focused = true
	m.cursor = cursorPos{0, 7}
	m2, _ := m.Update(tea.KeyPressMsg{Code: 'a', Mod: tea.ModCtrl})
	em := m2.(Model)
	if em.cursor != (cursorPos{0, 0}) {
		t.Fatalf("expected cursor at {0,0}, got %v", em.cursor)
	}
	if em.selectionAnchor != nil {
		t.Fatal("expected no selection after ctrl+a")
	}
}

func TestCtrlE_JumpsToLineEnd(t *testing.T) {
	m := newTestModel("hello world\n")
	m.focused = true
	m.cursor = cursorPos{0, 3}
	m2, _ := m.Update(tea.KeyPressMsg{Code: 'e', Mod: tea.ModCtrl})
	em := m2.(Model)
	expectedCol := m.lineContentLen(0)
	if em.cursor != (cursorPos{0, expectedCol}) {
		t.Fatalf("expected cursor at {0,%d}, got %v", expectedCol, em.cursor)
	}
	if em.selectionAnchor != nil {
		t.Fatal("expected no selection after ctrl+e")
	}
}

// ── Task 2: Cmd+Arrow line/document jump tests ────────────────────────────────

func TestCmdLeft_JumpsToLineStart(t *testing.T) {
	m := newTestModel("hello world\n")
	m.focused = true
	m.cursor = cursorPos{0, 7}
	m2, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyLeft, Mod: tea.ModSuper})
	em := m2.(Model)
	if em.cursor != (cursorPos{0, 0}) {
		t.Fatalf("expected cursor at {0,0}, got %v", em.cursor)
	}
	if em.selectionAnchor != nil {
		t.Fatal("expected no selection")
	}
}

func TestCmdRight_JumpsToLineEnd(t *testing.T) {
	m := newTestModel("hello world\n")
	m.focused = true
	m.cursor = cursorPos{0, 0}
	m2, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyRight, Mod: tea.ModSuper})
	em := m2.(Model)
	expectedCol := m.lineContentLen(0)
	if em.cursor != (cursorPos{0, expectedCol}) {
		t.Fatalf("expected cursor at {0,%d}, got %v", expectedCol, em.cursor)
	}
	if em.selectionAnchor != nil {
		t.Fatal("expected no selection")
	}
}

func TestCmdUp_JumpsToDocStart(t *testing.T) {
	m := newTestModel("hello\nworld\nfoo\n")
	m.focused = true
	m.cursor = cursorPos{2, 3}
	m2, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyUp, Mod: tea.ModSuper})
	em := m2.(Model)
	if em.cursor != (cursorPos{0, 0}) {
		t.Fatalf("expected cursor at {0,0}, got %v", em.cursor)
	}
	if em.selectionAnchor != nil {
		t.Fatal("expected no selection")
	}
}

func TestCmdDown_JumpsToDocEnd(t *testing.T) {
	m := newTestModel("hello\nworld\nfoo\n")
	m.focused = true
	m.cursor = cursorPos{0, 0}
	m2, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyDown, Mod: tea.ModSuper})
	em := m2.(Model)
	lastLine := m.buf.LineCount() - 1
	expectedCol := m.lineContentLen(lastLine)
	if em.cursor != (cursorPos{lastLine, expectedCol}) {
		t.Fatalf("expected cursor at {%d,%d}, got %v", lastLine, expectedCol, em.cursor)
	}
	if em.selectionAnchor != nil {
		t.Fatal("expected no selection")
	}
}

func TestShiftCmdLeft_SelectsToLineStart(t *testing.T) {
	m := newTestModel("hello world\n")
	m.focused = true
	m.cursor = cursorPos{0, 7}
	m2, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyLeft, Mod: tea.ModSuper | tea.ModShift})
	em := m2.(Model)
	if em.selectionAnchor == nil {
		t.Fatal("expected anchor set")
	}
	if *em.selectionAnchor != (cursorPos{0, 7}) {
		t.Fatalf("expected anchor at {0,7}, got %v", *em.selectionAnchor)
	}
	if em.cursor != (cursorPos{0, 0}) {
		t.Fatalf("expected cursor at {0,0}, got %v", em.cursor)
	}
}

func TestShiftCmdRight_SelectsToLineEnd(t *testing.T) {
	m := newTestModel("hello world\n")
	m.focused = true
	m.cursor = cursorPos{0, 0}
	m2, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyRight, Mod: tea.ModSuper | tea.ModShift})
	em := m2.(Model)
	if em.selectionAnchor == nil {
		t.Fatal("expected anchor set")
	}
	if *em.selectionAnchor != (cursorPos{0, 0}) {
		t.Fatalf("expected anchor at {0,0}, got %v", *em.selectionAnchor)
	}
	expectedCol := m.lineContentLen(0)
	if em.cursor != (cursorPos{0, expectedCol}) {
		t.Fatalf("expected cursor at {0,%d}, got %v", expectedCol, em.cursor)
	}
}

func TestShiftCmdUp_SelectsToDocStart(t *testing.T) {
	m := newTestModel("hello\nworld\nfoo\n")
	m.focused = true
	m.cursor = cursorPos{2, 3}
	m2, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyUp, Mod: tea.ModSuper | tea.ModShift})
	em := m2.(Model)
	if em.selectionAnchor == nil {
		t.Fatal("expected anchor set")
	}
	if *em.selectionAnchor != (cursorPos{2, 3}) {
		t.Fatalf("expected anchor at {2,3}, got %v", *em.selectionAnchor)
	}
	if em.cursor != (cursorPos{0, 0}) {
		t.Fatalf("expected cursor at {0,0}, got %v", em.cursor)
	}
}

func TestShiftCmdDown_SelectsToDocEnd(t *testing.T) {
	m := newTestModel("hello\nworld\nfoo\n")
	m.focused = true
	m.cursor = cursorPos{0, 0}
	m2, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyDown, Mod: tea.ModSuper | tea.ModShift})
	em := m2.(Model)
	if em.selectionAnchor == nil {
		t.Fatal("expected anchor set")
	}
	if *em.selectionAnchor != (cursorPos{0, 0}) {
		t.Fatalf("expected anchor at {0,0}, got %v", *em.selectionAnchor)
	}
	lastLine := m.buf.LineCount() - 1
	expectedCol := m.lineContentLen(lastLine)
	if em.cursor != (cursorPos{lastLine, expectedCol}) {
		t.Fatalf("expected cursor at {%d,%d}, got %v", lastLine, expectedCol, em.cursor)
	}
}

func TestPlainRight_ClearsSelection(t *testing.T) {
	m := newTestModel("hello\n")
	m.focused = true
	anchor := cursorPos{0, 0}
	m.selectionAnchor = &anchor
	m.cursor = cursorPos{0, 2}
	m2, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyRight})
	em := m2.(Model)
	if em.selectionAnchor != nil {
		t.Fatal("expected selection cleared on plain Right")
	}
}

func TestCtrlA_JumpsToLineStart_MidDocument(t *testing.T) {
	m := newTestModel("hello\nworld\n")
	m.focused = true
	m.cursor = cursorPos{1, 3}
	m2, _ := m.Update(tea.KeyPressMsg{Code: 'a', Mod: tea.ModCtrl})
	em := m2.(Model)
	if em.cursor != (cursorPos{1, 0}) {
		t.Fatalf("expected cursor at {1,0}, got %v", em.cursor)
	}
	if em.selectionAnchor != nil {
		t.Fatal("expected no selection after ctrl+a")
	}
}

// ── Task 3: Copy, cut, paste, delete-selection tests ─────────────────────────

func TestCtrlC_CopiesSelection(t *testing.T) {
	m := newTestModel("hello\nworld\n")
	m.focused = true
	anchor := cursorPos{0, 1}
	m.selectionAnchor = &anchor
	m.cursor = cursorPos{0, 4}
	m2, _ := m.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	em := m2.(Model)
	// Selection stays active after copy (VS Code behavior)
	if em.selectionAnchor == nil {
		t.Fatal("expected selection to remain after copy")
	}
	// clipboard.Paste() reads the internal fallback
	got := clipboard.Paste()
	if got != "ell" {
		t.Fatalf("expected clipboard='ell', got %q", got)
	}
}

func TestCtrlX_CutsSelection(t *testing.T) {
	m := newTestModel("hello\n")
	m.focused = true
	anchor := cursorPos{0, 1}
	m.selectionAnchor = &anchor
	m.cursor = cursorPos{0, 4}
	m2, _ := m.Update(tea.KeyPressMsg{Code: 'x', Mod: tea.ModCtrl})
	em := m2.(Model)
	if em.selectionAnchor != nil {
		t.Fatal("expected selection cleared after cut")
	}
	if em.buf.String() != "ho\n" {
		t.Fatalf("unexpected buffer: %q", em.buf.String())
	}
	got := clipboard.Paste()
	if got != "ell" {
		t.Fatalf("expected clipboard='ell', got %q", got)
	}
}

func TestCtrlV_PasteAtCursor(t *testing.T) {
	clipboard.Copy("XYZ")
	m := newTestModel("hello\n")
	m.focused = true
	m.cursor = cursorPos{0, 2}
	m2, _ := m.Update(tea.KeyPressMsg{Code: 'v', Mod: tea.ModCtrl})
	em := m2.(Model)
	if em.buf.String() != "heXYZllo\n" {
		t.Fatalf("unexpected buffer: %q", em.buf.String())
	}
}

func TestCtrlV_PasteReplacesSelection(t *testing.T) {
	clipboard.Copy("XYZ")
	m := newTestModel("hello\n")
	m.focused = true
	anchor := cursorPos{0, 1}
	m.selectionAnchor = &anchor
	m.cursor = cursorPos{0, 4}
	m2, _ := m.Update(tea.KeyPressMsg{Code: 'v', Mod: tea.ModCtrl})
	em := m2.(Model)
	if em.buf.String() != "hXYZo\n" {
		t.Fatalf("unexpected buffer: %q", em.buf.String())
	}
	if em.selectionAnchor != nil {
		t.Fatal("expected selection cleared after paste")
	}
}

func TestBackspace_DeletesSelection(t *testing.T) {
	m := newTestModel("hello\n")
	m.focused = true
	anchor := cursorPos{0, 1}
	m.selectionAnchor = &anchor
	m.cursor = cursorPos{0, 4}
	m2, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyBackspace})
	em := m2.(Model)
	if em.buf.String() != "ho\n" {
		t.Fatalf("unexpected buffer: %q", em.buf.String())
	}
	if em.selectionAnchor != nil {
		t.Fatal("expected selection cleared")
	}
}

func TestDelete_DeletesSelection(t *testing.T) {
	m := newTestModel("hello\n")
	m.focused = true
	anchor := cursorPos{0, 1}
	m.selectionAnchor = &anchor
	m.cursor = cursorPos{0, 4}
	m2, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyDelete})
	em := m2.(Model)
	if em.buf.String() != "ho\n" {
		t.Fatalf("unexpected buffer: %q", em.buf.String())
	}
}

func TestTyping_ReplacesSelection(t *testing.T) {
	m := newTestModel("hello\n")
	m.focused = true
	anchor := cursorPos{0, 1}
	m.selectionAnchor = &anchor
	m.cursor = cursorPos{0, 4}
	m2, _ := m.Update(tea.KeyPressMsg{Code: 'X', Text: "X"})
	em := m2.(Model)
	if em.buf.String() != "hXo\n" {
		t.Fatalf("unexpected buffer: %q", em.buf.String())
	}
	if em.selectionAnchor != nil {
		t.Fatal("expected selection cleared after typing")
	}
}

func TestCtrlV_DeleteSelection_ThenPaste(t *testing.T) {
	clipboard.Copy("AB")
	m := newTestModel("hello\n")
	m.focused = true
	anchor := cursorPos{0, 1}
	m.selectionAnchor = &anchor
	m.cursor = cursorPos{0, 3}
	// "el" selected — replace with "AB"
	m2, _ := m.Update(tea.KeyPressMsg{Code: 'v', Mod: tea.ModCtrl})
	em := m2.(Model)
	if em.buf.String() != "hABlo\n" {
		t.Fatalf("unexpected buffer: %q", em.buf.String())
	}
}

// ── Task: Bracketed paste (tea.PasteMsg) ─────────────────────────────────────

func TestPasteMsg_InsertsAtCursor(t *testing.T) {
	m := newTestModel("hello\n")
	m.focused = true
	m.cursor = cursorPos{0, 2}
	m2, _ := m.Update(tea.PasteMsg{Content: "XYZ"})
	em := m2.(Model)
	if em.buf.String() != "heXYZllo\n" {
		t.Fatalf("unexpected buffer: %q", em.buf.String())
	}
	if em.cursor.col != 5 {
		t.Fatalf("expected cursor col 5, got %d", em.cursor.col)
	}
}

func TestPasteMsg_ReplacesSelection(t *testing.T) {
	m := newTestModel("hello\n")
	m.focused = true
	anchor := cursorPos{0, 1}
	m.selectionAnchor = &anchor
	m.cursor = cursorPos{0, 4}
	m2, _ := m.Update(tea.PasteMsg{Content: "XYZ"})
	em := m2.(Model)
	if em.buf.String() != "hXYZo\n" {
		t.Fatalf("unexpected buffer: %q", em.buf.String())
	}
	if em.selectionAnchor != nil {
		t.Fatal("expected selection cleared after paste")
	}
}

func TestPasteMsg_MultiLine(t *testing.T) {
	m := newTestModel("hello\n")
	m.focused = true
	m.cursor = cursorPos{0, 5}
	m2, _ := m.Update(tea.PasteMsg{Content: "foo\nbar"})
	em := m2.(Model)
	if em.buf.String() != "hellofoo\nbar\n" {
		t.Fatalf("unexpected buffer: %q", em.buf.String())
	}
	if em.cursor.line != 1 {
		t.Fatalf("expected cursor on line 1, got %d", em.cursor.line)
	}
	if em.cursor.col != 3 {
		t.Fatalf("expected cursor col 3, got %d", em.cursor.col)
	}
}

func TestPasteMsg_EmitsModified(t *testing.T) {
	m := newTestModel("hello")
	m.bufferID = 7
	m.focused = true
	_, cmd := m.Update(tea.PasteMsg{Content: "world"})
	if cmd == nil {
		t.Fatal("expected cmd from PasteMsg")
	}
	msg := cmd()
	bm, ok := msg.(messages.BufferModifiedMsg)
	if !ok {
		t.Fatalf("expected BufferModifiedMsg, got %T", msg)
	}
	if bm.BufferID != 7 {
		t.Fatalf("expected BufferID 7, got %d", bm.BufferID)
	}
	if !bm.Modified {
		t.Fatal("expected Modified=true after PasteMsg")
	}
}

// ── Task 4: Mouse selection tests ────────────────────────────────────────────

func TestMouseDrag_SetsSelection(t *testing.T) {
	m := newTestModel("hello\nworld\n")
	m.focused = true
	m.viewHeight = 10
	m.viewWidth = 40
	m.gutterWidth = 4

	// Press at X=4, Y=0 → buffer col = viewportLeft + (4 - gutterWidth) = 0, line = 0
	press := tea.MouseClickMsg{
		Button: tea.MouseLeft,
		X:      4, Y: 0,
	}
	m2, _ := m.Update(press)
	em := m2.(Model)
	if !em.mouseDragging {
		t.Fatal("expected mouseDragging=true after press")
	}

	// Motion to X=8, Y=0 → buffer col 4
	motion := tea.MouseMotionMsg{
		Button: tea.MouseLeft,
		X:      8, Y: 0,
	}
	m3, _ := em.Update(motion)
	em2 := m3.(Model)
	if em2.selectionAnchor == nil {
		t.Fatal("expected selection anchor set during drag")
	}
	if em2.cursor.col != 4 {
		t.Fatalf("expected cursor col 4, got %d", em2.cursor.col)
	}
}

func TestMouseRelease_NoMove_ClearsSelection(t *testing.T) {
	m := newTestModel("hello\n")
	m.focused = true
	m.viewHeight = 10
	m.viewWidth = 40
	m.gutterWidth = 4

	press := tea.MouseClickMsg{Button: tea.MouseLeft, X: 4, Y: 0}
	m2, _ := m.Update(press)
	em := m2.(Model)

	release := tea.MouseReleaseMsg{Button: tea.MouseLeft, X: 4, Y: 0}
	m3, _ := em.Update(release)
	em2 := m3.(Model)
	if em2.selectionAnchor != nil {
		t.Fatal("expected no selection on click without drag")
	}
	if em2.mouseDragging {
		t.Fatal("expected mouseDragging=false after release")
	}
}

// ── Task 1: BufferModifiedMsg emission tests ──────────────────────────────────

func TestHandleKey_TypeCharEmitsModified(t *testing.T) {
	m := newTestModel("hello")
	m.bufferID = 1
	m.focused = true

	_, cmd := m.Update(tea.KeyPressMsg{Text: "x"})

	if cmd == nil {
		t.Fatal("expected a command, got nil")
	}
	msg := cmd()
	bm, ok := msg.(messages.BufferModifiedMsg)
	if !ok {
		t.Fatalf("expected BufferModifiedMsg, got %T: %v", msg, msg)
	}
	if bm.BufferID != 1 {
		t.Fatalf("expected BufferID 1, got %d", bm.BufferID)
	}
	if !bm.Modified {
		t.Fatal("expected Modified=true after typing")
	}
}

func TestHandleKey_UndoEmitsModified(t *testing.T) {
	m := newTestModel("hello")
	m.bufferID = 2
	m.focused = true
	// Type a character to make buffer dirty, then mark saved, then undo.
	offset := m.cursorOffset()
	m.buf.Insert(offset, "x")
	m.buf.MarkSaved()

	_, cmd := m.Update(tea.KeyPressMsg{Code: 'z', Mod: tea.ModCtrl})

	if cmd == nil {
		t.Fatal("expected a command after undo")
	}
	msg := cmd()
	bm, ok := msg.(messages.BufferModifiedMsg)
	if !ok {
		t.Fatalf("expected BufferModifiedMsg, got %T", msg)
	}
	if bm.BufferID != 2 {
		t.Fatalf("expected BufferID 2, got %d", bm.BufferID)
	}
	if !bm.Modified {
		t.Fatal("expected Modified=true after undo")
	}
}

func TestHandleKey_ArrowUpDoesNotEmitModified(t *testing.T) {
	m := newTestModel("hello\nworld")
	m.bufferID = 3
	m.focused = true
	m.cursor = cursorPos{line: 1, col: 0} // start on line 1 so Up actually moves

	_, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyUp})
	if cmd != nil {
		msg := cmd()
		if _, ok := msg.(messages.BufferModifiedMsg); ok {
			t.Fatal("arrow up should not emit BufferModifiedMsg")
		}
	}
}

func TestHandleKey_CmdPasteEmitsModified(t *testing.T) {
	m := newTestModel("hello")
	m.bufferID = 4
	m.focused = true
	clipboard.Copy("world")

	_, cmd := m.Update(tea.KeyPressMsg{Code: 'v', Mod: tea.ModSuper})
	if cmd == nil {
		t.Fatal("expected cmd from cmd+v")
	}
	msg := cmd()
	bm, ok := msg.(messages.BufferModifiedMsg)
	if !ok {
		t.Fatalf("expected BufferModifiedMsg, got %T", msg)
	}
	if bm.BufferID != 4 {
		t.Fatalf("expected BufferID 4, got %d", bm.BufferID)
	}
	if !bm.Modified {
		t.Fatal("expected Modified=true after cmd+v paste")
	}
}

func TestHandleKey_UndoToSavedStateEmitsModifiedFalse(t *testing.T) {
	m := newTestModel("")
	m.bufferID = 6
	m.focused = true

	// Type a character to dirty the buffer.
	m.buf.Insert(0, "x")
	// Mark it saved — now buffer is clean.
	m.buf.MarkSaved()
	// Type another character to dirty again (gen=2, savedGen=1).
	m.buf.Insert(1, "y")
	// Now undo once → back to gen=1 == savedGen → Modified=false

	_, cmd := m.Update(tea.KeyPressMsg{Code: 'z', Mod: tea.ModCtrl})
	if cmd == nil {
		t.Fatal("expected cmd after undo")
	}
	msg := cmd()
	bm, ok := msg.(messages.BufferModifiedMsg)
	if !ok {
		t.Fatalf("expected BufferModifiedMsg, got %T", msg)
	}
	if bm.BufferID != 6 {
		t.Fatalf("expected BufferID 6, got %d", bm.BufferID)
	}
	if bm.Modified {
		t.Fatal("expected Modified=false after undoing back to saved state")
	}
}

func TestHandleKey_RedoEmitsModified(t *testing.T) {
	m := newTestModel("")
	m.bufferID = 7
	m.focused = true

	// Insert, mark saved, insert again, undo (clean), then redo (dirty again).
	m.buf.Insert(0, "x")
	m.buf.MarkSaved()    // savedGen=1, clean
	m.buf.Insert(1, "y") // gen=2, dirty
	m.buf.Undo()         // gen=1, clean again (preModified for the redo test = false)

	_, cmd := m.Update(tea.KeyPressMsg{Code: 'y', Mod: tea.ModCtrl})
	if cmd == nil {
		t.Fatal("expected cmd after redo")
	}
	msg := cmd()
	bm, ok := msg.(messages.BufferModifiedMsg)
	if !ok {
		t.Fatalf("expected BufferModifiedMsg, got %T", msg)
	}
	if bm.BufferID != 7 {
		t.Fatalf("expected BufferID 7, got %d", bm.BufferID)
	}
	if !bm.Modified {
		t.Fatal("expected Modified=true after redo")
	}
}

// TestEmitModified_AfterSave verifies emitModified returns Modified=false after MarkSaved.
func TestEmitModified_AfterSave(t *testing.T) {
	m := newTestModel("hello")
	m.bufferID = 4

	// Dirty the buffer.
	m.buf.Insert(0, "x")
	if !m.buf.Modified() {
		t.Fatal("buffer should be modified after insert")
	}

	// Simulate what save() does synchronously: mark saved.
	m.buf.MarkSaved()

	cmd := m.emitModified()
	if cmd == nil {
		t.Fatal("expected cmd from emitModified")
	}
	msg := cmd()
	bm, ok := msg.(messages.BufferModifiedMsg)
	if !ok {
		t.Fatalf("expected BufferModifiedMsg, got %T", msg)
	}
	if bm.BufferID != 4 {
		t.Fatalf("expected BufferID 4, got %d", bm.BufferID)
	}
	if bm.Modified {
		t.Fatal("expected Modified=false after MarkSaved")
	}
}

// newTestModelWithSyntax builds a test model with a real syntax highlighter.
func newTestModelWithSyntax(content, path string) Model {
	m := newTestModel(content)
	m.path = path
	tm, _ := theme.NewManager("toast-dark", "")
	h, _ := syntax.NewHighlighter(path, tm)
	if h != nil {
		h.Parse([]byte(content))
	}
	m.highlighter = h
	return m
}

// TestSave_EmitsFileSavedMsg verifies the save cmd emits FileSavedMsg on success.
func TestSave_EmitsFileSavedMsg(t *testing.T) {
	f, err := os.CreateTemp("", "toast-test-*.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(f.Name())
	f.Close()

	m := newTestModelWithPath("hello", f.Name(), 4)
	m.buf.Insert(0, "x")

	saveCmd := m.save()
	if saveCmd == nil {
		t.Fatal("expected saveCmd")
	}
	// save() now returns a tea.Batch; unwrap it.
	result := saveCmd()
	batchMsg, ok := result.(tea.BatchMsg)
	if !ok {
		t.Fatalf("expected tea.BatchMsg from save(), got %T", result)
	}
	if len(batchMsg) != 2 {
		t.Fatalf("expected exactly 2 cmds in batch, got %d", len(batchMsg))
	}
	// Second cmd is the async write.
	msg := batchMsg[1]()
	fs, ok := msg.(messages.FileSavedMsg)
	if !ok {
		t.Fatalf("expected FileSavedMsg, got %T", msg)
	}
	if fs.BufferID != 4 {
		t.Fatalf("expected BufferID 4, got %d", fs.BufferID)
	}
}

// ── Auto-save writes verbatim; explicit save applies transforms (issue #56) ──

// Regression test for issue #56: auto-save (SaveBufferMsg) must write the buffer
// verbatim — trailing spaces and a missing final newline survive — while an
// explicit ctrl+s still applies the configured trim/final-newline transforms.
func TestAutoSaveSaveBufferMsg_PreservesTrailingWhitespace(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "notes.md")
	if err := os.WriteFile(path, []byte("line one  \n"), 0644); err != nil {
		t.Fatalf("setup: %v", err)
	}

	m := newTestModelWithPath("line one  \nline two", path, 1)
	m.cfg.Editor.TrimTrailingWhitespaceOnSave = true
	m.cfg.Editor.InsertFinalNewlineOnSave = true

	runSaveCmd := func(t *testing.T, cmd tea.Cmd) {
		t.Helper()
		if cmd == nil {
			t.Fatal("expected non-nil save command")
		}
		result := cmd()
		batch, ok := result.(tea.BatchMsg)
		if !ok {
			t.Fatalf("expected tea.BatchMsg from save, got %T", result)
		}
		for _, c := range batch {
			c()
		}
	}

	// Auto-save request: buffer content must reach disk untouched.
	updated, autoCmd := m.Update(messages.SaveBufferMsg{BufferID: 1, Path: path})
	m = updated.(Model)
	runSaveCmd(t, autoCmd)
	if got, _ := os.ReadFile(path); string(got) != "line one  \nline two" {
		t.Fatalf("auto-save must write verbatim (trailing spaces + no final newline), got %q", got)
	}
	if m.buf.String() != "line one  \nline two" {
		t.Fatalf("auto-save must not replace the buffer, got %q", m.buf.String())
	}
	if m.buf.Modified() {
		t.Fatal("expected buffer clean after auto-save")
	}

	// Explicit ctrl+s: trim trailing whitespace and insert final newline.
	updated, manualCmd := m.Update(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
	m = updated.(Model)
	runSaveCmd(t, manualCmd)
	if got, _ := os.ReadFile(path); string(got) != "line one\nline two\n" {
		t.Fatalf("explicit save must trim + add final newline, got %q", got)
	}
}

// ── Cursor clamping after save-time buffer replacement ──────────────────────

// Regression test for the "slice bounds out of range [:6] with length 1" panic:
// auto-save trims trailing whitespace and replaces the buffer wholesale without
// moving the cursor, leaving cursor.col past the end of the (now shorter) line.
// The next edit (backspace) then slices line[:cursor.col] out of bounds.
func TestDeleteBackward_AfterTrimSave_NoPanic(t *testing.T) {
	m := newTestModel("      \nxyz\n")
	m.cursor.line = 0
	m.cursor.col = 6 // end of the whitespace-only line
	m.path = "test.txt"
	m.bufferID = 1
	m.cfg.Editor.TrimTrailingWhitespaceOnSave = true
	m.cfg.Editor.InsertFinalNewlineOnSave = true

	m.save() // trims line 0 to "" and replaces m.buf

	if got := m.buf.String(); got != "\nxyz\n" {
		t.Fatalf("unexpected buffer after trim save: %q", got)
	}
	if m.cursor.col != 0 {
		t.Fatalf("expected cursor col clamped to 0, got %d", m.cursor.col)
	}

	// Must not panic; cursor sits on the emptied line and backspace is a no-op.
	m.deleteBackward()
	if m.cursor.col != 0 {
		t.Fatalf("expected cursor col 0 after backspace, got %d", m.cursor.col)
	}
}

func TestDeleteBackward_AfterTrimSave_MidLine(t *testing.T) {
	m := newTestModel("abc   \nxyz\n")
	m.cursor.line = 0
	m.cursor.col = 6 // end of line including trailing spaces
	m.path = "test.txt"
	m.bufferID = 1
	m.cfg.Editor.TrimTrailingWhitespaceOnSave = true
	m.cfg.Editor.InsertFinalNewlineOnSave = true

	m.save() // trims line 0 to "abc" and replaces m.buf

	if got := m.buf.String(); got != "abc\nxyz\n" {
		t.Fatalf("unexpected buffer after trim save: %q", got)
	}
	if m.cursor.col != 3 {
		t.Fatalf("expected cursor col clamped to 3, got %d", m.cursor.col)
	}

	// Backspace at end of "abc" removes the trailing 'c'.
	m.deleteBackward()
	if got := m.buf.String(); got != "ab\nxyz\n" {
		t.Fatalf("unexpected buffer after backspace: %q", got)
	}
	if m.cursor.col != 2 {
		t.Fatalf("expected cursor col 2 after backspace, got %d", m.cursor.col)
	}
}

// The operation-level guards must also keep stale cursors in bounds, in case
// any other code path leaves cursor.col past the line end.
func TestDeleteBackward_StaleCursor_NoPanic(t *testing.T) {
	m := newTestModel("short\n")
	m.cursor.line = 0
	m.cursor.col = 100 // corrupt state: beyond line length

	// Must not panic; clamps to the line end then deletes the last rune.
	m.deleteBackward()
	if got := m.buf.String(); got != "shor\n" {
		t.Fatalf("unexpected buffer after backspace: %q", got)
	}
}

// ── Syntax re-parse after edits ──────────────────────────────────────────────

func TestReparseSyntax_AfterTyping(t *testing.T) {
	// Start with a Go file. "func" on line 0 should be highlighted as a keyword.
	src := "func main() {}\n"
	m := newTestModelWithSyntax(src, "main.go")
	m.focused = true
	if m.highlighter == nil {
		t.Skip("no highlighter available")
	}

	// Verify "func" is highlighted before editing.
	spans := m.highlighter.HighlightLine(0, src)
	hasFuncKeyword := false
	for _, s := range spans {
		if s.Style == "keyword" {
			hasFuncKeyword = true
			break
		}
	}
	if !hasFuncKeyword {
		t.Fatal("expected 'keyword' span on line 0 before edit")
	}

	// Type a character — this mutates the buffer.
	m2, _ := m.Update(tea.KeyPressMsg{Code: 'x', Text: "x"})
	em := m2.(Model)

	// The tree must reflect the new content "xfunc main() {}\n".
	if em.buf.String() != "xfunc main() {}\n" {
		t.Fatalf("unexpected buffer content: %q", em.buf.String())
	}
	// HighlightLine must not panic or use stale byte offsets.
	newLine := em.buf.LineAt(0)
	_ = em.highlighter.HighlightLine(0, newLine)
}

func TestReparseSyntax_AfterDelete(t *testing.T) {
	// Delete a character and verify the tree is updated (no stale-tree panic).
	src := "func main() {}\n"
	m := newTestModelWithSyntax(src, "main.go")
	m.focused = true
	m.cursor = cursorPos{0, 4} // after "func"
	if m.highlighter == nil {
		t.Skip("no highlighter available")
	}

	m2, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyBackspace})
	em := m2.(Model)

	newLine := em.buf.LineAt(0)
	_ = em.highlighter.HighlightLine(0, newLine) // must not panic or use stale offsets
}

func TestReparseSyntax_AfterPasteMsg(t *testing.T) {
	// Paste a string literal into a Go buffer and verify highlighting works.
	src := "package main\n"
	m := newTestModelWithSyntax(src, "main.go")
	m.focused = true
	m.cursor = cursorPos{0, 12} // end of "package main"
	if m.highlighter == nil {
		t.Skip("no highlighter available")
	}

	m2, _ := m.Update(tea.PasteMsg{Content: ` // comment`})
	em := m2.(Model)

	newLine := em.buf.LineAt(0)
	spans := em.highlighter.HighlightLine(0, newLine)
	hasComment := false
	for _, s := range spans {
		if s.Style == "comment" {
			hasComment = true
			break
		}
	}
	if !hasComment {
		t.Fatalf("expected 'comment' span after pasting comment text, got spans: %v", spans)
	}
}

func TestReparseSyntax_AfterUndo(t *testing.T) {
	// Type a character, undo it, verify tree matches original content.
	src := "package main\n"
	m := newTestModelWithSyntax(src, "main.go")
	m.focused = true
	if m.highlighter == nil {
		t.Skip("no highlighter available")
	}

	// Type "x"
	m2, _ := m.Update(tea.KeyPressMsg{Code: 'x', Text: "x"})
	em := m2.(Model)
	if em.buf.String() != "xpackage main\n" {
		t.Fatalf("unexpected buffer after typing: %q", em.buf.String())
	}

	// Undo
	m3, _ := em.Update(tea.KeyPressMsg{Code: 'z', Mod: tea.ModCtrl})
	em2 := m3.(Model)
	if em2.buf.String() != src {
		t.Fatalf("unexpected buffer after undo: %q", em2.buf.String())
	}

	// Tree should reflect original content — HighlightLine must not panic.
	origLine := em2.buf.LineAt(0)
	spans := em2.highlighter.HighlightLine(0, origLine)
	_ = spans // no panic; tree is current
}

// ── Binary file guard ─────────────────────────────────────────────────────────

func TestFileLoadedMsg_Binary_SetsBinaryFile(t *testing.T) {
	m := newTestModel("hello\n")
	m.pendingBufferID = 1
	updated, _ := m.Update(fileLoadedMsg{bufferID: 1, path: "photo.png", isBinary: true})
	result := updated.(Model)
	if !result.binaryFile {
		t.Fatal("expected binaryFile=true after loading binary fileLoadedMsg")
	}
}

func TestFileLoadedMsg_Binary_EmptyBuffer(t *testing.T) {
	m := newTestModel("hello\n")
	m.pendingBufferID = 1
	updated, _ := m.Update(fileLoadedMsg{bufferID: 1, path: "photo.png", isBinary: true})
	result := updated.(Model)
	if result.buf.String() != "" {
		t.Fatalf("expected empty buffer for binary file, got %q", result.buf.String())
	}
}

func TestFileLoadedMsg_Binary_NilHighlighter(t *testing.T) {
	m := newTestModel("hello\n")
	m.pendingBufferID = 1
	updated, _ := m.Update(fileLoadedMsg{bufferID: 1, path: "photo.png", isBinary: true})
	result := updated.(Model)
	if result.highlighter != nil {
		t.Fatal("expected nil highlighter for binary file")
	}
}

func TestFileLoadedMsg_Binary_ViewShowsExternalOpenButton(t *testing.T) {
	m := newThemedTestModel(t, "hello\n")
	m.pendingBufferID = 1
	updated, _ := m.Update(fileLoadedMsg{bufferID: 1, path: "photo.png", isBinary: true})
	m = updated.(Model)

	content := m.View().Content
	if !strings.Contains(content, "Binary file") {
		t.Fatalf("expected binary message in view, got %q", content)
	}
	if !strings.Contains(content, "open with default app") {
		t.Fatalf("expected external-open button in view, got %q", content)
	}
	for i, line := range strings.Split(content, "\n") {
		if got := lipgloss.Width(line); got != m.viewWidth {
			t.Fatalf("line %d width = %d, want %d", i, got, m.viewWidth)
		}
	}
}

func TestFileLoadedMsg_Binary_OpenButtonEmitsExternalOpenMsg(t *testing.T) {
	m := newThemedTestModel(t, "hello\n")
	m.pendingBufferID = 1
	updated, _ := m.Update(fileLoadedMsg{bufferID: 1, path: "photo.png", isBinary: true})
	m = updated.(Model)

	x, y, w, ok := m.openExternalButtonBounds()
	if !ok {
		t.Fatal("expected external-open button bounds")
	}

	_, cmd := m.Update(tea.MouseClickMsg{Button: tea.MouseLeft, X: x + w/2, Y: y})
	if cmd == nil {
		t.Fatal("expected external-open command")
	}
	msg := cmd()
	openMsg, ok := msg.(messages.OpenExternalFileMsg)
	if !ok {
		t.Fatalf("expected OpenExternalFileMsg, got %T", msg)
	}
	if openMsg.Path != "photo.png" {
		t.Fatalf("path = %q, want %q", openMsg.Path, "photo.png")
	}
}

func TestFileLoadedMsg_LoadError_ShowsUnavailableLandingPage(t *testing.T) {
	m := newThemedTestModel(t, "hello\n")
	m.pendingBufferID = 1
	updated, _ := m.Update(fileLoadedMsg{bufferID: 1, path: "secret.pdf", loadErr: "permission denied"})
	m = updated.(Model)

	if !m.cannotDisplayFile() {
		t.Fatal("expected load error to make file unavailable")
	}
	if m.buf.String() != "" {
		t.Fatalf("expected empty buffer for load error, got %q", m.buf.String())
	}

	_, cmd := m.Update(tea.KeyPressMsg{Code: 'x', Text: "x"})
	if cmd != nil {
		t.Fatal("expected typing to be ignored for load error")
	}
	if m.buf.String() != "" {
		t.Fatalf("expected buffer to remain empty after typing, got %q", m.buf.String())
	}

	content := m.View().Content
	if !strings.Contains(content, "Unable to open file") {
		t.Fatalf("expected load-error message in view, got %q", content)
	}
	if !strings.Contains(content, "permission denied") {
		t.Fatalf("expected load error detail in view, got %q", content)
	}
	if !strings.Contains(content, "open with default app") {
		t.Fatalf("expected external-open button in view, got %q", content)
	}
}

func TestFileLoadedMsg_BinaryThenText_ClearsBinaryFile(t *testing.T) {
	m := newTestModel("")
	// First: load a binary file
	m.pendingBufferID = 1
	updated, _ := m.Update(fileLoadedMsg{bufferID: 1, path: "photo.png", isBinary: true})
	m = updated.(Model)
	// Then: load a text file
	m.pendingBufferID = 2
	updated, _ = m.Update(fileLoadedMsg{bufferID: 2, path: "main.go", content: "package main\n"})
	m = updated.(Model)
	if m.binaryFile {
		t.Fatal("expected binaryFile=false after loading a text file following a binary")
	}
	if m.buf.String() != "package main\n" {
		t.Fatalf("expected buffer to contain text content, got %q", m.buf.String())
	}
}

// ── deleteWordBackward ────────────────────────────────────────────────────────

func TestDeleteWordBackward_MidWord(t *testing.T) {
	// Cursor after "hello" — should delete the whole word.
	m := newTestModel("hello world\n")
	m.cursor = cursorPos{line: 0, col: 5} // after "hello"
	m.deleteWordBackward()
	if m.buf.String() != " world\n" {
		t.Fatalf("expected ' world\\n', got %q", m.buf.String())
	}
	if m.cursor != (cursorPos{0, 0}) {
		t.Fatalf("expected cursor at {0,0}, got %v", m.cursor)
	}
}

func TestDeleteWordBackward_AfterSpace(t *testing.T) {
	// Cursor after "hello " — should skip the space then delete "hello".
	m := newTestModel("hello world\n")
	m.cursor = cursorPos{line: 0, col: 6} // after "hello "
	m.deleteWordBackward()
	if m.buf.String() != "world\n" {
		t.Fatalf("expected 'world\\n', got %q", m.buf.String())
	}
	if m.cursor != (cursorPos{0, 0}) {
		t.Fatalf("expected cursor at {0,0}, got %v", m.cursor)
	}
}

func TestDeleteWordBackward_AtLineStart_JoinsLines(t *testing.T) {
	// Cursor at start of line 1 — should delete the newline (join lines).
	m := newTestModel("hello\nworld\n")
	m.cursor = cursorPos{line: 1, col: 0}
	m.deleteWordBackward()
	if m.buf.String() != "helloworld\n" {
		t.Fatalf("expected 'helloworld\\n', got %q", m.buf.String())
	}
	if m.cursor != (cursorPos{0, 5}) {
		t.Fatalf("expected cursor at {0,5}, got %v", m.cursor)
	}
}

func TestDeleteWordBackward_AtBufferStart_NoOp(t *testing.T) {
	// Cursor at very start — nothing to delete.
	m := newTestModel("hello\n")
	m.cursor = cursorPos{line: 0, col: 0}
	m.deleteWordBackward()
	if m.buf.String() != "hello\n" {
		t.Fatalf("expected buffer unchanged, got %q", m.buf.String())
	}
	if m.cursor != (cursorPos{0, 0}) {
		t.Fatalf("expected cursor unchanged at {0,0}, got %v", m.cursor)
	}
}

func TestDeleteWordBackward_WithActiveSelection_DeletesSelection(t *testing.T) {
	// With active selection, should delete selection (same as plain backspace).
	m := newTestModel("hello world\n")
	anchor := cursorPos{line: 0, col: 0}
	m.selectionAnchor = &anchor
	m.cursor = cursorPos{line: 0, col: 5} // "hello" selected
	m.deleteWordBackward()
	if m.buf.String() != " world\n" {
		t.Fatalf("expected ' world\\n', got %q", m.buf.String())
	}
	if m.selectionAnchor != nil {
		t.Fatal("expected selection cleared after delete")
	}
	if m.cursor != (cursorPos{0, 0}) {
		t.Fatalf("expected cursor at {0,0}, got %v", m.cursor)
	}
}

// ── Go-to-Line ────────────────────────────────────────────────────────────────

func TestGoToLine_SetsCursor(t *testing.T) {
	// Build a 20-line model (lines 0–19).
	lines := make([]string, 20)
	for i := range lines {
		lines[i] = "line content"
	}
	content := ""
	for _, l := range lines {
		content += l + "\n"
	}
	m := newTestModel(content)

	// Set a selection anchor to verify it gets cleared.
	anchor := cursorPos{line: 2, col: 3}
	m.selectionAnchor = &anchor
	m.cursor = cursorPos{line: 0, col: 0}

	// Dispatch GoToLineMsg for line 5 (0-based).
	updated, cmd := m.Update(messages.GoToLineMsg{Line: 5})
	if cmd != nil {
		t.Fatal("expected no cmd from GoToLineMsg")
	}
	result := updated.(Model)

	if result.cursor.line != 5 {
		t.Fatalf("expected cursor.line=5, got %d", result.cursor.line)
	}
	if result.cursor.col != 0 {
		t.Fatalf("expected cursor.col=0, got %d", result.cursor.col)
	}
	if result.selectionAnchor != nil {
		t.Fatal("expected selectionAnchor to be nil after GoToLineMsg")
	}
}

func TestGoToLine_ClampsBelowZero(t *testing.T) {
	content := "line1\nline2\nline3\n"
	m := newTestModel(content)

	updated, _ := m.Update(messages.GoToLineMsg{Line: -5})
	result := updated.(Model)
	if result.cursor.line != 0 {
		t.Fatalf("expected cursor.line=0 when clamped from negative, got %d", result.cursor.line)
	}
}

func TestGoToLine_ClampsAboveLastLine(t *testing.T) {
	content := "line1\nline2\nline3\n"
	m := newTestModel(content)

	updated, _ := m.Update(messages.GoToLineMsg{Line: 999})
	result := updated.(Model)
	lineCount := m.buf.LineCount()
	if result.cursor.line != lineCount-1 {
		t.Fatalf("expected cursor.line=%d when clamped from 999, got %d", lineCount-1, result.cursor.line)
	}
}

func TestLineCount_ReturnsBufferLineCount(t *testing.T) {
	content := "line1\nline2\nline3\n"
	m := newTestModel(content)
	if m.LineCount() != m.buf.LineCount() {
		t.Fatalf("expected LineCount()=%d, got %d", m.buf.LineCount(), m.LineCount())
	}
}

// ── Go-to-Definition ─────────────────────────────────────────────────────────

func TestCtrlHoverRequestsDefinitionOncePerWord(t *testing.T) {
	m := newThemedTestModel(t, "call(target)\n")
	m.path = "/tmp/main.go"
	m.bufferID = 7

	updated, cmd := m.Update(tea.MouseMotionMsg{Mod: tea.ModCtrl, X: m.gutterWidth + 6, Y: 0})
	result := updated.(Model)
	if cmd == nil {
		t.Fatal("expected definition request")
	}
	request, ok := cmd().(messages.DefinitionRequestMsg)
	if !ok {
		t.Fatalf("expected DefinitionRequestMsg, got %T", cmd())
	}
	if request.BufferID != 7 || request.Line != 0 || request.Navigate {
		t.Fatalf("unexpected request: %#v", request)
	}

	_, repeated := result.Update(tea.MouseMotionMsg{Mod: tea.ModCtrl, X: result.gutterWidth + 8, Y: 0})
	if repeated != nil {
		t.Fatal("expected no repeated request while hovering the same word")
	}
}

func TestCtrlClickUsesAvailableDefinition(t *testing.T) {
	m := newThemedTestModel(t, "call(target)\n")
	m.path = "/tmp/main.go"
	m.bufferID = 7

	updated, cmd := m.Update(tea.MouseMotionMsg{Mod: tea.ModCtrl, X: m.gutterWidth + 6, Y: 0})
	m = updated.(Model)
	request := cmd().(messages.DefinitionRequestMsg)
	updated, _ = m.Update(messages.DefinitionResultMsg{
		BufferID: 7, SourceLine: request.Line, SourceCol: request.Col,
		Path: "/tmp/target.go", Line: 10, Col: 3,
	})
	m = updated.(Model)
	if !m.definitionLink.visible {
		t.Fatal("expected the definition link to become visible")
	}

	_, cmd = m.Update(tea.MouseClickMsg{Button: tea.MouseLeft, Mod: tea.ModCtrl, X: m.gutterWidth + 7, Y: 0})
	if cmd == nil {
		t.Fatal("expected cached definition navigation")
	}
	navigation, ok := cmd().(messages.DefinitionResultMsg)
	if !ok {
		t.Fatalf("expected DefinitionResultMsg, got %T", cmd())
	}
	if !navigation.Navigate || navigation.Path != "/tmp/target.go" || navigation.Line != 10 {
		t.Fatalf("unexpected navigation: %#v", navigation)
	}
}

func TestGoToPositionConvertsUTF16ColumnToByteOffset(t *testing.T) {
	m := newTestModel("a😀éz\n")
	updated, _ := m.Update(messages.GoToPositionMsg{Line: 0, Col: 4})
	result := updated.(Model)
	if result.CursorCol() != len("a😀é") {
		t.Fatalf("cursor col = %d, want %d", result.CursorCol(), len("a😀é"))
	}
}

func TestFindReplaceOptions(t *testing.T) {
	m := newTestModel("foo Foo food bar_foo foo\n")

	tests := []struct {
		name      string
		matchCase bool
		wholeWord bool
		want      int
	}{
		{name: "case insensitive partial", want: 5},
		{name: "case sensitive partial", matchCase: true, want: 4},
		{name: "case insensitive whole word", wholeWord: true, want: 3},
		{name: "case sensitive whole word", matchCase: true, wholeWord: true, want: 2},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			updated, _ := m.Update(messages.FindReplaceQueryChangedMsg{
				Query:     "foo",
				MatchCase: tt.matchCase,
				WholeWord: tt.wholeWord,
			})
			gotModel := updated.(Model)
			_, total := gotModel.FindStatus()
			if total != tt.want {
				t.Fatalf("matches = %d, want %d", total, tt.want)
			}
		})
	}
}

func TestFindReplaceNavigateMovesViewport(t *testing.T) {
	m := newTestModel("match\nline1\nline2\nmatch\n")
	m.viewHeight = 2
	m.viewWidth = 40
	m.recomputeGutterWidth()

	updated, _ := m.Update(messages.FindReplaceQueryChangedMsg{Query: "match"})
	m = updated.(Model)
	updated, _ = m.Update(messages.FindReplaceNavigateMsg{Forward: true})
	m = updated.(Model)

	if m.cursor.line != 3 {
		t.Fatalf("cursor line = %d, want 3", m.cursor.line)
	}
	if m.viewportTop < 2 {
		t.Fatalf("viewportTop = %d, want at least 2", m.viewportTop)
	}
	if got := m.selectedText(); got != "match" {
		t.Fatalf("selectedText = %q, want %q", got, "match")
	}
}

func TestFindReplaceReplaceCurrent(t *testing.T) {
	m := newTestModel("foo Foo food foo\n")
	m.bufferID = 7

	updated, _ := m.Update(messages.FindReplaceQueryChangedMsg{Query: "foo", WholeWord: true})
	m = updated.(Model)
	updated, cmd := m.Update(messages.FindReplaceReplaceCurrentMsg{
		Query:       "foo",
		Replacement: "bar",
		WholeWord:   true,
	})
	m = updated.(Model)

	if m.buf.String() != "bar Foo food foo\n" {
		t.Fatalf("buffer = %q", m.buf.String())
	}
	if got := m.selectedText(); got != "Foo" {
		t.Fatalf("selectedText = %q, want %q", got, "Foo")
	}
	if cmd == nil {
		t.Fatal("expected BufferModifiedMsg command")
	}
	msg := cmd()
	bm, ok := msg.(messages.BufferModifiedMsg)
	if !ok {
		t.Fatalf("expected BufferModifiedMsg, got %T", msg)
	}
	if bm.BufferID != 7 || !bm.Modified {
		t.Fatalf("BufferModifiedMsg = %+v, want buffer 7 modified", bm)
	}
}

func TestFindReplaceReplaceAll(t *testing.T) {
	m := newTestModel("foo Foo food foo\n")
	m.bufferID = 8

	updated, _ := m.Update(messages.FindReplaceQueryChangedMsg{Query: "foo", WholeWord: true})
	m = updated.(Model)
	updated, cmd := m.Update(messages.FindReplaceReplaceAllMsg{
		Query:       "foo",
		Replacement: "bar",
		WholeWord:   true,
	})
	m = updated.(Model)

	if m.buf.String() != "bar bar food bar\n" {
		t.Fatalf("buffer = %q", m.buf.String())
	}
	_, total := m.FindStatus()
	if total != 0 {
		t.Fatalf("matches after replace all = %d, want 0", total)
	}
	if cmd == nil {
		t.Fatal("expected BufferModifiedMsg command")
	}
}

func TestWrapMode_SetOnMarkdownLoad(t *testing.T) {
	m := newTestModel("")
	if m.wrapMode {
		t.Fatal("wrapMode should be false before any file load")
	}

	// Simulate a markdown file load.
	mdMsg := fileLoadedMsg{bufferID: 0, path: "notes.md", content: "hello\n"}
	model, _ := m.Update(mdMsg)
	m = model.(Model)
	if !m.wrapMode {
		t.Fatal("wrapMode should be true after loading .md file")
	}

	// Simulate a Go file load.
	goMsg := fileLoadedMsg{bufferID: 0, path: "main.go", content: "package main\n"}
	model, _ = m.Update(goMsg)
	m = model.(Model)
	if m.wrapMode {
		t.Fatal("wrapMode should be false after loading .go file")
	}

	// Simulate a .markdown extension.
	mdMsg2 := fileLoadedMsg{bufferID: 0, path: "README.markdown", content: "# hi\n"}
	model, _ = m.Update(mdMsg2)
	m = model.(Model)
	if !m.wrapMode {
		t.Fatal("wrapMode should be true after loading .markdown file")
	}
}

func TestTypingRequestsLSPCompletionForOpenBuffer(t *testing.T) {
	m := newTestModelWithPath("pri", "main.go", 7)
	m.cursor.col = 3

	updated, cmd := m.Update(tea.KeyPressMsg{Code: 'n', Text: "n"})
	m = updated.(Model)
	if m.buf.String() != "prin" {
		t.Fatalf("buffer = %q, want %q", m.buf.String(), "prin")
	}
	if cmd == nil {
		t.Fatal("expected modified and completion commands")
	}
	msg := cmd()
	batch, ok := msg.(tea.BatchMsg)
	if !ok {
		t.Fatalf("expected tea.BatchMsg, got %T", msg)
	}

	var request messages.CompletionRequestMsg
	var found bool
	for _, inner := range batch {
		if msg, ok := inner().(messages.CompletionRequestMsg); ok {
			request = msg
			found = true
		}
	}
	if !found {
		t.Fatal("expected CompletionRequestMsg in batch")
	}
	if request.BufferID != 7 || request.Generation != 1 || request.Path != "main.go" || request.Line != 0 || request.Col != 4 {
		t.Fatalf("completion request = %+v", request)
	}
}

func TestCompletionTabReplacesCurrentWord(t *testing.T) {
	m := newTestModelWithPath("fmt.Pr", "main.go", 7)
	m.cursor.col = len("fmt.Pr")
	updated, _ := m.Update(messages.CompletionResultMsg{
		BufferID: 7,
		Path:     "main.go",
		Line:     0,
		Col:      len("fmt.Pr"),
		Items: []messages.CompletionItem{{
			Label:      "Println",
			InsertText: "Println",
		}},
	})
	m = updated.(Model)
	if !m.completion.visible {
		t.Fatal("expected completion menu to be visible")
	}

	updated, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	m = updated.(Model)
	if got := m.buf.String(); got != "fmt.Println" {
		t.Fatalf("buffer = %q, want %q", got, "fmt.Println")
	}
	if m.cursor.col != len("fmt.Println") {
		t.Fatalf("cursor col = %d, want %d", m.cursor.col, len("fmt.Println"))
	}
	if m.completion.visible {
		t.Fatal("expected completion menu to close after Tab")
	}
	if cmd == nil {
		t.Fatal("expected completion acceptance to emit BufferModifiedMsg")
	}
}

func TestCompletionArrowKeysChooseTabAcceptance(t *testing.T) {
	m := newTestModelWithPath("Pr", "main.go", 7)
	m.cursor.col = len("Pr")
	updated, _ := m.Update(messages.CompletionResultMsg{
		BufferID: 7,
		Path:     "main.go",
		Line:     0,
		Col:      len("Pr"),
		Items: []messages.CompletionItem{
			{Label: "Print", InsertText: "Print"},
			{Label: "Println", InsertText: "Println"},
		},
	})
	m = updated.(Model)
	updated, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	m = updated.(Model)
	updated, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	m = updated.(Model)
	if got := m.buf.String(); got != "Println" {
		t.Fatalf("buffer = %q, want selected completion %q", got, "Println")
	}
}

func TestCompletionTextEditUsesUTF16Columns(t *testing.T) {
	const content = "let café = pri"
	m := newTestModelWithPath(content, "main.go", 7)
	m.cursor.col = len(content)
	updated, _ := m.Update(messages.CompletionResultMsg{
		BufferID: 7,
		Path:     "main.go",
		Line:     0,
		Col:      len(content),
		Items: []messages.CompletionItem{{
			Label: "print",
			TextEdit: &messages.TextEdit{
				Line: 0, Col: 11, EndLine: 0, EndCol: 14, NewText: "print",
			},
		}},
	})
	m = updated.(Model)

	updated, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	m = updated.(Model)
	if got := m.buf.String(); got != "let café = print" {
		t.Fatalf("buffer = %q, want %q", got, "let café = print")
	}
}

func TestCompletionResultAtStaleCursorIsIgnored(t *testing.T) {
	m := newTestModelWithPath("print", "main.go", 7)
	m.cursor.col = len("print")
	updated, _ := m.Update(messages.CompletionResultMsg{
		BufferID: 7,
		Path:     "main.go",
		Line:     0,
		Col:      len("prin"),
		Items:    []messages.CompletionItem{{Label: "Println"}},
	})
	m = updated.(Model)
	if m.completion.visible {
		t.Fatal("stale completion result should not open the menu")
	}
}

func TestCompletionResultForStaleGenerationIsIgnored(t *testing.T) {
	m := newTestModelWithPath("print", "main.go", 7)
	m.cursor.col = len("print")
	m.buf.Insert(len("print"), "x")
	m.buf.Delete(len("print"), len("printx"))
	updated, _ := m.Update(messages.CompletionResultMsg{
		BufferID:   7,
		Generation: 0,
		Path:       "main.go",
		Line:       0,
		Col:        len("print"),
		Items:      []messages.CompletionItem{{Label: "Println"}},
	})
	m = updated.(Model)
	if m.completion.visible {
		t.Fatal("completion result from an older buffer generation should be ignored")
	}
}

func TestCompletionSnippetDoesNotInsertPlaceholderSyntax(t *testing.T) {
	m := newTestModelWithPath("Pri", "main.go", 7)
	m.cursor.col = len("Pri")
	updated, _ := m.Update(messages.CompletionResultMsg{
		BufferID: 7,
		Path:     "main.go",
		Line:     0,
		Col:      len("Pri"),
		Items: []messages.CompletionItem{{
			Label:            "Println",
			InsertText:       "Println(${1:value})$0",
			InsertTextFormat: 2,
		}},
	})
	m = updated.(Model)

	updated, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	m = updated.(Model)
	if got := m.buf.String(); got != "Println(value)" {
		t.Fatalf("buffer = %q, want %q", got, "Println(value)")
	}
	if m.cursor.col != len("Println(value)") {
		t.Fatalf("cursor col = %d, want %d", m.cursor.col, len("Println(value)"))
	}
}

func TestTabStillIndentsWithoutVisibleCompletion(t *testing.T) {
	m := newTestModel("x")
	m.cursor.col = 1
	updated, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	m = updated.(Model)
	if got := m.buf.String(); got != "x    " {
		t.Fatalf("buffer = %q, want ordinary Tab indentation", got)
	}
}

// ── Bottom padding (issue #46) ──────────────────────────────────────────────

// newPaddedTestModel builds a model with the given content, viewport and
// bottom-padding configured.
func newPaddedTestModel(content string, viewHeight, padding int) Model {
	m := New(nil, config.Config{Editor: config.EditorConfig{BottomPadding: padding}})
	m.buf = buffer.NewEditBuffer(content)
	m.viewHeight = viewHeight
	m.viewWidth = 40
	m.recomputeGutterWidth()
	return m
}

func TestBottomPadding_LastLineNotGluedToBottomEdge(t *testing.T) {
	// 20 lines in a 10-row viewport with 3 rows of padding. When the cursor is
	// on the last line, the viewport must scroll so the last line sits 3 rows
	// above the bottom edge: viewportTop = 19 - 10 + 3 + 1 = 13.
	m := newPaddedTestModel("line0\nline1\nline2\nline3\nline4\nline5\nline6\nline7\nline8\nline9\nline10\nline11\nline12\nline13\nline14\nline15\nline16\nline17\nline18\nline19\n", 10, 3)
	m.cursor = cursorPos{line: 19, col: 5}

	m.clampViewport()

	want := 19 - 10 + 3 + 1
	if m.viewportTop != want {
		t.Fatalf("viewportTop = %d, want %d", m.viewportTop, want)
	}
	// The last line must render `padding` rows above the bottom edge.
	if got := m.cursor.line - m.viewportTop; got != 10-1-3 {
		t.Fatalf("cursor screen row = %d, want %d", got, 10-1-3)
	}
}

func TestBottomPadding_CursorStaysAbovePaddingWhileScrollingDown(t *testing.T) {
	// Moving the cursor down through a long file keeps it `padding` rows above
	// the bottom edge once the padding kicks in, then relaxes only at the top.
	m := newPaddedTestModel("line0\nline1\nline2\nline3\nline4\nline5\nline6\nline7\nline8\nline9\nline10\nline11\nline12\nline13\nline14\nline15\nline16\nline17\nline18\nline19\n", 10, 3)
	m.cursor = cursorPos{line: 12, col: 5}
	m.clampViewport()
	// 12 >= 0+10-3 → viewportTop = 12 - 10 + 3 + 1 = 6; cursor at row 6.
	if m.viewportTop != 6 {
		t.Fatalf("viewportTop = %d, want 6", m.viewportTop)
	}
	if got := m.cursor.line - m.viewportTop; got != 10-1-3 {
		t.Fatalf("cursor screen row = %d, want %d", got, 10-1-3)
	}

	// Cursor near the top: the viewport follows up only when the cursor
	// leaves the viewport; there is no top-side padding.
	m.cursor = cursorPos{line: 2, col: 5}
	m.clampViewport()
	if m.viewportTop != 2 {
		t.Fatalf("viewportTop = %d, want 2 (cursor pinned to top row, no top padding)", m.viewportTop)
	}
	if got := m.cursor.line - m.viewportTop; got != 0 {
		t.Fatalf("cursor screen row = %d, want 0", got)
	}

	m.cursor = cursorPos{line: 0, col: 5}
	m.clampViewport()
	if m.viewportTop != 0 {
		t.Fatalf("viewportTop = %d, want 0 at top of file", m.viewportTop)
	}
}

func TestBottomPadding_FileShorterThanViewportStaysAtTop(t *testing.T) {
	// A short file leaves the content at the top with blank space below; the
	// viewport must not scroll.
	m := newPaddedTestModel("a\nb\nc\n", 10, 3)
	m.cursor = cursorPos{line: 2, col: 1}
	m.clampViewport()
	if m.viewportTop != 0 {
		t.Fatalf("viewportTop = %d, want 0 for short file", m.viewportTop)
	}
}

func TestBottomPadding_ZeroDisablesPadding(t *testing.T) {
	// padding=0 must preserve the original behavior: last line at the bottom edge.
	m := newPaddedTestModel("line0\nline1\nline2\nline3\nline4\nline5\nline6\nline7\nline8\nline9\n", 5, 0)
	m.cursor = cursorPos{line: 9, col: 5}
	m.clampViewport()
	if m.viewportTop != 9-5+1 {
		t.Fatalf("viewportTop = %d, want %d", m.viewportTop, 9-5+1)
	}
}

func TestBottomPadding_ScrollingWheelToBottomRevealsPadding(t *testing.T) {
	// Wheel-down at the bottom of a long file keeps the cursor on the last
	// line; clampViewport must then reveal the reserved padding.
	m := newPaddedTestModel("line0\nline1\nline2\nline3\nline4\nline5\nline6\nline7\nline8\nline9\nline10\nline11\nline12\nline13\nline14\nline15\nline16\nline17\nline18\nline19\n", 10, 3)
	m.cursor = cursorPos{line: 0, col: 5}
	for i := 0; i < 40; i++ {
		m.moveCursorDown(1)
		m.clampViewport()
	}
	if m.cursor.line != 19 {
		t.Fatalf("cursor line = %d, want 19", m.cursor.line)
	}
	if want := 19 - 10 + 3 + 1; m.viewportTop != want {
		t.Fatalf("viewportTop = %d, want %d", m.viewportTop, want)
	}
}

// ── Selection drag past the viewport edges (issue #58) ──────────────────────

// newDragTestModel builds a tall buffer in a short viewport so drags can reach
// both viewport edges.
func newDragTestModel(viewHeight, padding int) Model {
	var sb strings.Builder
	for i := 0; i < 200; i++ {
		fmt.Fprintf(&sb, "line%d\n", i)
	}
	m := New(nil, config.Config{Editor: config.EditorConfig{BottomPadding: padding}})
	m.buf = buffer.NewEditBuffer(sb.String())
	m.focused = true
	m.viewHeight = viewHeight
	m.viewWidth = 40
	m.recomputeGutterWidth()
	return m
}

// dragTo presses at pressY and drags to y, returning the resulting model and
// the command produced by the motion event.
func dragTo(t *testing.T, m Model, pressY, y int) (Model, tea.Cmd) {
	t.Helper()
	updated, _ := m.Update(tea.MouseClickMsg{Button: tea.MouseLeft, X: m.gutterWidth + 2, Y: pressY})
	m = updated.(Model)
	updated, cmd := m.Update(tea.MouseMotionMsg{Button: tea.MouseLeft, X: m.gutterWidth + 2, Y: y})
	return updated.(Model), cmd
}

// runTicks feeds n auto-scroll ticks and reports how many kept the loop alive.
func runTicks(m Model, n int) (Model, int) {
	alive := 0
	for i := 0; i < n; i++ {
		updated, cmd := m.Update(dragScrollTickMsg{})
		m = updated.(Model)
		if cmd == nil {
			break
		}
		alive++
	}
	return m, alive
}

func TestMouseDrag_BottomEdgeRowScrollsWithoutNewMotionEvents(t *testing.T) {
	m := newDragTestModel(10, 3)

	// The pointer only has to reach the last visible row — no motion past the
	// edge (or over the status bar) is required to start scrolling.
	m, cmd := dragTo(t, m, 0, 9)
	if cmd == nil {
		t.Fatal("expected auto-scroll to start on the bottom visible row")
	}
	if m.viewportTop != 0 {
		t.Fatalf("viewportTop = %d, want 0 before the first tick", m.viewportTop)
	}

	// The loop keeps moving the viewport with no further motion events.
	for i := 1; i <= 5; i++ {
		updated, cmd := m.Update(dragScrollTickMsg{})
		m = updated.(Model)
		if cmd == nil {
			t.Fatalf("tick %d: expected the loop to keep running without new motion events", i)
		}
		if m.viewportTop != i {
			t.Fatalf("tick %d: viewportTop = %d, want %d", i, m.viewportTop, i)
		}
		if want := (cursorPos{line: 9 + i, col: 2}); m.cursor != want {
			t.Fatalf("tick %d: cursor = %v, want %v", i, m.cursor, want)
		}
	}

	start, end, active := m.selectionRange()
	if !active || start != (cursorPos{line: 0, col: 2}) || end != (cursorPos{line: 14, col: 2}) {
		t.Fatalf("selection = %v..%v active=%v, want {0,2}..{14,2}", start, end, active)
	}

	updated, _ := m.Update(tea.MouseReleaseMsg{Button: tea.MouseLeft, X: m.gutterWidth + 2, Y: 9})
	m = updated.(Model)
	if m.dragScrolling || m.mouseDragging {
		t.Fatal("expected the auto-scroll loop to stop on release")
	}
	if _, _, active := m.selectionRange(); !active {
		t.Fatal("expected the selection to survive the release")
	}
}

func TestMouseDrag_TopEdgeRowScrollsWithoutNewMotionEvents(t *testing.T) {
	m := newDragTestModel(10, 3)
	m.viewportTop = 100
	m.cursor = cursorPos{line: 105, col: 0}

	// Row 0 is the first visible text row; the pointer never leaves the editor.
	m, cmd := dragTo(t, m, 5, 0)
	if cmd == nil {
		t.Fatal("expected auto-scroll to start on the top visible row")
	}
	if want := (cursorPos{line: 100, col: 2}); m.cursor != want {
		t.Fatalf("cursor = %v, want %v (clamped to the top visible row)", m.cursor, want)
	}

	for i := 1; i <= 3; i++ {
		updated, cmd := m.Update(dragScrollTickMsg{})
		m = updated.(Model)
		if cmd == nil {
			t.Fatalf("tick %d: expected the loop to keep running without new motion events", i)
		}
		if m.viewportTop != 100-i {
			t.Fatalf("tick %d: viewportTop = %d, want %d", i, m.viewportTop, 100-i)
		}
		if want := (cursorPos{line: 100 - i, col: 2}); m.cursor != want {
			t.Fatalf("tick %d: cursor = %v, want %v", i, m.cursor, want)
		}
	}
}

func TestMouseDrag_EdgeDistanceAccelerates(t *testing.T) {
	m := newDragTestModel(10, 3)

	m, cmd := dragTo(t, m, 0, 30) // far past the bottom row
	if cmd == nil {
		t.Fatal("expected auto-scroll to start below the viewport")
	}
	before := m.viewportTop
	updated, _ := m.Update(dragScrollTickMsg{})
	m = updated.(Model)
	if step := m.viewportTop - before; step < 2 {
		t.Fatalf("one tick far below the edge moved %d lines, want >= 2", step)
	}
}

func TestMouseDrag_StopsAtBufferBoundaries(t *testing.T) {
	m := newDragTestModel(10, 3)
	m, _ = dragTo(t, m, 0, 40)

	m, _ = runTicks(m, 500)
	if m.dragScrolling {
		t.Fatal("expected the auto-scroll loop to stop at the end of the buffer")
	}
	lastLine := m.buf.LineCount() - 1
	if m.cursor.line != lastLine {
		t.Fatalf("cursor line = %d, want %d", m.cursor.line, lastLine)
	}
	if maxTop := m.buf.LineCount() - m.viewHeight; m.viewportTop > maxTop {
		t.Fatalf("viewportTop = %d, want <= %d", m.viewportTop, maxTop)
	}
	start, end, active := m.selectionRange()
	if !active || start.line != 0 || end.line != lastLine {
		t.Fatalf("selection = %v..%v active=%v, want line 0..%d", start, end, active, lastLine)
	}

	// Upward from the bottom of the buffer stops at line 0.
	m.viewportTop = 3
	m.cursor = cursorPos{line: 5, col: 0}
	m, _ = dragTo(t, m, 5, -4)
	m, _ = runTicks(m, 500)
	if m.dragScrolling {
		t.Fatal("expected the upward loop to stop at the top of the buffer")
	}
	if m.viewportTop != 0 || m.cursor.line != 0 {
		t.Fatalf("viewportTop=%d cursor line=%d, want 0/0", m.viewportTop, m.cursor.line)
	}
}

func TestMouseDrag_DoesNotScrollAtBufferEndOnFirstPress(t *testing.T) {
	// A short file leaves no room to scroll; reaching the last row must not arm
	// a loop that cannot advance.
	m := New(nil, config.Config{Editor: config.EditorConfig{BottomPadding: 3}})
	m.buf = buffer.NewEditBuffer("a\nb\nc\n")
	m.focused = true
	m.viewHeight = 10
	m.viewWidth = 40
	m.recomputeGutterWidth()

	m, cmd := dragTo(t, m, 0, 9)
	if cmd != nil || m.dragScrolling {
		t.Fatal("a drag at the end of a short file must not start an auto-scroll loop")
	}
}

func TestMouseDrag_DoesNotApplyBottomPaddingWhileDragging(t *testing.T) {
	// Bottom padding scrolls the viewport when the cursor lands near the last
	// visible row. During a drag that would move the row under the pointer, so
	// padding is suspended until the drag ends.
	m := newDragTestModel(10, 3)

	updated, _ := m.Update(tea.MouseClickMsg{Button: tea.MouseLeft, X: m.gutterWidth + 2, Y: 0})
	m = updated.(Model)
	for i := 0; i < 3; i++ {
		updated, _ = m.Update(tea.MouseMotionMsg{Button: tea.MouseLeft, X: m.gutterWidth + 2, Y: 7})
		m = updated.(Model)
	}
	if m.viewportTop != 0 {
		t.Fatalf("viewportTop = %d, want 0: padding must not scroll an in-viewport drag", m.viewportTop)
	}
	if want := (cursorPos{line: 7, col: 2}); m.cursor != want {
		t.Fatalf("cursor = %v, want %v", m.cursor, want)
	}

	// After the release, padding applies again and the cursor stays visible.
	updated, _ = m.Update(tea.MouseReleaseMsg{Button: tea.MouseLeft, X: m.gutterWidth + 2, Y: 7})
	m = updated.(Model)
	if want := 7 - 10 + 3 + 1; m.viewportTop != want {
		t.Fatalf("viewportTop after release = %d, want %d", m.viewportTop, want)
	}
}

func TestMouseDrag_InViewportDoesNotStartScrollLoop(t *testing.T) {
	m := newDragTestModel(10, 3)

	m, cmd := dragTo(t, m, 1, 4)
	if cmd != nil || m.dragScrolling {
		t.Fatal("an in-viewport drag must not schedule an auto-scroll tick")
	}
	if m.viewportTop != 0 {
		t.Fatalf("viewportTop = %d, want 0", m.viewportTop)
	}
	if want := (cursorPos{line: 4, col: 2}); m.cursor != want {
		t.Fatalf("cursor = %v, want %v", m.cursor, want)
	}
}

func TestMouseDrag_LeavingEdgeStopsAutoScroll(t *testing.T) {
	m := newDragTestModel(10, 3)

	m, _ = dragTo(t, m, 0, 9)
	m, _ = runTicks(m, 2)
	if !m.dragScrolling {
		t.Fatal("expected the loop to still be running at the edge")
	}

	// Moving back inside the text area must stop the loop on its next tick.
	updated, _ := m.Update(tea.MouseMotionMsg{Button: tea.MouseLeft, X: m.gutterWidth + 2, Y: 3})
	m = updated.(Model)
	top := m.viewportTop
	updated, cmd := m.Update(dragScrollTickMsg{})
	m = updated.(Model)
	if cmd != nil || m.dragScrolling {
		t.Fatal("expected the loop to stop after the pointer left the edge")
	}
	if m.viewportTop != top {
		t.Fatalf("viewportTop = %d, want %d", m.viewportTop, top)
	}
}

// ── Watcher reloads (issue #83) ─────────────────────────────────────────────

// TestFileLoadedMsg_ReloadIdenticalContentIsNoop verifies that a reload whose
// content matches the buffer does not touch the cursor, viewport or buffer.
// This is what happens when the file watcher echoes the editor's own save.
func TestFileLoadedMsg_ReloadIdenticalContentIsNoop(t *testing.T) {
	m := newTestModel("one\ntwo\nthree\nfour\n")
	m.path = "main.go"
	m.bufferID = 1
	m.pendingBufferID = 1
	m.viewHeight = 2
	m.cursor = cursorPos{line: 2, col: 2}
	m.viewportTop, m.viewportLeft = 1, 3

	prevBuf := m.buf
	updated, cmd := m.Update(fileLoadedMsg{
		bufferID: 1, path: "main.go", content: "one\ntwo\nthree\nfour\n", preserveCursor: true,
	})
	m = updated.(Model)

	if cmd != nil {
		t.Fatalf("expected no command for identical reload, got %v", cmd)
	}
	if m.buf != prevBuf {
		t.Fatal("expected identical reload to keep the existing buffer (undo history)")
	}
	if want := (cursorPos{line: 2, col: 2}); m.cursor != want {
		t.Fatalf("cursor = %v, want %v", m.cursor, want)
	}
	if m.viewportTop != 1 || m.viewportLeft != 3 {
		t.Fatalf("viewport = (%d,%d), want (1,3)", m.viewportTop, m.viewportLeft)
	}
}

// TestFileLoadedMsg_ReloadPreservesCursor verifies that an external change
// reload keeps the caret in place instead of jumping to the top.
func TestFileLoadedMsg_ReloadPreservesCursor(t *testing.T) {
	long := strings.Repeat("a", 40) + "\n" + strings.Repeat("b", 40) + "\n" + strings.Repeat("c", 40) + "\n"
	changed := strings.Repeat("d", 40) + "\n" + strings.Repeat("e", 40) + "\n" + strings.Repeat("f", 40) + "\n"
	m := newTestModel(long)
	m.path = "main.go"
	m.bufferID = 1
	m.pendingBufferID = 1
	m.viewWidth = 40
	m.viewHeight = 2
	m.recomputeGutterWidth()
	m.cursor = cursorPos{line: 1, col: 20}
	m.viewportTop, m.viewportLeft = 1, 4

	updated, _ := m.Update(fileLoadedMsg{
		bufferID: 1, path: "main.go", content: changed, preserveCursor: true,
	})
	m = updated.(Model)

	if want := (cursorPos{line: 1, col: 20}); m.cursor != want {
		t.Fatalf("cursor = %v, want %v", m.cursor, want)
	}
	if m.viewportTop != 1 || m.viewportLeft != 4 {
		t.Fatalf("viewport = (%d,%d), want (1,4)", m.viewportTop, m.viewportLeft)
	}
	if got := m.Content(); got != changed {
		t.Fatalf("content = %q, want reloaded content", got)
	}
}

// TestFileLoadedMsg_ReloadClampsCursorWhenFileShrinks verifies the restored
// cursor stays within the newly loaded buffer.
func TestFileLoadedMsg_ReloadClampsCursorWhenFileShrinks(t *testing.T) {
	m := newTestModel("one\ntwo\nthree\nfour\n")
	m.path = "main.go"
	m.bufferID = 1
	m.pendingBufferID = 1
	m.viewHeight = 2
	m.cursor = cursorPos{line: 3, col: 4}
	m.viewportTop = 2

	updated, _ := m.Update(fileLoadedMsg{
		bufferID: 1, path: "main.go", content: "short\n", preserveCursor: true,
	})
	m = updated.(Model)

	if want := (cursorPos{line: 0, col: 4}); m.cursor != want {
		t.Fatalf("cursor = %v, want %v", m.cursor, want)
	}
	if m.viewportTop != 0 {
		t.Fatalf("viewportTop = %d, want 0", m.viewportTop)
	}
}

// TestFileLoadedMsg_OpenResetsCursor verifies that opening a different file
// still starts at the top; only reloads preserve the caret.
func TestFileLoadedMsg_OpenResetsCursor(t *testing.T) {
	m := newTestModel("one\ntwo\nthree\nfour\n")
	m.path = "first.go"
	m.bufferID = 1
	m.pendingBufferID = 2
	m.viewHeight = 2
	m.cursor = cursorPos{line: 3, col: 4}
	m.viewportTop, m.viewportLeft = 2, 1

	updated, _ := m.Update(fileLoadedMsg{
		bufferID: 2, path: "second.go", content: "alpha\nbeta\n",
	})
	m = updated.(Model)

	if want := (cursorPos{}); m.cursor != want {
		t.Fatalf("cursor = %v, want zero after opening a new file", m.cursor)
	}
	if m.viewportTop != 0 || m.viewportLeft != 0 {
		t.Fatalf("viewport = (%d,%d), want (0,0)", m.viewportTop, m.viewportLeft)
	}
}

// ── Markdown list continuation ───────────────────────────────────────────────

func newListTestModel(content, path string) Model {
	cfg := config.Config{}
	cfg.Editor.AutoIndent = true
	m := New(nil, cfg)
	m.buf = buffer.NewEditBuffer(content)
	m.path = path
	m.focused = true
	return m
}

// pressEnterAt places the cursor at (line, col) and sends one Enter key.
func pressEnterAt(t *testing.T, m Model, line, col int) Model {
	t.Helper()
	m.cursor = cursorPos{line: line, col: col}
	m2, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	return m2.(Model)
}

func TestEnterContinuesMarkdownLists(t *testing.T) {
	tests := []struct {
		name     string
		content  string
		col      int // cursor column on line 0; -1 means end of line
		want     string
		wantLine int
		wantCol  int
	}{
		{"dash bullet", "- item", -1, "- item\n- ", 1, 2},
		{"star bullet", "* item", -1, "* item\n* ", 1, 2},
		{"plus bullet", "+ item", -1, "+ item\n+ ", 1, 2},
		{"task unchecked", "- [ ] todo", -1, "- [ ] todo\n- [ ] ", 1, 6},
		{"task checked continues unchecked", "- [x] done", -1, "- [x] done\n- [ ] ", 1, 6},
		{"ordered dot", "1. one", -1, "1. one\n2. ", 1, 3},
		{"ordered paren", "1) one", -1, "1) one\n2) ", 1, 3},
		{"ordered grows a digit", "9. nine", -1, "9. nine\n10. ", 1, 4},
		{"ordered keeps zero padding", "07. seven", -1, "07. seven\n08. ", 1, 4},
		{"indented bullet", "    - nested", -1, "    - nested\n    - ", 1, 6},
		{"indented ordered", "   3. three", -1, "   3. three\n   4. ", 1, 6},
		{"tab after marker", "-\titem", -1, "-\titem\n-\t", 1, 2},
		{"blockquote", "> quote", -1, "> quote\n> ", 1, 2},
		{"nested blockquote", "> > deep", -1, "> > deep\n> > ", 1, 4},
		{"list inside quote", "> - item", -1, "> - item\n> - ", 1, 4},
		{"tab after quote", ">\tquote", -1, ">\tquote\n>\t", 1, 2},
		{"tabs after nested quote", ">\t>\tdeep", -1, ">\t>\tdeep\n>\t>\t", 1, 4},
		{"empty bullet ends list", "- ", -1, "", 0, 0},
		{"empty task ends list", "- [ ] ", -1, "", 0, 0},
		{"empty ordered ends list", "2. ", -1, "", 0, 0},
		{"empty indented bullet ends list", "  - ", -1, "", 0, 0},
		{"bare quote ends quote", ">", -1, "", 0, 0},
		{"empty quote ends quote", "> ", -1, "", 0, 0},
		{"empty nested quote ends quote", "> > ", -1, "", 0, 0},
		{"split mid item", "- foobar", 5, "- foo\n- bar", 1, 2},
		{"split mid ordered", "4. ab", 4, "4. a\n5. b", 1, 3},
		{"cursor inside marker falls back", "- item", 1, "-\n item", 1, 0},
		{"cursor at line start falls back", "- item", 0, "\n- item", 1, 0},
		{"plain prose", "just text", -1, "just text\n", 1, 0},
		{"thematic break is not a list", "* * *", -1, "* * *\n", 1, 0},
		{"dash without space is not a list", "-item", -1, "-item\n", 1, 0},
		{"decimal number is not a list", "1.5 items", -1, "1.5 items\n", 1, 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			m := newListTestModel(tc.content, "notes.md")
			col := tc.col
			if col < 0 {
				col = len(tc.content)
			}
			m = pressEnterAt(t, m, 0, col)
			if got := m.buf.String(); got != tc.want {
				t.Fatalf("buffer = %q, want %q", got, tc.want)
			}
			if m.cursor.line != tc.wantLine || m.cursor.col != tc.wantCol {
				t.Fatalf("cursor = %d:%d, want %d:%d", m.cursor.line, m.cursor.col, tc.wantLine, tc.wantCol)
			}
		})
	}
}

func TestEnterListContinuationFileTypes(t *testing.T) {
	for _, path := range []string{"a.md", "a.markdown", "a.mdx", "a.txt", "A.MD"} {
		m := newListTestModel("- item", path)
		m = pressEnterAt(t, m, 0, 6)
		if got := m.buf.String(); got != "- item\n- " {
			t.Fatalf("%s: buffer = %q, want list continuation", path, got)
		}
	}
}

func TestEnterInCodeFileKeepsAutoIndent(t *testing.T) {
	content := "\t// - item\n\t> x"
	m := newListTestModel(content, "main.go")
	m = pressEnterAt(t, m, 0, len("\t// - item"))
	if got, want := m.buf.String(), "\t// - item\n\t\n\t> x"; got != want {
		t.Fatalf("buffer = %q, want %q", got, want)
	}
	if m.cursor.line != 1 || m.cursor.col != 1 {
		t.Fatalf("cursor = %d:%d, want 1:1", m.cursor.line, m.cursor.col)
	}

	m = newListTestModel("- item", "main.go")
	m = pressEnterAt(t, m, 0, 6)
	if got, want := m.buf.String(), "- item\n"; got != want {
		t.Fatalf("go file got list continuation: %q", got)
	}
}

func TestEnterListContinuationOffWithoutAutoIndent(t *testing.T) {
	m := newListTestModel("- item", "notes.md")
	m.cfg.Editor.AutoIndent = false
	m = pressEnterAt(t, m, 0, 6)
	if got, want := m.buf.String(), "- item\n"; got != want {
		t.Fatalf("buffer = %q, want %q", got, want)
	}
}

func TestEnterListContinuationIsOneUndoStep(t *testing.T) {
	cases := []struct {
		name    string
		content string
		col     int
	}{
		{"continue", "- a\n- item", len("- item")},
		{"split", "- a\n- item", len("- it")},
		{"exit", "- a\n- ", len("- ")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := newListTestModel(tc.content, "notes.md")
			m = pressEnterAt(t, m, 1, tc.col)
			if m.buf.String() == tc.content {
				t.Fatal("precondition: Enter did not change the buffer")
			}
			m2, _ := m.Update(tea.KeyPressMsg{Code: 'z', Mod: tea.ModCtrl})
			if got := m2.(Model).buf.String(); got != tc.content {
				t.Fatalf("after one undo buffer = %q, want %q", got, tc.content)
			}
		})
	}
}

func TestEnterListContinuationCRLF(t *testing.T) {
	// End-of-line cursor may sit before or after the \r; both continue the
	// list with a CRLF break so the file keeps one line ending style.
	for _, col := range []int{len("- item"), len("- item\r")} {
		m := newListTestModel("- item\r\nnext\r\n", "notes.md")
		m = pressEnterAt(t, m, 0, col)
		if got, want := m.buf.String(), "- item\r\n- \r\nnext\r\n"; got != want {
			t.Fatalf("col %d: buffer = %q, want %q", col, got, want)
		}
		if m.cursor.line != 1 || m.cursor.col != 2 {
			t.Fatalf("col %d: cursor = %d:%d, want 1:2", col, m.cursor.line, m.cursor.col)
		}
	}

	m := newListTestModel("- foobar\r\n", "notes.md")
	m = pressEnterAt(t, m, 0, len("- foo"))
	if got, want := m.buf.String(), "- foo\r\n- bar\r\n"; got != want {
		t.Fatalf("split: buffer = %q, want %q", got, want)
	}

	m = newListTestModel("- \r\n", "notes.md")
	m = pressEnterAt(t, m, 0, len("- \r"))
	if got, want := m.buf.String(), "\r\n"; got != want {
		t.Fatalf("exit: buffer = %q, want %q", got, want)
	}
	if m.cursor.col != 0 {
		t.Fatalf("exit: cursor col = %d, want 0", m.cursor.col)
	}
}

func TestEnterInsideMarkdownFenceDoesNotContinueList(t *testing.T) {
	content := "```yaml\n- key\n```\n- item"
	m := newListTestModel(content, "notes.md")
	m = pressEnterAt(t, m, 1, len("- key"))
	if got, want := m.buf.String(), "```yaml\n- key\n\n```\n- item"; got != want {
		t.Fatalf("inside fence: buffer = %q, want %q", got, want)
	}

	m = newListTestModel(content, "notes.md")
	m = pressEnterAt(t, m, 3, len("- item"))
	if got, want := m.buf.String(), content+"\n- "; got != want {
		t.Fatalf("after fence: buffer = %q, want %q", got, want)
	}
}

func TestEnterMarkdownFenceMatchesOpenerLength(t *testing.T) {
	tests := []struct {
		name    string
		content string
		line    int
		want    string
	}{
		{
			"short fence inside long fence stays inside",
			"````md\n```\n- item\n```\n````",
			2,
			"````md\n```\n- item\n\n```\n````",
		},
		{
			"long fence closes after inner example",
			"````md\n```\n- a\n```\n````\n- item",
			5,
			"````md\n```\n- a\n```\n````\n- item\n- ",
		},
		{
			"fence with info string does not close",
			"```\n```go\n- item\n```",
			2,
			"```\n```go\n- item\n\n```",
		},
		{
			"other fence char does not close",
			"~~~\n```\n- item\n~~~",
			2,
			"~~~\n```\n- item\n\n~~~",
		},
		{
			"longer closing fence closes",
			"```\nx\n`````\n- item",
			3,
			"```\nx\n`````\n- item\n- ",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			m := newListTestModel(tc.content, "notes.md")
			m = pressEnterAt(t, m, tc.line, len(m.lineContent(tc.line)))
			if got := m.buf.String(); got != tc.want {
				t.Fatalf("buffer = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestEnterWithSelectionContinuesList(t *testing.T) {
	m := newListTestModel("- foo bar", "notes.md")
	m.selectionAnchor = &cursorPos{line: 0, col: 5}
	m = pressEnterAt(t, m, 0, len("- foo bar"))
	if got, want := m.buf.String(), "- foo\n- "; got != want {
		t.Fatalf("buffer = %q, want %q", got, want)
	}
}

// ── Prose paste cleanup (issue #126) ─────────────────────────────────────────

// newPasteTestModel builds a focused editor on path with the clean-paste
// toggle set as given.
func newPasteTestModel(t *testing.T, path, content string, cleanPaste bool) Model {
	t.Helper()
	m := newThemedTestModel(t, content)
	m.path = path
	m.cfg.Editor.CleanPaste = cleanPaste
	m.focused = true
	return m
}

// prosePasteInput is a hard-wrapped, junk-laden paste as it arrives from a
// web page or PDF.
const prosePasteInput = "First\u00a0para\u200b\nwraps here  \n\n\n\nSecond para"

// prosePasteWant is prosePasteInput after cleanup.
const prosePasteWant = "First para wraps here\n\nSecond para"

// pastePaths are the three editor paste entry points the issue lists: the
// terminal bracketed paste, in-app Ctrl+V, and Cmd+V.
var pastePaths = []struct {
	name  string
	paste func(m Model, text string) Model
}{
	{"bracketed paste", func(m Model, text string) Model {
		out, _ := m.Update(tea.PasteMsg{Content: text})
		return out.(Model)
	}},
	{"ctrl+v", func(m Model, text string) Model {
		clipboard.Copy(text)
		out, _ := m.Update(tea.KeyPressMsg{Code: 'v', Mod: tea.ModCtrl})
		return out.(Model)
	}},
	{"cmd+v", func(m Model, text string) Model {
		clipboard.Copy(text)
		out, _ := m.Update(tea.KeyPressMsg{Code: 'v', Mod: tea.ModSuper})
		return out.(Model)
	}},
}

func TestProsePaste_AllPathsCleanMarkdown(t *testing.T) {
	for _, p := range pastePaths {
		t.Run(p.name, func(t *testing.T) {
			m := newPasteTestModel(t, "post.md", "", true)
			m = p.paste(m, prosePasteInput)
			if got := m.buf.String(); got != prosePasteWant {
				t.Fatalf("buffer = %q, want %q", got, prosePasteWant)
			}
			// Cursor math uses the cleaned text: 3 lines, not the raw 6.
			if m.cursor.line != 2 || m.cursor.col != len("Second para") {
				t.Fatalf("cursor = %+v, want {line:2 col:%d}", m.cursor, len("Second para"))
			}
			if m.preferredCol != m.cursor.col {
				t.Fatalf("preferredCol = %d, want %d", m.preferredCol, m.cursor.col)
			}
		})
	}
}

func TestProsePaste_AllPathsCleanTextFiles(t *testing.T) {
	for _, p := range pastePaths {
		t.Run(p.name, func(t *testing.T) {
			m := newPasteTestModel(t, "notes.txt", "", true)
			m = p.paste(m, "one\ntwo")
			if got := m.buf.String(); got != "one two" {
				t.Fatalf("buffer = %q, want %q", got, "one two")
			}
		})
	}
}

func TestProsePaste_CodeFilesStayRaw(t *testing.T) {
	for _, p := range pastePaths {
		t.Run(p.name, func(t *testing.T) {
			m := newPasteTestModel(t, "main.go", "", true)
			m = p.paste(m, "a\u00a0b\nc\r\nd")
			if got := m.buf.String(); got != "a\u00a0b\nc\nd" {
				t.Fatalf("buffer = %q, want raw paste %q", got, "a\u00a0b\nc\nd")
			}
		})
	}
}

func TestProsePaste_DisabledStaysRaw(t *testing.T) {
	for _, p := range pastePaths {
		t.Run(p.name, func(t *testing.T) {
			m := newPasteTestModel(t, "post.md", "", false)
			m = p.paste(m, prosePasteInput)
			if got := m.buf.String(); got != prosePasteInput {
				t.Fatalf("buffer = %q, want raw paste %q", got, prosePasteInput)
			}
		})
	}
}

func TestProsePaste_ReplacesSelectionAsOneUndoStep(t *testing.T) {
	for _, p := range pastePaths {
		t.Run(p.name, func(t *testing.T) {
			const original = "keep SELECTED keep"
			m := newPasteTestModel(t, "post.md", original, true)
			anchor := cursorPos{line: 0, col: 5}
			m.selectionAnchor = &anchor
			m.cursor = cursorPos{line: 0, col: 13}

			m = p.paste(m, "new\ntext")
			if got := m.buf.String(); got != "keep new text keep" {
				t.Fatalf("buffer = %q, want %q", got, "keep new text keep")
			}
			if m.selectionAnchor != nil {
				t.Fatal("expected selection cleared after paste")
			}

			m.buf.Undo()
			if got := m.buf.String(); got != original {
				t.Fatalf("after one undo buffer = %q, want %q", got, original)
			}
		})
	}
}

func TestProsePaste_CRLFFileKeepsCRLF(t *testing.T) {
	for _, p := range pastePaths {
		t.Run(p.name, func(t *testing.T) {
			m := newPasteTestModel(t, "post.md", "x\r\ny\r\n", true)
			m = p.paste(m, "a\nb\n\n\nc")
			want := "a b\r\n\r\ncx\r\ny\r\n"
			if got := m.buf.String(); got != want {
				t.Fatalf("buffer = %q, want %q", got, want)
			}
			if m.cursor.line != 2 || m.cursor.col != 1 {
				t.Fatalf("cursor = %+v, want {line:2 col:1}", m.cursor)
			}
		})
	}
}

func TestProsePaste_OnlyInvisibleCharsIsNoop(t *testing.T) {
	for _, p := range pastePaths {
		t.Run(p.name, func(t *testing.T) {
			m := newPasteTestModel(t, "post.md", "hello", true)
			anchor := cursorPos{line: 0, col: 0}
			m.selectionAnchor = &anchor
			m.cursor = cursorPos{line: 0, col: 5}
			m = p.paste(m, "\u200b\ufeff")
			if got := m.buf.String(); got != "hello" {
				t.Fatalf("buffer = %q, want unchanged %q", got, "hello")
			}
			if m.selectionAnchor == nil {
				t.Fatal("expected selection kept when nothing is pasted")
			}
		})
	}
}

func TestPasteClean_CleansProseEvenWhenToggleOff(t *testing.T) {
	m := newPasteTestModel(t, "post.md", "", false)
	m.bufferID = 7
	clipboard.Copy(prosePasteInput)
	m, cmd := m.PasteClean()
	if got := m.buf.String(); got != prosePasteWant {
		t.Fatalf("buffer = %q, want %q", got, prosePasteWant)
	}
	if cmd == nil {
		t.Fatal("expected a BufferModifiedMsg cmd")
	}
	m.buf.Undo()
	if got := m.buf.String(); got != "" {
		t.Fatalf("after one undo buffer = %q, want empty", got)
	}
}

func TestPasteClean_CodeFileStaysRaw(t *testing.T) {
	m := newPasteTestModel(t, "main.go", "", false)
	clipboard.Copy("a\nb")
	m, _ = m.PasteClean()
	if got := m.buf.String(); got != "a\nb" {
		t.Fatalf("buffer = %q, want raw %q", got, "a\nb")
	}
}

func TestPasteRaw_SkipsCleanupWhenToggleOn(t *testing.T) {
	m := newPasteTestModel(t, "post.md", "", true)
	clipboard.Copy("a\r\nb")
	m, _ = m.PasteRaw()
	if got := m.buf.String(); got != "a\nb" {
		t.Fatalf("buffer = %q, want raw %q", got, "a\nb")
	}
	if m.cursor.line != 1 || m.cursor.col != 1 {
		t.Fatalf("cursor = %+v, want {line:1 col:1}", m.cursor)
	}
}

func TestProsePaste_InsideFencedCodeStaysRaw(t *testing.T) {
	for _, p := range pastePaths {
		t.Run(p.name, func(t *testing.T) {
			m := newPasteTestModel(t, "README.md", "intro\n```go\n\n```\n", true)
			m.cursor = cursorPos{line: 2, col: 0}
			m = p.paste(m, "package main\nfunc main() {}")
			want := "intro\n```go\npackage main\nfunc main() {}\n```\n"
			if got := m.buf.String(); got != want {
				t.Fatalf("buffer = %q, want %q", got, want)
			}
		})
	}
}

func TestProsePaste_AfterClosedFenceCleans(t *testing.T) {
	m := newPasteTestModel(t, "README.md", "```\ncode\n```\n", true)
	m.cursor = cursorPos{line: 3, col: 0}
	out, _ := m.Update(tea.PasteMsg{Content: "a\nb"})
	m = out.(Model)
	if got := m.buf.String(); got != "```\ncode\n```\na b" {
		t.Fatalf("buffer = %q, want %q", got, "```\ncode\n```\na b")
	}
}
