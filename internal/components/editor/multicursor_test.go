package editor

import (
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestAddNextOccurrenceSelectsNextMatch(t *testing.T) {
	m := newTestModel("foo bar foo baz foo\n")
	m.focused = true
	m.cursor = cursorPos{0, 1}

	if !m.AddNextOccurrence() {
		t.Fatal("expected AddNextOccurrence to find a next match")
	}
	if !m.MultiCursor() || len(m.extraSelections) != 1 {
		t.Fatalf("expected one extra selection, got %d", len(m.extraSelections))
	}
	if got := m.selectedText(); got != "foo" {
		t.Fatalf("primary selection = %q, want foo", got)
	}
	if m.cursor != (cursorPos{0, 11}) {
		t.Fatalf("primary cursor = %v, want {0,11}", m.cursor)
	}
	extra := m.extraSelections[0]
	if extra.start != (cursorPos{0, 0}) || extra.end != (cursorPos{0, 3}) {
		t.Fatalf("first extra selection = %v..%v, want {0,0}..{0,3}", extra.start, extra.end)
	}
	if !m.AddNextOccurrence() || len(m.extraSelections) != 2 {
		t.Fatal("expected second AddNextOccurrence to add another cursor")
	}
	if m.AddNextOccurrence() {
		t.Fatal("expected AddNextOccurrence to stop when no matches remain")
	}
}

func TestMultiCursorTypingReplacesAllSelections(t *testing.T) {
	m := newTestModel("foo foo foo\n")
	m.focused = true
	m.cursor = cursorPos{0, 1}
	m.AddNextOccurrence()
	m.AddNextOccurrence()

	updated, _ := m.Update(tea.KeyPressMsg{Text: "X"})
	m = updated.(Model)
	if got := m.buf.String(); got != "X X X\n" {
		t.Fatalf("after typing: got %q, want %q", got, "X X X\n")
	}

	// Undo is one step and collapses back to the primary cursor.
	updated, _ = m.Update(tea.KeyPressMsg{Code: 'z', Mod: tea.ModCtrl})
	m = updated.(Model)
	if got := m.buf.String(); got != "foo foo foo\n" {
		t.Fatalf("after undo: got %q, want %q", got, "foo foo foo\n")
	}
	if m.MultiCursor() {
		t.Fatal("expected undo to collapse multi-cursor mode")
	}
}

func TestMultiCursorBackspaceDeletesAllSelections(t *testing.T) {
	m := newTestModel("foo foo\n")
	m.focused = true
	m.cursor = cursorPos{0, 1}
	m.AddNextOccurrence()
	updated, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyBackspace})
	m = updated.(Model)
	if got := m.buf.String(); got != " \n" {
		t.Fatalf("after backspace: got %q, want %q", got, " \n")
	}
}

func TestMultiCursorEnterInsertsAtAllSelections(t *testing.T) {
	m := newTestModel("foo foo\n")
	m.focused = true
	m.cursor = cursorPos{0, 1}
	m.AddNextOccurrence()
	updated, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = updated.(Model)
	if got := m.buf.String(); got != "\n \n\n" {
		t.Fatalf("after enter: got %q, want %q", got, "\n \n\n")
	}
}

func TestMultiCursorEscapeCollapses(t *testing.T) {
	m := newTestModel("foo foo\n")
	m.focused = true
	m.cursor = cursorPos{0, 1}
	m.AddNextOccurrence()
	if !m.MultiCursor() {
		t.Fatal("precondition: expected multi-cursor")
	}
	updated, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	m = updated.(Model)
	if m.MultiCursor() {
		t.Fatal("expected escape to collapse extra cursors")
	}
	if _, _, active := m.selectionRange(); active {
		t.Fatal("expected escape to clear the selection")
	}
}

func TestMultiCursorNavigationCollapses(t *testing.T) {
	m := newTestModel("foo foo\n")
	m.focused = true
	m.cursor = cursorPos{0, 1}
	m.AddNextOccurrence()
	updated, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyLeft})
	m = updated.(Model)
	if m.MultiCursor() {
		t.Fatal("expected cursor movement to collapse extra cursors")
	}
}

func TestMultiCursorMouseClickCollapses(t *testing.T) {
	m := newTestModel("foo foo\n")
	m.focused = true
	m.viewWidth = 40
	m.viewHeight = 5
	m.recomputeGutterWidth()
	m.cursor = cursorPos{0, 1}
	m.AddNextOccurrence()
	updated, _ := m.Update(tea.MouseClickMsg{Button: tea.MouseLeft, X: m.gutterWidth, Y: 0})
	m = updated.(Model)
	if m.MultiCursor() {
		t.Fatal("expected click to collapse extra cursors")
	}
}

func TestSelectionRangesForLineReturnsAllSelections(t *testing.T) {
	m := newTestModel("foo bar foo\n")
	m.focused = true
	m.cursor = cursorPos{0, 1}
	m.AddNextOccurrence()
	ranges := m.selectionRangesForLine(0, 0, len(m.lineContent(0)))
	if len(ranges) != 2 {
		t.Fatalf("expected 2 selection ranges, got %d (%v)", len(ranges), ranges)
	}
	if ranges[0] != [2]int{0, 3} || ranges[1] != [2]int{8, 11} {
		t.Fatalf("unexpected ranges: %v", ranges)
	}
}
