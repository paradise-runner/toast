package editor

import (
	"sort"
	"strings"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"

	"github.com/paradise-runner/toast/internal/buffer"
)

// multiSelection is an additional cursor with its selection endpoints.
// Endpoints are always normalized (start <= end).
type multiSelection struct {
	start, end cursorPos
}

// MultiCursor reports whether more than one cursor/selection is active.
func (m Model) MultiCursor() bool { return len(m.extraSelections) > 0 }

// collapseMultiCursor drops all extra cursors, leaving the primary selection.
func (m *Model) collapseMultiCursor() { m.extraSelections = nil }

// byteSel is a normalized selection in absolute buffer byte offsets.
type byteSel struct {
	start, end int
	primary    bool
}

// allByteSelections returns the primary cursor plus every extra cursor as
// normalized byte ranges, sorted ascending. With multiple cursors active, a
// primary without an anchor is treated as a zero-width selection.
func (m *Model) allByteSelections() []byteSel {
	sels := make([]byteSel, 0, len(m.extraSelections)+1)
	add := func(a, b cursorPos, primary bool) {
		sa := m.buf.OffsetForLine(a.line) + a.col
		sb := m.buf.OffsetForLine(b.line) + b.col
		if sa > sb {
			sa, sb = sb, sa
		}
		sels = append(sels, byteSel{start: sa, end: sb, primary: primary})
	}
	if start, end, active := m.selectionRange(); active {
		add(start, end, true)
	} else {
		add(m.cursor, m.cursor, true)
	}
	for _, s := range m.extraSelections {
		add(s.start, s.end, false)
	}
	sort.SliceStable(sels, func(i, j int) bool {
		if sels[i].start == sels[j].start {
			return sels[i].end < sels[j].end
		}
		return sels[i].start < sels[j].start
	})
	return sels
}

// keepsMultiCursor reports whether the key applies to every cursor. All other
// keys (navigation, undo, shortcuts) collapse back to the primary cursor.
func keepsMultiCursor(msg tea.KeyPressMsg) bool {
	if len(msg.Text) > 0 && !msg.Mod.Contains(tea.ModAlt) && !msg.Mod.Contains(tea.ModSuper) {
		return true
	}
	switch msg.String() {
	case "enter", "backspace", "delete", "tab", "ctrl+v":
		return true
	}
	return false
}

// AddNextOccurrence selects the next occurrence of the current word or
// selection and adds a cursor there. Returns false when there is no next
// occurrence. LSP popups are hidden because multi-cursor edits are not
// LSP-aware.
func (m *Model) AddNextOccurrence() bool {
	if m.buf == nil || m.cannotDisplayFile() {
		return false
	}
	if _, _, active := m.selectionRange(); !active {
		m.selectWordAt(m.cursor)
	}
	needle := m.selectedText()
	if needle == "" {
		return false
	}
	text := m.buf.String()
	sels := m.allByteSelections()
	overlaps := func(start int) bool {
		end := start + len(needle)
		for _, s := range sels {
			if start < s.end && s.start < end {
				return true
			}
		}
		return false
	}
	maxEnd := 0
	for _, s := range sels {
		if s.end > maxEnd {
			maxEnd = s.end
		}
	}
	search := func(from, to int) int {
		if from < 0 {
			from = 0
		}
		if to > len(text) {
			to = len(text)
		}
		for from < to {
			i := strings.Index(text[from:to], needle)
			if i < 0 {
				return -1
			}
			abs := from + i
			if !overlaps(abs) {
				return abs
			}
			from = abs + 1
		}
		return -1
	}
	cand := search(maxEnd, len(text))
	if cand < 0 {
		cand = search(0, maxEnd)
	}
	if cand < 0 {
		return false
	}
	// The current primary selection becomes an additional selection.
	if anchor := m.selectionAnchor; anchor != nil {
		start, end := *anchor, m.cursor
		if start.line > end.line || (start.line == end.line && start.col > end.col) {
			start, end = end, start
		}
		m.extraSelections = append(m.extraSelections, multiSelection{start: start, end: end})
	}
	startLine, startCol := m.buf.LineColForOffset(cand)
	endLine, endCol := m.buf.LineColForOffset(cand + len(needle))
	anchor := cursorPos{line: startLine, col: startCol}
	m.selectionAnchor = &anchor
	m.cursor = cursorPos{line: endLine, col: endCol}
	m.preferredCol = m.cursor.col
	m.completion.hide()
	m.hover.hide()
	m.definitionLink.hide()
	return true
}

// applyMultiEdits replaces every cursor's selection in one undoable buffer
// edit. makeEdit runs before any change is applied, so it can inspect the
// original buffer. Cursors end up collapsed just after their inserted text.
func (m *Model) applyMultiEdits(makeEdit func(sel byteSel) buffer.Edit) {
	sels := m.allByteSelections()
	type pending struct {
		edit    buffer.Edit
		primary bool
	}
	items := make([]pending, len(sels))
	for i, s := range sels {
		items[i] = pending{edit: makeEdit(s), primary: s.primary}
	}
	sort.SliceStable(items, func(i, j int) bool {
		return items[i].edit.Start < items[j].edit.Start
	})
	edits := make([]buffer.Edit, len(items))
	for i := range items {
		edits[i] = items[i].edit
	}
	m.buf.ReplaceBatch(edits)

	primary := cursorPos{}
	extras := make([]multiSelection, 0, len(items)-1)
	delta := 0
	for _, p := range items {
		off := p.edit.Start + delta + len(p.edit.Text)
		if off < 0 {
			off = 0
		}
		if off > m.buf.Len() {
			off = m.buf.Len()
		}
		line, col := m.buf.LineColForOffset(off)
		pos := cursorPos{line: line, col: col}
		if p.primary {
			primary = pos
		} else {
			extras = append(extras, multiSelection{start: pos, end: pos})
		}
		delta += len(p.edit.Text) - (p.edit.End - p.edit.Start)
	}
	m.cursor = primary
	m.selectionAnchor = nil
	m.extraSelections = extras
	m.preferredCol = primary.col
	m.recomputeGutterWidth()
}

