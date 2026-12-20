package editor

import (
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/paradise-runner/toast/internal/messages"
)

func quickfixModel(content string) Model {
	m := newTestModelWithPath(content, "notes.md", 1)
	updated, _ := m.Update(messages.DiagnosticsUpdatedMsg{
		Path: "notes.md",
		Diagnostics: []messages.Diagnostic{
			{Line: 0, Col: 0, EndLine: 0, EndCol: 3, Severity: 4, Message: "Did you mean 'the'?", Source: "harper"},
			{Line: 0, Col: 4, EndLine: 0, EndCol: 9, Severity: 4, Message: "Did you mean 'quick'?", Source: "harper"},
		},
	})
	return updated.(Model)
}

func TestQuickFixAppliesMultipleEditsAsOneUndo(t *testing.T) {
	m := quickfixModel("teh quikc fox\n")
	updated, _ := m.Update(messages.CodeActionResultMsg{
		BufferID: 1, Generation: m.BufferGeneration(), Path: "notes.md",
		Diagnostic: m.diagnostics[0],
		Actions: []messages.CodeAction{{
			Title: "Fix all",
			Kind:  "quickfix",
			Edits: []messages.TextEdit{
				{Line: 0, Col: 4, EndLine: 0, EndCol: 9, NewText: "quick"},
				{Line: 0, Col: 0, EndLine: 0, EndCol: 3, NewText: "the"},
			},
		}},
	})
	m = updated.(Model)
	if !m.quickfix.visible {
		t.Fatal("expected quickfix popup to be visible")
	}

	updated, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = updated.(Model)
	if got := m.Content(); got != "the quick fox\n" {
		t.Fatalf("content = %q, want %q", got, "the quick fox\n")
	}
	m.buf.Undo()
	if got := m.Content(); got != "teh quikc fox\n" {
		t.Fatalf("content after undo = %q, want original", got)
	}
}

func TestQuickFixIgnoresStaleGeneration(t *testing.T) {
	m := quickfixModel("teh fox\n")
	m.buf.Insert(m.buf.Len(), "!")
	stale := 0
	updated, _ := m.Update(messages.CodeActionResultMsg{
		BufferID: 1, Generation: stale, Path: "notes.md",
		Diagnostic: m.diagnostics[0],
		Actions: []messages.CodeAction{{
			Title: "Replace with 'the'", Kind: "quickfix",
			Edits: []messages.TextEdit{{Line: 0, Col: 0, EndLine: 0, EndCol: 3, NewText: "the"}},
		}},
	})
	m = updated.(Model)
	if m.quickfix.visible {
		t.Fatal("expected stale code action result to be ignored")
	}
}

func TestQuickFixRejectsOutOfRangeEdit(t *testing.T) {
	m := quickfixModel("teh fox\n")
	if m.applyQuickFix(messages.CodeAction{
		Title: "Bad", Edits: []messages.TextEdit{{Line: 5, Col: 0, EndLine: 5, EndCol: 1, NewText: "x"}},
	}) {
		t.Fatal("expected out-of-range edit to be rejected")
	}
	if got := m.Content(); got != "teh fox\n" {
		t.Fatalf("content = %q, want unchanged", got)
	}
}
