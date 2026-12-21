package editor

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/paradise-runner/toast/internal/clipboard"
)

// pasteMode selects how pasted text is prepared before it is inserted.
type pasteMode int

const (
	// pasteDefault cleans prose files when editor.clean_paste is on and
	// pastes raw otherwise. Bracketed paste, Ctrl+V and Cmd+V use it.
	pasteDefault pasteMode = iota
	// pasteClean cleans prose files regardless of the setting ("Paste and
	// Clean" palette command). Code files still get the raw paste.
	pasteClean
	// pasteRaw never cleans ("Paste Raw" palette command).
	pasteRaw
)

// preparePaste returns the text that a paste of raw would insert: line
// endings are always normalized to LF, and prose files get the cleanup when
// mode asks for it and the cursor is not inside fenced code. When the buffer uses CRLF line endings, a cleaned paste
// is re-encoded with CRLF so it does not mix endings into the file.
func (m *Model) preparePaste(raw string, mode pasteMode) string {
	clean := isProsePath(m.path) &&
		(mode == pasteClean || (mode == pasteDefault && m.cfg.Editor.CleanPaste))
	if !clean || m.cursorInFencedCode() {
		return normalizePasteText(raw)
	}
	text := cleanProsePaste(raw)
	if m.bufferUsesCRLF() {
		text = strings.ReplaceAll(text, "\n", "\r\n")
	}
	return text
}

// cursorInFencedCode reports whether the cursor sits inside a fenced code
// block of the buffer, where a paste is code and must stay raw.
func (m *Model) cursorInFencedCode() bool {
	if m.buf == nil {
		return false
	}
	inFence, marker := false, ""
	for i := 0; i < m.cursor.line && i < m.buf.LineCount(); i++ {
		line := strings.TrimRight(m.buf.LineAt(i), "\r\n")
		if inFence {
			inFence = !isFenceClose(line, marker)
		} else if mk, ok := fenceOpen(line); ok {
			inFence, marker = true, mk
		}
	}
	return inFence
}

// bufferUsesCRLF reports whether the buffer's first line ends in CRLF, which
// is taken as the file's line-ending convention.
func (m *Model) bufferUsesCRLF() bool {
	return m.buf != nil && strings.HasSuffix(m.buf.LineAt(0), "\r\n")
}

// insertPaste prepares raw for mode and inserts it at the cursor, replacing
// the selection if there is one. Replacing and inserting are recorded as a
// single undo step. The cursor lands after the inserted text, computed from
// the prepared text rather than raw. It returns false (and leaves the buffer
// and selection alone) when there is nothing to insert.
func (m *Model) insertPaste(raw string, mode pasteMode) bool {
	if m.buf == nil {
		return false
	}
	text := m.preparePaste(raw, mode)
	if text == "" {
		return false
	}

	if start, end, active := m.selectionRange(); active {
		startOff := m.buf.OffsetForLine(start.line) + start.col
		endOff := m.buf.OffsetForLine(end.line) + end.col
		m.buf.Replace(startOff, endOff, text)
		m.cursor = start
		m.selectionAnchor = nil
	} else {
		m.buf.Insert(m.cursorOffset(), text)
	}

	lines := strings.Split(text, "\n")
	if len(lines) == 1 {
		m.cursor.col += len(text)
	} else {
		m.cursor.line += len(lines) - 1
		m.cursor.col = len(lines[len(lines)-1])
	}
	m.preferredCol = m.cursor.col
	m.recomputeGutterWidth()
	return true
}

// PasteClean pastes the clipboard, cleaning it when the buffer is a Markdown
// or plain-text file. Backs the "Paste and Clean" palette command.
func (m Model) PasteClean() (Model, tea.Cmd) {
	return m.pasteFromClipboard(pasteClean)
}

// PasteRaw pastes the clipboard without the prose cleanup, even when
// editor.clean_paste is on. Backs the "Paste Raw" palette command.
func (m Model) PasteRaw() (Model, tea.Cmd) {
	return m.pasteFromClipboard(pasteRaw)
}

func (m Model) pasteFromClipboard(mode pasteMode) (Model, tea.Cmd) {
	if m.buf == nil || m.cannotDisplayFile() {
		return m, nil
	}
	preModified := m.buf.Modified()
	if !m.insertPaste(clipboard.Paste(), mode) {
		return m, nil
	}
	m.completion.hide()
	m.reparseSyntax()
	m.clampViewport()
	if m.buf.Modified() != preModified {
		return m, m.emitModified()
	}
	return m, nil
}