func (m *Model) replaceMultiSelections(text string) bool {
	if !m.MultiCursor() {
		return false
	}
	m.applyMultiEdits(func(s byteSel) buffer.Edit {
		return buffer.Edit{Start: s.start, End: s.end, Text: text}
	})
	return true
}

func (m *Model) insertMultiNewline() bool {
	if !m.MultiCursor() {
		return false
	}
	m.applyMultiEdits(func(s byteSel) buffer.Edit {
		indent := ""
		if m.cfg.Editor.AutoIndent {
			line, col := m.buf.LineColForOffset(s.start)
			indent = leadingWhitespace(m.lineContent(line))
			if col < len(indent) {
				indent = indent[:col]
			}
		}
		return buffer.Edit{Start: s.start, End: s.end, Text: "\n" + indent}
	})
	return true
}

func (m *Model) insertMultiTab() bool {
	if !m.MultiCursor() {
		return false
	}
	tabWidth := m.cfg.Editor.TabWidth
	if tabWidth <= 0 {
		tabWidth = 4
	}
	spaces := strings.Repeat(" ", tabWidth)
	m.applyMultiEdits(func(s byteSel) buffer.Edit {
		return buffer.Edit{Start: s.start, End: s.end, Text: spaces}
	})
	return true
}

func (m *Model) backspaceMulti() bool {
	if !m.MultiCursor() {
		return false
	}
	m.applyMultiEdits(func(s byteSel) buffer.Edit {
		if s.end > s.start {
			return buffer.Edit{Start: s.start, End: s.end}
		}
		if s.start <= 0 {
			return buffer.Edit{Start: s.start, End: s.start}
		}
		line, col := m.buf.LineColForOffset(s.start)
		if col > 0 {
			lineText := m.lineContent(line)
			_, size := utf8.DecodeLastRuneInString(lineText[:col])
			return buffer.Edit{Start: s.start - size, End: s.start}
		}
		// At column 0 delete the preceding newline (join with previous line).
		return buffer.Edit{Start: s.start - 1, End: s.start}
	})
	return true
}

func (m *Model) deleteMulti() bool {
	if !m.MultiCursor() {
		return false
	}
	m.applyMultiEdits(func(s byteSel) buffer.Edit {
		if s.end > s.start {
			return buffer.Edit{Start: s.start, End: s.end}
		}
		if s.start >= m.buf.Len() {
			return buffer.Edit{Start: s.start, End: s.start}
		}
		line, col := m.buf.LineColForOffset(s.start)
		if col < m.lineContentLen(line) {
			lineText := m.lineContent(line)
			_, size := utf8.DecodeRuneInString(lineText[col:])
			return buffer.Edit{Start: s.start, End: s.start + size}
		}
		// At end of line delete the newline (join with next line).
		return buffer.Edit{Start: s.start, End: s.start + 1}
	})
	return true
}

// clipSelectionToLine returns the selected portion of a line as raw
// line-relative byte offsets, clipped to [visibleStart, visibleEnd].
func (m *Model) clipSelectionToLine(start, end cursorPos, line, visibleStart, visibleEnd int) *[2]int {
	if line < 0 || line >= m.buf.LineCount() {
		return nil
	}
	lineStart := m.buf.OffsetForLine(line)
	lineEnd := lineStart + m.lineContentLen(line)
	selectionStart := m.buf.OffsetForLine(start.line) + start.col
	selectionEnd := m.buf.OffsetForLine(end.line) + end.col

	if visibleStart < 0 {
		visibleStart = 0
	}
	if visibleEnd > m.lineContentLen(line) {
		visibleEnd = m.lineContentLen(line)
	}
	if visibleEnd <= visibleStart || lineEnd <= selectionStart || lineStart >= selectionEnd {
		return nil
	}
	if selectionStart < lineStart {
		selectionStart = lineStart
	}
	if selectionEnd > lineEnd {
		selectionEnd = lineEnd
	}
	if selectionStart < lineStart+visibleStart {
		selectionStart = lineStart + visibleStart
	}
	if selectionEnd > lineStart+visibleEnd {
		selectionEnd = lineStart + visibleEnd
	}
	if selectionEnd <= selectionStart {
		return nil
	}
	return &[2]int{selectionStart - lineStart, selectionEnd - lineStart}
}

// selectionRangesForLine returns every selection's clipped range on the line,
// in raw line-relative byte offsets.
func (m *Model) selectionRangesForLine(line, visibleStart, visibleEnd int) [][2]int {
	var ranges [][2]int
	if start, end, active := m.selectionRange(); active {
		if r := m.clipSelectionToLine(start, end, line, visibleStart, visibleEnd); r != nil {
			ranges = append(ranges, *r)
		}
	}
	for _, s := range m.extraSelections {
		if r := m.clipSelectionToLine(s.start, s.end, line, visibleStart, visibleEnd); r != nil {
			ranges = append(ranges, *r)
		}
	}
	sort.Slice(ranges, func(i, j int) bool { return ranges[i][0] < ranges[j][0] })
	return ranges
}
