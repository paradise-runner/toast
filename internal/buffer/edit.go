package buffer

import "sort"

// edit records a single reversible change to the buffer.
type edit struct {
	offset   int
	deleted  string // text that was removed at offset
	inserted string // text that was inserted at offset
}

// editGroup is one undo step: normally a single edit, or several edits applied
// together (multi-cursor) that must undo/redo as a unit.
type editGroup struct {
	edits []edit
}

// Edit is a replacement of [Start, End) with Text.
type Edit struct {
	Start, End int
	Text       string
}

// EditBuffer wraps a Rope with undo/redo history and a modified flag.
type EditBuffer struct {
	rope         *Rope
	undoStack    []editGroup
	redoStack    []editGroup
	savedGen     int
	gen          int
	savedContent string
}

// NewEditBuffer creates a new EditBuffer with the given initial content.
func NewEditBuffer(content string) *EditBuffer {
	return &EditBuffer{
		rope:         NewRope(content),
		savedContent: content,
	}
}

// String returns the full content of the buffer.
func (b *EditBuffer) String() string { return b.rope.String() }

// Len returns the byte length of the buffer content.
func (b *EditBuffer) Len() int { return b.rope.Len() }

// LineCount returns the number of lines in the buffer.
func (b *EditBuffer) LineCount() int { return b.rope.LineCount() }

// LineAt returns the full text of the given zero-based line.
func (b *EditBuffer) LineAt(line int) string { return b.rope.LineAt(line) }

// OffsetForLine returns the byte offset of the start of the given zero-based line.
func (b *EditBuffer) OffsetForLine(line int) int { return b.rope.OffsetForLine(line) }

// LineColForOffset returns the zero-based line and column for a given byte offset.
func (b *EditBuffer) LineColForOffset(offset int) (line, col int) {
	return b.rope.LineColForOffset(offset)
}

// Slice returns the substring of the buffer in the range [start, end).
func (b *EditBuffer) Slice(start, end int) string { return b.rope.Slice(start, end) }

// Insert inserts text at the given byte offset, recording the operation for undo.
func (b *EditBuffer) Insert(offset int, text string) {
	b.rope.Insert(offset, text)
	b.undoStack = append(b.undoStack, editGroup{edits: []edit{{
		offset:   offset,
		deleted:  "",
		inserted: text,
	}}})
	b.redoStack = b.redoStack[:0]
	b.gen++
}

// Delete removes bytes in the range [start, end), recording the operation for undo.
func (b *EditBuffer) Delete(start, end int) {
	deleted := b.rope.Slice(start, end)
	b.rope.Delete(start, end)
	b.undoStack = append(b.undoStack, editGroup{edits: []edit{{
		offset:   start,
		deleted:  deleted,
		inserted: "",
	}}})
	b.redoStack = b.redoStack[:0]
	b.gen++
}

// Replace replaces bytes in [start, end) with text, recorded as a single undo entry.
func (b *EditBuffer) Replace(start, end int, text string) {
	deleted := b.rope.Slice(start, end)
	b.rope.Delete(start, end)
	b.rope.Insert(start, text)
	b.undoStack = append(b.undoStack, editGroup{edits: []edit{{
		offset:   start,
		deleted:  deleted,
		inserted: text,
	}}})
	b.redoStack = b.redoStack[:0]
	b.gen++
}

// ReplaceBatch applies non-overlapping replacements as a single undo step.
// Edits may be supplied in any order; they are applied from the highest offset
// down so earlier offsets stay valid.
func (b *EditBuffer) ReplaceBatch(edits []Edit) {
	if len(edits) == 0 {
		return
	}
	sorted := append([]Edit(nil), edits...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Start > sorted[j].Start })
	group := editGroup{edits: make([]edit, 0, len(sorted))}
	for _, e := range sorted {
		deleted := b.rope.Slice(e.Start, e.End)
		b.rope.Delete(e.Start, e.End)
		if e.Text != "" {
			b.rope.Insert(e.Start, e.Text)
		}
		group.edits = append(group.edits, edit{
			offset:   e.Start,
			deleted:  deleted,
			inserted: e.Text,
		})
	}
	b.undoStack = append(b.undoStack, group)
	b.redoStack = b.redoStack[:0]
	b.gen++
}

// Undo reverses the most recent edit. If the undo stack is empty, it is a no-op.
func (b *EditBuffer) Undo() {
	if len(b.undoStack) == 0 {
		return
	}
	e := b.undoStack[len(b.undoStack)-1]
	b.undoStack = b.undoStack[:len(b.undoStack)-1]

	// Inverse each edit in reverse application order: remove what was
	// inserted, then re-insert what was deleted.
	for i := len(e.edits) - 1; i >= 0; i-- {
		ed := e.edits[i]
		if len(ed.inserted) > 0 {
			b.rope.Delete(ed.offset, ed.offset+len(ed.inserted))
		}
		if len(ed.deleted) > 0 {
			b.rope.Insert(ed.offset, ed.deleted)
		}
	}

	b.redoStack = append(b.redoStack, e)
	b.gen--
}

// Redo re-applies the most recently undone edit. If the redo stack is empty, it is a no-op.
func (b *EditBuffer) Redo() {
	if len(b.redoStack) == 0 {
		return
	}
	e := b.redoStack[len(b.redoStack)-1]
	b.redoStack = b.redoStack[:len(b.redoStack)-1]

	// Re-apply in the original application order: remove deleted text, then
	// insert the originally inserted text.
	for _, ed := range e.edits {
		if len(ed.deleted) > 0 {
			b.rope.Delete(ed.offset, ed.offset+len(ed.deleted))
		}
		if len(ed.inserted) > 0 {
			b.rope.Insert(ed.offset, ed.inserted)
		}
	}

	b.undoStack = append(b.undoStack, e)
	b.gen++
}

// Generation returns a monotonically increasing counter that changes on every
// Insert, Delete, Replace, Undo, or Redo. Callers can compare against a saved
// value to cheaply detect whether the buffer content has changed.
func (b *EditBuffer) Generation() int { return b.gen }

// Modified reports whether the buffer has been changed since the last MarkSaved call.
// The fast path (gen == savedGen) avoids a string allocation when no edits have occurred.
// When gens differ, a content comparison catches the case where edits cancel each other out.
func (b *EditBuffer) Modified() bool {
	if b.gen == b.savedGen {
		return false
	}
	return b.rope.String() != b.savedContent
}

// MarkSaved records the current state as the saved state, clearing the modified flag.
func (b *EditBuffer) MarkSaved() {
	b.savedGen = b.gen
	b.savedContent = b.rope.String()
}
