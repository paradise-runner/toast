// Package editor implements the text editor component with viewport, cursor,
// and basic editing operations backed by an EditBuffer (rope-based).
package editor

import (
	"encoding/json"
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/paradise-runner/toast/internal/buffer"
	"github.com/paradise-runner/toast/internal/clipboard"
	"github.com/paradise-runner/toast/internal/config"
	"github.com/paradise-runner/toast/internal/messages"
	"github.com/paradise-runner/toast/internal/syntax"
	"github.com/paradise-runner/toast/internal/theme"
)

const (
	openExternalButtonText        string = "[ open with default app ]"
	openExternalCompactButtonText string = "[ open ]"
)

// cursorPos holds the cursor position as a zero-based line and byte column.
type cursorPos struct {
	line int
	col  int // byte offset within the line (not including the newline)
}

const (
	// dragScrollInterval is the auto-scroll cadence while a selection drag is
	// held on the top or bottom edge of the editor viewport.
	dragScrollInterval = 40 * time.Millisecond
)

// dragScrollTickMsg advances the edge auto-scroll loop one row while a
// selection drag is in flight.
type dragScrollTickMsg struct{}

// dragScrollTick schedules the next edge auto-scroll step.
func dragScrollTick() tea.Cmd {
	return tea.Tick(dragScrollInterval, func(time.Time) tea.Msg {
		return dragScrollTickMsg{}
	})
}

// fileLoadedMsg is an internal message dispatched when an async file load completes.
type fileLoadedMsg struct {
	bufferID int
	path     string
	content  string
	isBinary bool
	loadErr  string
	// preserveCursor asks the editor to keep the cursor, selection and
	// viewport when the loaded content replaces the current buffer. Set for
	// watcher-triggered reloads so an external change does not move the caret.
	preserveCursor bool
}

// reloadState holds the editing state that a watcher-triggered reload must
// preserve so an external change does not move the caret.
type reloadState struct {
	cursor       cursorPos
	preferredCol int
	viewportTop  int
	viewportLeft int
	anchor       *cursorPos
}

// captureReloadState snapshots the cursor, selection and viewport.
func (m Model) captureReloadState() reloadState {
	s := reloadState{
		cursor:       m.cursor,
		preferredCol: m.preferredCol,
		viewportTop:  m.viewportTop,
		viewportLeft: m.viewportLeft,
	}
	if m.selectionAnchor != nil {
		cp := *m.selectionAnchor
		s.anchor = &cp
	}
	return s
}

// restoreReloadState reapplies a captured reloadState, clamping the cursor,
// selection anchor and viewport to the newly loaded buffer.
func (m *Model) restoreReloadState(s reloadState) {
	m.cursor = s.cursor
	m.preferredCol = s.preferredCol
	m.viewportTop = s.viewportTop
	m.viewportLeft = s.viewportLeft
	m.selectionAnchor = s.anchor
	m.clampCursor()
	if m.selectionAnchor != nil {
		if m.selectionAnchor.line >= m.buf.LineCount() {
			m.selectionAnchor = nil
		} else if maxCol := m.lineContentLen(m.selectionAnchor.line); m.selectionAnchor.col > maxCol {
			m.selectionAnchor.col = maxCol
		}
	}
	m.clampViewport()
}

// Model is the bubbletea model for the editor component.
type Model struct {
	theme           *theme.Manager
	cfg             config.Config
	bufferID        int
	pendingBufferID int
	path            string
	buf             *buffer.EditBuffer

	cursor          cursorPos
	preferredCol    int        // remembered column for vertical moves
	selectionAnchor *cursorPos // nil = no active selection

	findQuery     string
	findMatchCase bool
	findWholeWord bool
	findMatches   []findMatch
	findCurrent   int

	// Mouse drag tracking
	mouseDragging   bool
	mouseDragAnchor cursorPos
	// mouseDragEdge is -1 while the pointer is held on the top row (or above
	// it), +1 on the bottom row (or below it), and 0 in between. A non-zero
	// edge keeps the auto-scroll tick loop running so the selection keeps
	// growing while the button is held.
	mouseDragEdge int
	dragScrolling bool
	// mouseDragX/mouseDragPointerY remember the last pointer position so the
	// auto-scroll loop can keep extending the selection without new events.
	mouseDragX        int
	mouseDragPointerY int
	definitionLink    definitionLinkState
	hover             hoverState
	hoverX, hoverY    int // last mouse position, for tooltip placement

	// Multi-click detection
	lastClickTime time.Time
	lastClickPos  cursorPos
	clickCount    int

	viewportTop  int
	viewportLeft int
	viewHeight   int
	viewWidth    int
	gutterWidth  int

	diagnostics []messages.Diagnostic
	lineKinds   []messages.GitLineKind
	completion  completionState
	quickfix    quickfixState
	focused     bool
	binaryFile  bool
	loadError   string
	wrapMode    bool
	highlighter *syntax.Highlighter

	// wrap-mode caches, rebuilt lazily whenever buf.Generation() or
	// wrapWidth() changes (i.e. only on edits / resize, never on cursor moves).
	// visualRowCache[i] = total visible rows for lines 0..i-1 (prefix sum).
	// chunkCache[l] = cached word-wrap chunk start offsets for line l.
	visualRowCache []int
	chunkCache     [][]int
	wrapCacheGen   int
	wrapCacheWidth int
	wrapCacheFolds int

	// Folding: foldRegions is derived from the buffer text whenever its
	// generation changes; foldStarts[l] is end+1 for the region starting at l
	// (0 = none); collapsed holds the folded headers (sorted, non-overlapping).
	foldRegions   []foldRegion
	foldStarts    []int
	collapsed     []foldSpan
	foldCacheGen  int
	foldCachePath string
	foldRev       int
}

// New creates a new editor Model with an empty buffer.
func New(tm *theme.Manager, cfg config.Config) Model {
	return Model{
		theme:       tm,
		cfg:         cfg,
		buf:         buffer.NewEditBuffer(""),
		focused:     true,
		findCurrent: -1,
	}
}

// Init satisfies tea.Model.
func (m Model) Init() tea.Cmd { return nil }

// Update handles all incoming messages.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case messages.SettingsChangedMsg:
		m.cfg = msg.Config
		m.wrapMode = m.cfg.Editor.WordWrap || isTextPath(m.path)
		m.wrapCacheGen = 0 // wrap changed shape, cached rows are stale
		m.clampViewport()
		return m, nil

	case messages.SaveBufferMsg:
		// Auto-save request: only act when this buffer is still the active one.
		if m.bufferID != msg.BufferID || m.path != msg.Path {
			return m, nil
		}
		preModified := false
		if m.buf != nil {
			preModified = m.buf.Modified()
		}
		// Auto-save persistence writes the buffer verbatim — it must never strip
		// trailing spaces or rewrite the user's content (issue #56).
		saveCmd := m.saveVerbatim()
		if saveCmd == nil {
			return m, nil
		}
		// saveVerbatim() calls buf.MarkSaved() synchronously, so emit Modified=false
		// to clear the dirty indicator, matching the ctrl+s handler.
		if preModified {
			return m, tea.Batch(saveCmd, m.emitModified())
		}
		return m, saveCmd

	case tea.WindowSizeMsg:
		m.viewHeight = msg.Height
		m.viewWidth = msg.Width
		m.clampViewport()

	case tea.KeyPressMsg:
		if m.focused {
			return m.handleKey(msg)
		}

	case tea.MouseClickMsg:
		if m.focused {
			m.completion.hide()
			m.quickfix.hide()
			m.hover.hide()
			return m.handleMouseClick(msg)
		}

	case tea.MouseMotionMsg:
		if m.focused {
			m.completion.hide()
			return m.handleMouseMotion(msg)
		}

	case tea.MouseReleaseMsg:
		if m.focused {
			m.completion.hide()
			m.quickfix.hide()
			m.hover.hide()
			return m.handleMouseRelease(msg)
		}

	case dragScrollTickMsg:
		return m.handleDragScrollTick()

	case tea.MouseWheelMsg:
		if m.focused {
			m.completion.hide()
			m.quickfix.hide()
			m.hover.hide()
			return m.handleMouseWheel(msg)
		}

	case tea.PasteMsg:
		if m.focused && m.buf != nil && msg.Content != "" && !m.cannotDisplayFile() {
			m.completion.hide()
			m.quickfix.hide()
			preModified := false
			if m.buf != nil {
				preModified = m.buf.Modified()
			}
			if _, _, active := m.selectionRange(); active {
				m.deleteSelection()
			}
			text := normalizePasteText(msg.Content)
			offset := m.cursorOffset()
			m.buf.Insert(offset, text)
			lines := strings.Split(text, "\n")
			if len(lines) == 1 {
				m.cursor.col += len(text)
			} else {
				m.cursor.line += len(lines) - 1
				m.cursor.col = len(lines[len(lines)-1])
			}
			m.preferredCol = m.cursor.col
			m.recomputeGutterWidth()
			m.reparseSyntax()
			m.clampViewport()
			if m.buf != nil && m.buf.Modified() != preModified {
				return m, m.emitModified()
			}
			return m, nil
		}

	case fileLoadedMsg:
		if msg.bufferID != m.pendingBufferID {
			return m, nil
		}
		// A reload whose content matches the buffer byte-for-byte is a no-op.
		// That is the common case for the editor's own auto-save write: fsnotify
		// often delivers the write event after FileSavedMsg cleared isSavingPath,
		// so the app asks for a reload of content the buffer already holds.
		if msg.preserveCursor && msg.path == m.path && m.buf != nil &&
			!msg.isBinary && msg.loadErr == "" && msg.content == m.buf.String() {
			return m, nil
		}
		preserve := msg.preserveCursor && msg.path == m.path && m.buf != nil
		var prev reloadState
		if preserve {
			prev = m.captureReloadState()
		}
		m.binaryFile = msg.isBinary
		m.loadError = msg.loadErr
		m.bufferID = msg.bufferID
		m.path = msg.path
		m.cursor = cursorPos{}
		m.selectionAnchor = nil
		m.mouseDragging = false
		m.mouseDragEdge = 0
		m.dragScrolling = false
		m.preferredCol = 0
		m.viewportTop = 0
		m.viewportLeft = 0
		m.completion.hide()
		m.quickfix.hide()
		m.clearFindState()
		m.wrapMode = m.cfg.Editor.WordWrap || isTextPath(msg.path)
		m.invalidateFolds()
		if !preserve {
			// Fold state belongs to the document; a fresh open starts unfolded.
			m.collapsed = nil
		}
		if msg.isBinary || msg.loadErr != "" {
			m.buf = buffer.NewEditBuffer("")
			m.highlighter = nil
			return m, nil
		}
		m.buf = buffer.NewEditBuffer(msg.content)
		m.recomputeGutterWidth()
		// Auto-format JSON files for easier reading.
		ext := strings.ToLower(filepath.Ext(msg.path))
		if ext == ".json" || ext == ".jsonc" {
			m.formatJSON()
			// Avoid marking the file as modified just because we reformatted it.
			m.buf.MarkSaved()
		}
		// Initialize syntax highlighter for the file.
		h, _ := syntax.NewHighlighter(msg.path, m.theme)
		m.highlighter = h
		if m.highlighter != nil {
			m.highlighter.Parse([]byte(m.buf.String()))
		}
		if preserve {
			m.restoreReloadState(prev)
		}
		// Notify app that file content is ready (e.g. for markdown preview).
		bufID := msg.bufferID
		path := msg.path
		content := m.buf.String()
		return m, func() tea.Msg {
			return messages.FileLoadedMsg{BufferID: bufID, Path: path, Content: content}
		}

	case messages.DiagnosticsUpdatedMsg:
		if msg.Path == m.path {
			m.diagnostics = msg.Diagnostics
		}

	case messages.GitDiffUpdatedMsg:
		if msg.BufferID == m.bufferID {
			m.lineKinds = msg.LineKinds
		}

	case messages.CompletionResultMsg:
		if m.focused && msg.BufferID == m.bufferID && msg.Generation == m.buf.Generation() && msg.Path == m.path &&
			msg.Line == m.cursor.line && msg.Col == m.cursor.col {
			m.completion.show(msg.Items, msg.Line, msg.Col)
		}

	case messages.CodeActionResultMsg:
		if m.focused && m.buf != nil && msg.BufferID == m.bufferID && msg.Path == m.path &&
			msg.Generation == m.buf.Generation() && len(msg.Actions) > 0 {
			if d, ok := m.diagnosticAtCursor(); ok && d.Line == msg.Diagnostic.Line && d.Col == msg.Diagnostic.Col &&
				d.EndLine == msg.Diagnostic.EndLine && d.EndCol == msg.Diagnostic.EndCol {
				m.quickfix.show(msg.Actions)
			}
		}

	case messages.GoToLineMsg:
		return m.handleGoToLine(msg)

	case messages.GoToPositionMsg:
		return m.handleGoToPosition(msg)

	case messages.DefinitionResultMsg:
		if !msg.Navigate && msg.BufferID == m.bufferID &&
			msg.SourceLine == m.definitionLink.line && msg.SourceCol == m.definitionLink.sourceCol {
			m.definitionLink.pending = false
			if msg.Path == "" {
				m.definitionLink.hide()
			} else {
				m.definitionLink.visible = true
				m.definitionLink.targetPath = msg.Path
				m.definitionLink.targetLine = msg.Line
				m.definitionLink.targetCol = msg.Col
			}
		}

	case messages.FindReplaceCloseMsg:
		m.clearFindState()

	case messages.FindReplaceQueryChangedMsg:
		m.applyFindQuery(msg.Query, findOptions{
			matchCase: msg.MatchCase,
			wholeWord: msg.WholeWord,
		})

	case messages.FindReplaceNavigateMsg:
		m.navigateFind(msg.Forward)

	case messages.FindReplaceReplaceCurrentMsg:
		preModified := false
		if m.buf != nil {
			preModified = m.buf.Modified()
		}
		changed := m.replaceCurrentFind(msg.Query, msg.Replacement, findOptions{
			matchCase: msg.MatchCase,
			wholeWord: msg.WholeWord,
		})
		if changed && m.buf != nil && m.buf.Modified() != preModified {
			return m, m.emitModified()
		}

	case messages.FindReplaceReplaceAllMsg:
		preModified := false
		if m.buf != nil {
			preModified = m.buf.Modified()
		}
		changed := m.replaceAllFind(msg.Query, msg.Replacement, findOptions{
			matchCase: msg.MatchCase,
			wholeWord: msg.WholeWord,
		})
		if changed && m.buf != nil && m.buf.Modified() != preModified {
			return m, m.emitModified()
		}
	}

	return m, nil
}

// openFile reads a file asynchronously and returns a fileLoadedMsg.
// normalizePasteText converts CRLF and lone CR line endings in pasted text
// to LF. VTE-based terminals on Linux (GNOME Terminal, etc.) deliver
// bracketed-paste content with newlines encoded as CR, which would otherwise
// end up embedded in the buffer and corrupt rendering (a raw CR in a
// rendered line acts as a carriage return, overwriting the row from
// column 0).
func normalizePasteText(s string) string {
	if !strings.ContainsRune(s, '\r') {
		return s
	}
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return strings.ReplaceAll(s, "\r", "\n")
}

func openFile(bufferID int, path string, preserveCursor bool) tea.Cmd {
	return func() tea.Msg {
		data, err := os.ReadFile(path)
		if err != nil {
			return fileLoadedMsg{bufferID: bufferID, path: path, loadErr: err.Error(), preserveCursor: preserveCursor}
		}
		if IsBinary(data) {
			return fileLoadedMsg{bufferID: bufferID, path: path, isBinary: true, preserveCursor: preserveCursor}
		}
		return fileLoadedMsg{bufferID: bufferID, path: path, content: string(data), preserveCursor: preserveCursor}
	}
}

// OpenFile is the exported wrapper for openFile, allowing the app layer to
// trigger an asynchronous file load into the editor.
func (m *Model) OpenFile(bufferID int, path string) tea.Cmd {
	m.pendingBufferID = bufferID
	return openFile(bufferID, path, false)
}

// ReloadFile re-reads path from disk into the existing buffer, keeping the
// cursor, selection and viewport in place. Used for watcher-triggered reloads
// so an external change does not move the caret. When the on-disk content is
// identical to the buffer the reload is a no-op, which is the common case for
// the editor's own save writes echoed back by the file watcher.
func (m *Model) ReloadFile(bufferID int, path string) tea.Cmd {
	m.pendingBufferID = bufferID
	return openFile(bufferID, path, true)
}

// BufferSnapshot captures the editing state of one buffer so it can be
// restored when the user switches back to a tab without reading from disk.
type BufferSnapshot struct {
	Path            string
	buf             *buffer.EditBuffer
	cursor          cursorPos
	selectionAnchor *cursorPos
	findQuery       string
	findMatchCase   bool
	findWholeWord   bool
	findMatches     []findMatch
	findCurrent     int
	viewportTop     int
	viewportLeft    int
	wrapMode        bool
	binaryFile      bool
	loadError       string
	lineKinds       []messages.GitLineKind
	diagnostics     []messages.Diagnostic
	highlighter     *syntax.Highlighter
	gutterWidth     int
	collapsed       []foldSpan
}

// Modified reports whether the snapshot's buffer has unsaved changes.
func (s BufferSnapshot) Modified() bool {
	if s.buf == nil {
		return false
	}
	return s.buf.Modified()
}

// Content returns the snapshot buffer's text. Used to re-open a renamed buffer
// in the LSP so a background tab keeps its language-server session after a move.
func (s BufferSnapshot) Content() string {
	if s.buf == nil {
		return ""
	}
	return s.buf.String()
}

// SaveToDisk writes the snapshot's buffer content to disk and marks it saved.
// When applyTransforms is true (explicit saves such as save-on-quit) it applies
// the configured trailing-whitespace trim and final-newline insertion; auto-save
// passes false so background persistence writes the buffer verbatim (issue #56).
func (s *BufferSnapshot) SaveToDisk(bufferID int, path string, cfg config.Config, applyTransforms bool) tea.Cmd {
	if s.buf == nil || path == "" {
		return nil
	}
	content := s.buf.String()
	if applyTransforms {
		if cfg.Editor.TrimTrailingWhitespaceOnSave {
			content = trimTrailingWhitespace(content)
		}
		if cfg.Editor.InsertFinalNewlineOnSave {
			if !strings.HasSuffix(content, "\n") {
				content += "\n"
			}
		}
	}
	if content != s.buf.String() {
		s.buf = buffer.NewEditBuffer(content)
	}
	s.buf.MarkSaved()
	return tea.Batch(
		func() tea.Msg { return messages.FileSavingMsg{BufferID: bufferID, Path: path} },
		func() tea.Msg {
			if err := os.WriteFile(path, []byte(content), 0644); err != nil {
				return messages.FileSaveFailedMsg{BufferID: bufferID, Path: path, Err: err}
			}
			return messages.FileSavedMsg{BufferID: bufferID, Path: path}
		},
	)
}

// Snapshot captures the current buffer editing state for later restoration.
func (m Model) Snapshot() BufferSnapshot {
	var anchor *cursorPos
	if m.selectionAnchor != nil {
		cp := *m.selectionAnchor
		anchor = &cp
	}
	return BufferSnapshot{
		Path:            m.path,
		buf:             m.buf,
		cursor:          m.cursor,
		selectionAnchor: anchor,
		findQuery:       m.findQuery,
		findMatchCase:   m.findMatchCase,
		findWholeWord:   m.findWholeWord,
		findMatches:     append([]findMatch(nil), m.findMatches...),
		findCurrent:     m.findCurrent,
		viewportTop:     m.viewportTop,
		viewportLeft:    m.viewportLeft,
		wrapMode:        m.wrapMode,
		binaryFile:      m.binaryFile,
		loadError:       m.loadError,
		lineKinds:       m.lineKinds,
		diagnostics:     m.diagnostics,
		highlighter:     m.highlighter,
		gutterWidth:     m.gutterWidth,
		collapsed:       append([]foldSpan(nil), m.collapsed...),
	}
}

// RestoreSnapshot replaces the current editor state with a previously saved
// snapshot, updating bufferID and path to match the restored tab.
func (m *Model) RestoreSnapshot(snap BufferSnapshot, bufferID int, path string) {
	m.buf = snap.buf
	m.cursor = snap.cursor
	m.selectionAnchor = snap.selectionAnchor
	m.findQuery = snap.findQuery
	m.findMatchCase = snap.findMatchCase
	m.findWholeWord = snap.findWholeWord
	m.findMatches = append([]findMatch(nil), snap.findMatches...)
	m.findCurrent = snap.findCurrent
	m.viewportTop = snap.viewportTop
	m.viewportLeft = snap.viewportLeft
	m.wrapMode = snap.wrapMode
	m.binaryFile = snap.binaryFile
	m.loadError = snap.loadError
	m.lineKinds = snap.lineKinds
	m.diagnostics = snap.diagnostics
	m.highlighter = snap.highlighter
	m.gutterWidth = snap.gutterWidth
	m.collapsed = append([]foldSpan(nil), snap.collapsed...)
	m.invalidateFolds()
	m.bufferID = bufferID
	m.pendingBufferID = bufferID
	m.path = path
	m.mouseDragging = false
	m.mouseDragEdge = 0
	m.dragScrolling = false
	m.completion.hide()
	m.quickfix.hide()
	m.visualRowCache = nil
	m.chunkCache = nil
	m.wrapCacheGen = 0
	m.wrapCacheWidth = 0
	m.wrapCacheFolds = 0
}

// Path returns the path of the currently loaded file.
func (m Model) Path() string { return m.path }

// SetPath updates the path of the currently loaded file without reloading it.
// Used when the file is renamed on disk (sidebar drag/drop) so the buffer keeps
// its content, edits, and undo history while saving to the new location.
func (m *Model) SetPath(path string) {
	m.path = path
	m.pendingBufferID = m.bufferID
}

// Content returns the full text content of the current buffer, or an empty
// string when no buffer is loaded.
func (m Model) Content() string {
	if m.buf == nil {
		return ""
	}
	return m.buf.String()
}

// SelectedText returns the active selection, if any.
func (m Model) SelectedText() string {
	if m.buf == nil {
		return ""
	}
	return m.selectedText()
}

// BufferID returns the buffer ID of the currently loaded file.
func (m Model) BufferID() int { return m.bufferID }

// IsDraggingSelection reports whether a mouse selection drag is in flight. The
// app uses this to keep routing motion and release events to the editor even
// when the pointer is dragged over the tab bar, breadcrumbs, or status bar.
func (m Model) IsDraggingSelection() bool { return m.mouseDragging }

// DiagnosticAtCursor returns the diagnostic covering the cursor position (or
// ending right at it, so ctrl+. on the word boundary still works).
func (m Model) DiagnosticAtCursor() (messages.Diagnostic, bool) {
	if d, ok := m.diagnosticAtCursor(); ok {
		return d, true
	}
	return messages.Diagnostic{}, false
}

func (m Model) diagnosticAtCursor() (messages.Diagnostic, bool) {
	if m.buf == nil {
		return messages.Diagnostic{}, false
	}
	if d := m.diagnosticAt(m.cursor.line, m.cursor.col); d != nil {
		return *d, true
	}
	if m.cursor.col > 0 {
		if d := m.diagnosticAt(m.cursor.line, m.cursor.col-1); d != nil {
			return *d, true
		}
	}
	return messages.Diagnostic{}, false
}

// BufferGeneration returns the active buffer's edit generation.
func (m Model) BufferGeneration() int {
	if m.buf == nil {
		return 0
	}
	return m.buf.Generation()
}

// handleKey routes all key events to the appropriate handler.
func (m Model) handleKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	m.hover.hide()
	if m.cannotDisplayFile() {
		return m, nil
	}
	m.definitionLink.hide()
	// Capture the modified state before handling the key.
	// Defaults to false when no buffer is loaded; emitModified() also
	// guards against nil buf, so the two nil-checks are consistent.
	preModified := false
	if m.buf != nil {
		preModified = m.buf.Modified()
	}

	if m.completion.visible {
		switch msg.String() {
		case "up":
			m.completion.moveUp()
			return m, nil
		case "down":
			m.completion.moveDown()
			return m, nil
		case "tab", "enter":
			if item := m.completion.accept(); item != nil {
				m.applyCompletion(*item)
				m.reparseSyntax()
				m.clampViewport()
				if m.buf != nil && m.buf.Modified() != preModified {
					return m, m.emitModified()
				}
			}
			return m, nil
		case "escape":
			m.completion.hide()
			return m, nil
		default:
			m.completion.hide()
		}
	}

	if m.quickfix.visible {
		switch msg.String() {
		case "up":
			m.quickfix.moveUp()
			return m, nil
		case "down":
			m.quickfix.moveDown()
			return m, nil
		case "enter":
			if action := m.quickfix.accept(); action != nil {
				if m.applyQuickFix(*action) && m.buf != nil && m.buf.Modified() != preModified {
					return m, m.emitModified()
				}
			}
			return m, nil
		case "esc", "escape":
			m.quickfix.hide()
			return m, nil
		default:
			m.quickfix.hide()
		}
	}

	requestCompletion := false

	// Handle Super (Cmd) key combinations for copy/cut/paste/select-all and arrow jumps.
	if msg.Mod.Contains(tea.ModSuper) {
		switch msg.Code {
		case 'c':
			if text := m.selectedText(); text != "" {
				clipboard.Copy(text)
			}
			m.clampViewport()
			return m, nil
		case 'x':
			if text := m.selectedText(); text != "" {
				clipboard.Copy(text)
				m.deleteSelection()
			}
			m.reparseSyntax()
			m.clampViewport()
			if m.buf != nil && m.buf.Modified() != preModified {
				return m, m.emitModified()
			}
			return m, nil
		case 'v':
			text := normalizePasteText(clipboard.Paste())
			if text != "" {
				if _, _, active := m.selectionRange(); active {
					m.deleteSelection()
				}
				offset := m.cursorOffset()
				m.buf.Insert(offset, text)
				lines := strings.Split(text, "\n")
				if len(lines) == 1 {
					m.cursor.col += len(text)
				} else {
					m.cursor.line += len(lines) - 1
					m.cursor.col = len(lines[len(lines)-1])
				}
				m.preferredCol = m.cursor.col
				m.recomputeGutterWidth()
			}
			m.reparseSyntax()
			m.clampViewport()
			if m.buf != nil && m.buf.Modified() != preModified {
				return m, m.emitModified()
			}
			return m, nil
		case 'a':
			anchor := cursorPos{line: 0, col: 0}
			m.selectionAnchor = &anchor
			lastLine := m.buf.LineCount() - 1
			if lastLine < 0 {
				lastLine = 0
			}
			m.cursor.line = lastLine
			m.cursor.col = m.lineContentLen(lastLine)
			m.preferredCol = m.cursor.col
			m.clampViewport()
			return m, nil
		}
		// Cmd+Arrow: line/document jump
		if msg.Mod.Contains(tea.ModShift) {
			switch msg.Code {
			case tea.KeyLeft:
				m.ensureAnchor()
				m.cursor.col = 0
				m.preferredCol = 0
				m.clampViewport()
				return m, nil
			case tea.KeyRight:
				m.ensureAnchor()
				m.cursor.col = m.lineContentLen(m.cursor.line)
				m.preferredCol = m.cursor.col
				m.clampViewport()
				return m, nil
			case tea.KeyUp:
				m.ensureAnchor()
				m.cursor = cursorPos{line: 0, col: 0}
				m.preferredCol = 0
				m.clampViewport()
				return m, nil
			case tea.KeyDown:
				m.ensureAnchor()
				lastLine := m.buf.LineCount() - 1
				if lastLine < 0 {
					lastLine = 0
				}
				m.cursor.line = lastLine
				m.cursor.col = m.lineContentLen(lastLine)
				m.preferredCol = m.cursor.col
				m.clampViewport()
				return m, nil
			}
		} else {
			switch msg.Code {
			case tea.KeyLeft:
				m.clearSelection()
				m.cursor.col = 0
				m.preferredCol = 0
				m.clampViewport()
				return m, nil
			case tea.KeyRight:
				m.clearSelection()
				m.cursor.col = m.lineContentLen(m.cursor.line)
				m.preferredCol = m.cursor.col
				m.clampViewport()
				return m, nil
			case tea.KeyUp:
				m.clearSelection()
				m.cursor = cursorPos{line: 0, col: 0}
				m.preferredCol = 0
				m.clampViewport()
				return m, nil
			case tea.KeyDown:
				m.clearSelection()
				lastLine := m.buf.LineCount() - 1
				if lastLine < 0 {
					lastLine = 0
				}
				m.cursor.line = lastLine
				m.cursor.col = m.lineContentLen(lastLine)
				m.preferredCol = m.cursor.col
				m.clampViewport()
				return m, nil
			}
		}
	}

	// Handle Alt (Option) + arrow: word movement.
	// Some terminals (Ghostty, macOS Terminal) send alt+b / alt+f (readline-style)
	// instead of alt+left / alt+right, so we match both variants.
	if msg.Mod.Contains(tea.ModAlt) {
		if msg.Mod.Contains(tea.ModShift) {
			switch msg.Code {
			case tea.KeyLeft:
				m.ensureAnchor()
				m.moveCursorWordLeft()
				m.clampViewport()
				return m, nil
			case tea.KeyRight:
				m.ensureAnchor()
				m.moveCursorWordRight()
				m.clampViewport()
				return m, nil
			}
		} else {
			switch msg.Code {
			case tea.KeyLeft, 'b':
				m.clearSelection()
				m.moveCursorWordLeft()
				m.clampViewport()
				return m, nil
			case tea.KeyRight, 'f':
				m.clearSelection()
				m.moveCursorWordRight()
				m.clampViewport()
				return m, nil
			case tea.KeyBackspace:
				m.deleteWordBackward()
				m.clampViewport()
				return m, nil
			}
		}
	}

	switch msg.String() {
	case "up":
		m.clearSelection()
		m.moveCursorUp(1)
	case "down":
		m.clearSelection()
		m.moveCursorDown(1)
	case "left":
		m.clearSelection()
		m.moveCursorLeft()
	case "right":
		m.clearSelection()
		m.moveCursorRight()
	case "home":
		m.clearSelection()
		m.cursor.col = 0
		m.preferredCol = 0
	case "end":
		m.clearSelection()
		m.cursor.col = m.lineContentLen(m.cursor.line)
		m.preferredCol = m.cursor.col
	case "ctrl+home":
		m.clearSelection()
		m.cursor = cursorPos{line: 0, col: 0}
		m.preferredCol = 0
	case "ctrl+end":
		m.clearSelection()
		lastLine := m.buf.LineCount() - 1
		if lastLine < 0 {
			lastLine = 0
		}
		m.cursor.line = lastLine
		m.cursor.col = m.lineContentLen(lastLine)
		m.preferredCol = m.cursor.col
	case "pgup":
		m.clearSelection()
		lines := m.viewHeight
		if lines < 1 {
			lines = 1
		}
		m.moveCursorUp(lines)
	case "pgdown":
		m.clearSelection()
		lines := m.viewHeight
		if lines < 1 {
			lines = 1
		}
		m.moveCursorDown(lines)

	// Shift+movement: extend selection
	case "shift+up":
		m.ensureAnchor()
		m.moveCursorUp(1)
	case "shift+down":
		m.ensureAnchor()
		m.moveCursorDown(1)
	case "shift+left":
		m.ensureAnchor()
		m.moveCursorLeft()
	case "shift+right":
		m.ensureAnchor()
		m.moveCursorRight()
	case "shift+home":
		m.ensureAnchor()
		m.cursor.col = 0
		m.preferredCol = 0
	case "shift+end":
		m.ensureAnchor()
		m.cursor.col = m.lineContentLen(m.cursor.line)
		m.preferredCol = m.cursor.col
	case "ctrl+shift+home":
		m.ensureAnchor()
		m.cursor = cursorPos{line: 0, col: 0}
		m.preferredCol = 0
	case "ctrl+shift+end":
		m.ensureAnchor()
		lastLine := m.buf.LineCount() - 1
		if lastLine < 0 {
			lastLine = 0
		}
		m.cursor.line = lastLine
		m.cursor.col = m.lineContentLen(lastLine)
		m.preferredCol = m.cursor.col
	case "ctrl+a":
		// Readline-style beginning-of-line (Ghostty sends \x01 for Cmd+Left).
		m.clearSelection()
		m.cursor.col = 0
		m.preferredCol = 0
	case "ctrl+e":
		// Readline-style end-of-line (useful when Cmd+Right is eaten by the terminal).
		m.clearSelection()
		m.cursor.col = m.lineContentLen(m.cursor.line)
		m.preferredCol = m.cursor.col
	case "ctrl+z":
		m.buf.Undo()
		m.clampCursor()
	case "ctrl+y":
		m.buf.Redo()
		m.clampCursor()
	case "ctrl+c":
		if text := m.selectedText(); text != "" {
			clipboard.Copy(text)
			// Selection stays active (VS Code behavior)
		}
	case "ctrl+x":
		if text := m.selectedText(); text != "" {
			clipboard.Copy(text)
			m.deleteSelection()
		}
	case "ctrl+v":
		text := normalizePasteText(clipboard.Paste())
		if text != "" {
			if _, _, active := m.selectionRange(); active {
				m.deleteSelection()
			}
			offset := m.cursorOffset()
			m.buf.Insert(offset, text)
			// Advance cursor past pasted text (handle multi-line paste).
			lines := strings.Split(text, "\n")
			if len(lines) == 1 {
				m.cursor.col += len(text)
			} else {
				m.cursor.line += len(lines) - 1
				m.cursor.col = len(lines[len(lines)-1])
			}
			m.preferredCol = m.cursor.col
			m.recomputeGutterWidth()
		}
	case "enter":
		if _, _, active := m.selectionRange(); active {
			m.deleteSelection()
		}
		m.insertNewline()
	case "backspace":
		if _, _, active := m.selectionRange(); active {
			m.deleteSelection()
		} else {
			m.deleteBackward()
		}
		requestCompletion = true
	case "delete":
		if _, _, active := m.selectionRange(); active {
			m.deleteSelection()
		} else {
			m.deleteForward()
		}
		requestCompletion = true
	case "tab":
		if _, _, active := m.selectionRange(); active {
			m.deleteSelection()
		}
		m.insertTab()
	case "shift+tab":
		m.dedent()
	case "ctrl+shift+i":
		// Format document (JSON pretty-print).
		if m.path == "" || m.buf == nil {
			return m, nil
		}
		ext := strings.ToLower(filepath.Ext(m.path))
		if ext == ".json" || ext == ".jsonc" {
			m.formatJSON()
			m.clampCursor()
		}
		m.reparseSyntax()
		m.clampViewport()
		if m.buf != nil && m.buf.Modified() != preModified {
			return m, m.emitModified()
		}
		return m, nil
	case "ctrl+s":
		saveCmd := m.save()
		if saveCmd == nil {
			return m, nil
		}
		// save() calls buf.MarkSaved() synchronously, so buf.Modified() is already
		// false by the time emitModified() is called here. Only batch a
		// Modified=false notification when the buffer was dirty before saving,
		// consistent with the preModified guard used throughout handleKey.
		if preModified {
			return m, tea.Batch(saveCmd, m.emitModified())
		}
		return m, saveCmd
	default:
		// Printable character input.
		if msg.Mod.Contains(tea.ModAlt) {
			break // don't insert alt-key combos as text
		}
		if len(msg.Text) > 0 {
			if _, _, active := m.selectionRange(); active {
				m.deleteSelection()
			}
			// Only insert printable runes — filter out escape sequences and control chars.
			var printable []rune
			for _, r := range []rune(msg.Text) {
				if unicode.IsPrint(r) {
					printable = append(printable, r)
				}
			}
			if len(printable) > 0 {
				m.insertRunes(printable)
				requestCompletion = !unicode.IsSpace(printable[len(printable)-1])
			}
		}
	}

	m.reparseSyntax()
	m.clampViewport()
	var modifiedCmd tea.Cmd
	if m.buf != nil && m.buf.Modified() != preModified {
		modifiedCmd = m.emitModified()
	}
	var completionCmd tea.Cmd
	if requestCompletion {
		completionCmd = m.requestCompletion()
	}
	switch {
	case modifiedCmd != nil && completionCmd != nil:
		return m, tea.Batch(modifiedCmd, completionCmd)
	case modifiedCmd != nil:
		return m, modifiedCmd
	default:
		return m, completionCmd
	}
}

// handleMouseClick handles left-click and multi-click positioning.
func (m Model) handleMouseClick(msg tea.MouseClickMsg) (tea.Model, tea.Cmd) {
	if m.cannotDisplayFile() {
		if msg.Button == tea.MouseLeft && m.openExternalButtonHit(msg.X, msg.Y) {
			path := m.path
			return m, func() tea.Msg {
				return messages.OpenExternalFileMsg{Path: path}
			}
		}
		return m, nil
	}
	switch msg.Button {
	case tea.MouseLeft:
		// A click on the fold indicator toggles the region instead of moving
		// the caret.
		if !msg.Mod.Contains(tea.ModCtrl) && m.foldCaretHit(msg.X, msg.Y) {
			if line, ok := m.foldCaretLine(msg.Y); ok && m.toggleFoldAt(line) {
				m.clampViewport()
				return m, nil
			}
		}
		clickLine, clickCol := m.screenToBuffer(msg.X, msg.Y)
		if msg.Mod.Contains(tea.ModCtrl) && msg.X >= m.gutterWidth {
			if m.definitionLink.contains(clickLine, clickCol) && m.definitionLink.targetPath != "" {
				result := messages.DefinitionResultMsg{
					BufferID: m.bufferID, SourceLine: clickLine, SourceCol: clickCol,
					Path: m.definitionLink.targetPath, Line: m.definitionLink.targetLine,
					Col: m.definitionLink.targetCol, Navigate: true,
				}
				return m, func() tea.Msg { return result }
			}
			bufferID, path := m.bufferID, m.path
			return m, func() tea.Msg {
				return messages.DefinitionRequestMsg{BufferID: bufferID, Path: path, Line: clickLine, Col: clickCol, Navigate: true}
			}
		}
		m.definitionLink.hide()
		newPos := cursorPos{line: clickLine, col: clickCol}

		// Multi-click detection
		const doubleClickMs = 500
		samePos := abs(newPos.col-m.lastClickPos.col) <= 1 && newPos.line == m.lastClickPos.line
		elapsed := time.Since(m.lastClickTime).Milliseconds()
		if samePos && elapsed < doubleClickMs {
			m.clickCount++
			if m.clickCount > 3 {
				m.clickCount = 3
			}
		} else {
			m.clickCount = 1
		}
		m.lastClickTime = time.Now()
		m.lastClickPos = newPos
		// A new press supersedes any drag state left behind by an earlier
		// gesture (for example a release that arrived outside the app).
		m.mouseDragEdge = 0
		m.dragScrolling = false

		switch m.clickCount {
		case 2: // double-click: select word
			m.cursor = newPos
			m.selectWordAt(newPos)
		case 3: // triple-click: select line
			anchor := cursorPos{line: newPos.line, col: 0}
			m.selectionAnchor = &anchor
			m.cursor = cursorPos{line: newPos.line, col: m.lineContentLen(newPos.line)}
			m.preferredCol = m.cursor.col
		default: // single click
			m.cursor = newPos
			m.preferredCol = newPos.col
			if m.wrapMode {
				// Remember the visual column within the wrapped chunk rather
				// than the raw byte offset, so vertical moves and wheel
				// scrolling keep the cursor at the clicked column.
				if chunks := m.lineChunks(newPos.line); len(chunks) > 0 {
					if start := chunks[chunkContaining(chunks, newPos.col)]; newPos.col >= start {
						m.preferredCol = newPos.col - start
					}
				}
			}
			m.clearSelection()
			m.mouseDragAnchor = newPos
			m.mouseDragging = true
		}
	}
	m.clampViewport()
	return m, nil
}

// handleMouseMotion handles mouse drag for selection and the diagnostic
// hover tooltip.
func (m Model) handleMouseMotion(msg tea.MouseMotionMsg) (tea.Model, tea.Cmd) {
	if m.cannotDisplayFile() {
		return m, nil
	}
	if msg.Mod.Contains(tea.ModCtrl) {
		// Ctrl-hover drives the definition link; hide the diagnostic tooltip.
		m.hover.hide()
	} else if !m.mouseDragging && msg.X >= m.gutterWidth {
		// Show harper's (or any LSP's) diagnostic message when hovering a
		// diagnostic span.
		line, col := m.screenToBuffer(msg.X, msg.Y)
		if diag := m.diagnosticAt(line, col); diag != nil {
			m.hoverX, m.hoverY = msg.X, msg.Y
			contents := diag.Message
			if diag.Source != "" {
				contents = diag.Source + ": " + contents
			}
			m.hover.show(contents)
		} else {
			m.hover.hide()
		}
	}
	if msg.Mod.Contains(tea.ModCtrl) && !m.mouseDragging && msg.X >= m.gutterWidth {
		line, col := m.screenToBuffer(msg.X, msg.Y)
		start, end, ok := m.wordRangeAt(line, col)
		if !ok {
			m.definitionLink.hide()
			return m, nil
		}
		if m.definitionLink.line == line && m.definitionLink.start == start &&
			m.definitionLink.end == end && (m.definitionLink.pending || m.definitionLink.visible) {
			return m, nil
		}
		m.definitionLink = definitionLinkState{line: line, start: start, end: end, sourceCol: col, pending: true}
		bufferID, path := m.bufferID, m.path
		return m, func() tea.Msg {
			return messages.DefinitionRequestMsg{BufferID: bufferID, Path: path, Line: line, Col: col}
		}
	}
	m.definitionLink.hide()
	if msg.Button == tea.MouseLeft && m.mouseDragging {
		// A drag selects to the nearest visible row, never to a buffer line
		// extrapolated from a pointer that left the viewport: the viewport
		// edge is what follows the pointer instead (see dragScrollTickMsg).
		m.mouseDragEdge = m.dragEdgeFor(msg.Y)
		m.mouseDragX = msg.X
		m.mouseDragPointerY = msg.Y
		m.extendDragSelection(msg.X, m.clampDragY(msg.Y))
		var cmd tea.Cmd
		if m.mouseDragEdge != 0 && !m.dragScrolling && m.dragScrollPossible(msg.Y) {
			m.dragScrolling = true
			cmd = dragScrollTick()
		}
		m.clampViewport()
		return m, cmd
	}
	m.clampViewport()
	return m, nil
}

// dragEdgeFor reports where the pointer sits relative to the viewport while a
// selection drag is in flight: -1 on the top row (or above it), +1 on the
// bottom row (or below it), 0 in between. The visible first and last rows count
// as edges so auto-scroll works from inside the text area; requiring the pointer
// to leave the editor made the top edge unreachable and the bottom edge depend
// on stray motion events over the status bar.
func (m *Model) dragEdgeFor(y int) int {
	if m.viewHeight <= 0 {
		return 0
	}
	switch {
	case y <= 0:
		return -1
	case y >= m.viewHeight-1:
		return 1
	default:
		return 0
	}
}

// dragScrollPossible reports whether the viewport can still move in the drag
// direction, so a drag at the start or end of the buffer does not keep arming
// a loop that cannot advance.
func (m *Model) dragScrollPossible(pointerY int) bool {
	return m.canScrollViewportForDrag(m.dragEdgeFor(pointerY))
}

// canScrollViewportForDrag reports whether the viewport can move one row in
// direction dir without leaving the buffer.
func (m *Model) canScrollViewportForDrag(dir int) bool {
	if m.buf == nil || m.buf.LineCount() == 0 {
		return false
	}
	m.ensureWrapCache()
	topRow := m.visualRowFromTop(m.viewportTop)
	if dir > 0 {
		// Never scroll past the last row: the bottom row keeps showing it.
		return topRow < m.totalRows()-m.viewHeight
	}
	return topRow > 0
}

// dragEdgeStep returns how many lines one auto-scroll tick should advance. The
// step grows as the pointer is held further past the edge, so a small overshoot
// scrolls gently and a large one moves faster.
func (m *Model) dragEdgeStep() int {
	distance := 0
	if m.mouseDragEdge > 0 {
		distance = m.mouseDragPointerY - (m.viewHeight - 1)
	} else if m.mouseDragEdge < 0 {
		distance = -m.mouseDragPointerY
	}
	if distance < 0 {
		distance = 0
	}
	step := 1 + distance/4
	if step > 4 {
		step = 4
	}
	return step
}

// clampDragY pins a pointer row to the visible viewport rows so a drag target
// never depends on how far past the edge the pointer travelled.
func (m *Model) clampDragY(y int) int {
	if y < 0 {
		return 0
	}
	if m.viewHeight > 0 && y > m.viewHeight-1 {
		return m.viewHeight - 1
	}
	return y
}

// extendDragSelection moves the selection head to the buffer position under
// (x, y) while keeping the anchor fixed at the press position.
func (m *Model) extendDragSelection(x, y int) {
	dragLine, dragCol := m.screenToBuffer(x, y)
	m.cursor = cursorPos{line: dragLine, col: dragCol}
	m.preferredCol = dragCol
	anchor := m.mouseDragAnchor
	m.selectionAnchor = &anchor
}

// handleDragScrollTick advances the viewport in the direction the pointer is
// held at the edge and extends the selection with it, so a drag at the top or
// bottom keeps selecting new lines while the button is held — without needing
// further motion events, and without stalling on a clamped line or scrolling
// the content out from under the selection.
func (m Model) handleDragScrollTick() (tea.Model, tea.Cmd) {
	if !m.mouseDragging || m.mouseDragEdge == 0 {
		m.dragScrolling = false
		return m, nil
	}
	if m.scrollViewportForDrag(m.mouseDragEdge, m.dragEdgeStep()) == 0 {
		// At the top or bottom of the buffer: stop ticking, but keep the
		// selection pinned to the edge row it reached.
		m.dragScrolling = false
		return m, nil
	}
	// The viewport moved, so the edge row now maps to a fresh line.
	m.extendDragSelection(m.mouseDragX, m.mouseDragEdgeTargetY())
	m.clampViewport()
	return m, dragScrollTick()
}

// mouseDragEdgeTargetY returns the pointer row that maps to the scrolled edge
// row after the viewport moved: the bottom row when scrolling down, the top row
// when scrolling up.
func (m *Model) mouseDragEdgeTargetY() int {
	if m.mouseDragEdge > 0 {
		if m.viewHeight > 0 {
			return m.viewHeight - 1
		}
		return 0
	}
	return 0
}

// scrollViewportForDrag scrolls the viewport up to maxRows in direction dir and
// returns how many rows it actually moved. Unlike a cursor move it does not
// touch the cursor, so the caller decides where the selection head lands.
func (m *Model) scrollViewportForDrag(dir, maxRows int) int {
	if maxRows < 1 {
		maxRows = 1
	}
	moved := 0
	for ; moved < maxRows && m.canScrollViewportForDrag(dir); moved++ {
		m.viewportTop = m.lineAtRow(m.visualRowFromTop(m.viewportTop) + dir)
	}
	return moved
}

// handleMouseRelease handles mouse button release.
func (m Model) handleMouseRelease(msg tea.MouseReleaseMsg) (tea.Model, tea.Cmd) {
	if m.cannotDisplayFile() {
		return m, nil
	}
	if msg.Button == tea.MouseLeft && m.mouseDragging {
		m.mouseDragging = false
		m.mouseDragEdge = 0
		m.dragScrolling = false
		// If cursor didn't move from press position, clear the selection.
		if m.selectionAnchor != nil && *m.selectionAnchor == m.cursor {
			m.clearSelection()
		}
	}
	m.clampViewport()
	return m, nil
}

// horizontalScrollStep is the number of display columns scrolled per
// horizontal wheel notch or shift+wheel event.
const horizontalScrollStep = 8

// handleMouseWheel handles scroll wheel events. Plain vertical wheel moves the
// cursor; horizontal wheel (and shift+vertical wheel) scroll the viewport
// sideways in non-wrap mode without moving the cursor.
func (m Model) handleMouseWheel(msg tea.MouseWheelMsg) (tea.Model, tea.Cmd) {
	if m.cannotDisplayFile() {
		return m, nil
	}
	shift := msg.Mod.Contains(tea.ModShift)
	switch msg.Button {
	case tea.MouseWheelLeft:
		m.scrollHorizontal(-horizontalScrollStep)
		return m, nil
	case tea.MouseWheelRight:
		m.scrollHorizontal(horizontalScrollStep)
		return m, nil
	case tea.MouseWheelUp:
		if shift && !m.wrapMode {
			m.scrollHorizontal(-horizontalScrollStep)
			return m, nil
		}
		m.moveCursorUp(1)
	case tea.MouseWheelDown:
		if shift && !m.wrapMode {
			m.scrollHorizontal(horizontalScrollStep)
			return m, nil
		}
		m.moveCursorDown(1)
	}
	m.clampViewport()
	return m, nil
}

// ── Cursor movement ──────────────────────────────────────────────────────────

func (m *Model) moveCursorUp(n int) {
	m.ensureFolds()
	currentRow := m.visualRowOfCursor()
	if m.wrapMode {
		targetRow := currentRow - n
		if targetRow < 0 {
			targetRow = 0
		}
		bufLine, chunkStart := m.bufPosFromVisualRow(targetRow)
		chunks := m.lineChunks(bufLine)
		chunkIdx := chunkContaining(chunks, chunkStart)
		lineLen := m.lineContentLen(bufLine)
		chunkEnd := lineLen
		if chunkIdx+1 < len(chunks) {
			chunkEnd = chunks[chunkIdx+1]
		}
		targetCol := chunkStart + m.preferredCol
		if targetCol >= chunkEnd {
			targetCol = chunkEnd
			// The chunk end is also the next chunk's start. Land just inside
			// this chunk so the cursor's visual row actually changes; landing
			// on the boundary pins the cursor there and vertical scrolling
			// stalls (the boundary always maps to the next chunk's row).
			if chunkIdx+1 < len(chunks) && targetCol > chunkStart {
				targetCol--
			}
		}
		m.cursor.line = bufLine
		m.cursor.col = targetCol
		return
	}
	if m.cursor.line == 0 {
		m.cursor.col = 0
		m.preferredCol = 0
		return
	}
	targetRow := currentRow - n
	if targetRow < 0 {
		targetRow = 0
	}
	line := m.lineAtRow(targetRow)
	m.cursor.line = line
	m.cursor.col = m.clampCol(line, m.preferredCol)
}

func (m *Model) moveCursorDown(n int) {
	m.ensureFolds()
	currentRow := m.visualRowOfCursor()
	if m.wrapMode {
		targetRow := currentRow + n
		lineCount := m.buf.LineCount()
		maxRow := m.visualRowFromTop(lineCount) - 1
		if maxRow < 0 {
			maxRow = 0
		}
		if targetRow > maxRow {
			targetRow = maxRow
		}
		bufLine, chunkStart := m.bufPosFromVisualRow(targetRow)
		chunks := m.lineChunks(bufLine)
		chunkIdx := chunkContaining(chunks, chunkStart)
		lineLen := m.lineContentLen(bufLine)
		chunkEnd := lineLen
		if chunkIdx+1 < len(chunks) {
			chunkEnd = chunks[chunkIdx+1]
		}
		targetCol := chunkStart + m.preferredCol
		if targetCol >= chunkEnd {
			targetCol = chunkEnd
			// Keep the cursor inside this chunk (see moveCursorUp): the chunk
			// end is the next chunk's start and would not move the visual row.
			if chunkIdx+1 < len(chunks) && targetCol > chunkStart {
				targetCol--
			}
		}
		m.cursor.line = bufLine
		m.cursor.col = targetCol
		return
	}
	maxRow := m.totalRows() - 1
	if maxRow < 0 {
		maxRow = 0
	}
	if currentRow >= maxRow {
		m.cursor.col = m.lineContentLen(m.cursor.line)
		m.preferredCol = m.cursor.col
		return
	}
	targetRow := currentRow + n
	if targetRow > maxRow {
		targetRow = maxRow
	}
	line := m.lineAtRow(targetRow)
	m.cursor.line = line
	m.cursor.col = m.clampCol(line, m.preferredCol)
}

func (m *Model) moveCursorLeft() {
	m.clampCursorCol()
	if m.cursor.col > 0 {
		line := m.buf.LineAt(m.cursor.line)
		// Step back one rune.
		sub := line[:m.cursor.col]
		_, size := utf8.DecodeLastRuneInString(sub)
		m.cursor.col -= size
	} else if prev, ok := m.prevVisibleLine(m.cursor.line); ok {
		m.cursor.line = prev
		m.cursor.col = m.lineContentLen(m.cursor.line)
	}
	if m.wrapMode {
		chunks := m.lineChunks(m.cursor.line)
		m.preferredCol = m.cursor.col - chunks[chunkContaining(chunks, m.cursor.col)]
	} else {
		m.preferredCol = m.cursor.col
	}
}

func (m *Model) moveCursorRight() {
	m.clampCursorCol()
	lineLen := m.lineContentLen(m.cursor.line)
	if m.cursor.col < lineLen {
		line := m.buf.LineAt(m.cursor.line)
		_, size := utf8.DecodeRuneInString(line[m.cursor.col:])
		m.cursor.col += size
	} else {
		if next, ok := m.nextVisibleLine(m.cursor.line); ok {
			m.cursor.line = next
			m.cursor.col = 0
		}
	}
	if m.wrapMode {
		chunks := m.lineChunks(m.cursor.line)
		m.preferredCol = m.cursor.col - chunks[chunkContaining(chunks, m.cursor.col)]
	} else {
		m.preferredCol = m.cursor.col
	}
}

// moveCursorWordLeft moves left past non-word chars then past word chars.
func (m *Model) moveCursorWordLeft() {
	m.clampCursorCol()
	// First move left at least one character so we don't stay in place.
	if m.cursor.col == 0 {
		if prev, ok := m.prevVisibleLine(m.cursor.line); ok {
			m.cursor.line = prev
			m.cursor.col = m.lineContentLen(m.cursor.line)
		}
		m.preferredCol = m.cursor.col
		return
	}

	line := m.buf.LineAt(m.cursor.line)
	col := m.cursor.col

	// Skip trailing non-word chars.
	for col > 0 {
		r, size := utf8.DecodeLastRuneInString(line[:col])
		if isWordChar(r) {
			break
		}
		col -= size
	}
	// Skip word chars.
	for col > 0 {
		r, size := utf8.DecodeLastRuneInString(line[:col])
		if !isWordChar(r) {
			break
		}
		col -= size
	}
	m.cursor.col = col
	m.preferredCol = col
}

// moveCursorWordRight moves right past non-word chars then past word chars.
func (m *Model) moveCursorWordRight() {
	m.clampCursorCol()
	lineLen := m.lineContentLen(m.cursor.line)
	if m.cursor.col >= lineLen {
		if next, ok := m.nextVisibleLine(m.cursor.line); ok {
			m.cursor.line = next
			m.cursor.col = 0
		}
		m.preferredCol = m.cursor.col
		return
	}

	line := m.buf.LineAt(m.cursor.line)
	col := m.cursor.col

	// Skip leading non-word chars.
	for col < lineLen {
		r, size := utf8.DecodeRuneInString(line[col:])
		if isWordChar(r) {
			break
		}
		col += size
	}
	// Skip word chars.
	for col < lineLen {
		r, size := utf8.DecodeRuneInString(line[col:])
		if !isWordChar(r) {
			break
		}
		col += size
	}
	m.cursor.col = col
	m.preferredCol = col
}

// isWordChar returns true for letters, digits, and underscore.
func isWordChar(r rune) bool {
	return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r)
}

// ── Editing operations ───────────────────────────────────────────────────────

func (m *Model) insertRunes(runes []rune) {
	if len(runes) == 0 {
		return
	}
	offset := m.cursorOffset()
	text := string(runes)
	m.buf.Insert(offset, text)
	m.cursor.col += len(text)
	m.preferredCol = m.cursor.col
}

// insertNewline inserts a newline and auto-indents based on the current line's
// leading whitespace. In prose files it continues Markdown lists and
// blockquotes instead (see insertListNewline).
func (m *Model) insertNewline() {
	if m.cfg.Editor.AutoIndent && m.insertListNewline() {
		return
	}
	line := m.buf.LineAt(m.cursor.line)
	indent := ""
	if m.cfg.Editor.AutoIndent {
		indent = leadingWhitespace(line)
		// Don't over-indent if cursor is before the existing indent.
		if m.cursor.col < len(indent) {
			indent = indent[:m.cursor.col]
		}
	}
	offset := m.cursorOffset()
	text := "\n" + indent
	m.buf.Insert(offset, text)
	m.cursor.line++
	m.cursor.col = len(indent)
	m.preferredCol = m.cursor.col
	m.recomputeGutterWidth()
}

// insertTab inserts spaces equal to tab width.
func (m *Model) insertTab() {
	tabWidth := m.cfg.Editor.TabWidth
	if tabWidth <= 0 {
		tabWidth = 4
	}
	spaces := strings.Repeat(" ", tabWidth)
	offset := m.cursorOffset()
	m.buf.Insert(offset, spaces)
	m.cursor.col += tabWidth
	m.preferredCol = m.cursor.col
}

func (m Model) requestCompletion() tea.Cmd {
	if m.path == "" || m.bufferID == 0 || m.buf == nil {
		return nil
	}
	bufferID := m.bufferID
	path := m.path
	line := m.cursor.line
	col := m.cursor.col
	generation := m.buf.Generation()
	return func() tea.Msg {
		return messages.CompletionRequestMsg{
			BufferID:   bufferID,
			Generation: generation,
			Path:       path,
			Line:       line,
			Col:        col,
		}
	}
}

func (m *Model) applyCompletion(item messages.CompletionItem) {
	if m.buf == nil {
		return
	}

	text := item.InsertText
	if item.TextEdit != nil {
		text = item.TextEdit.NewText
	} else if text == "" {
		text = item.Label
	}
	cursorInText := len(text)
	if item.InsertTextFormat == 2 { // LSP InsertTextFormat.Snippet
		text, cursorInText = expandCompletionSnippet(text)
	}

	startLine, startCol := m.cursor.line, m.cursor.col
	endLine, endCol := m.cursor.line, m.cursor.col
	if edit := item.TextEdit; edit != nil &&
		edit.Line >= 0 && edit.Line < m.buf.LineCount() &&
		edit.EndLine >= edit.Line && edit.EndLine < m.buf.LineCount() {
		startLine = edit.Line
		startCol = utf16ColToByte(m.lineContent(startLine), edit.Col)
		endLine = edit.EndLine
		endCol = utf16ColToByte(m.lineContent(endLine), edit.EndCol)
	} else {
		line := m.lineContent(m.cursor.line)
		if startCol > len(line) {
			startCol = len(line)
		}
		for startCol > 0 {
			r, size := utf8.DecodeLastRuneInString(line[:startCol])
			if !isWordChar(r) {
				break
			}
			startCol -= size
		}
	}

	startOffset := m.buf.OffsetForLine(startLine) + startCol
	endOffset := m.buf.OffsetForLine(endLine) + endCol
	if endOffset < startOffset {
		return
	}
	m.buf.Replace(startOffset, endOffset, text)
	m.cursor.line, m.cursor.col = m.buf.LineColForOffset(startOffset + cursorInText)
	m.preferredCol = m.cursor.col
	m.clearSelection()
	m.recomputeGutterWidth()
}

// dedent removes up to tabWidth leading spaces from the current line.
func (m *Model) dedent() {
	tabWidth := m.cfg.Editor.TabWidth
	if tabWidth <= 0 {
		tabWidth = 4
	}
	line := m.buf.LineAt(m.cursor.line)
	toRemove := 0
	for toRemove < tabWidth && toRemove < len(line) && line[toRemove] == ' ' {
		toRemove++
	}
	if toRemove == 0 {
		return
	}
	lineStart := m.buf.OffsetForLine(m.cursor.line)
	m.buf.Delete(lineStart, lineStart+toRemove)
	m.cursor.col -= toRemove
	if m.cursor.col < 0 {
		m.cursor.col = 0
	}
	m.preferredCol = m.cursor.col
}

// deleteBackward deletes the rune immediately before the cursor (or the preceding newline).
func (m *Model) deleteBackward() {
	m.clampCursorCol()
	if m.cursor.col > 0 {
		line := m.buf.LineAt(m.cursor.line)
		_, size := utf8.DecodeLastRuneInString(line[:m.cursor.col])
		offset := m.cursorOffset()
		m.buf.Delete(offset-size, offset)
		m.cursor.col -= size
	} else if m.cursor.line > 0 {
		// Delete the newline at the end of the previous line.
		prevLineLen := m.lineContentLen(m.cursor.line - 1)
		offset := m.cursorOffset()
		m.buf.Delete(offset-1, offset) // delete the \n
		m.cursor.line--
		m.cursor.col = prevLineLen
		m.recomputeGutterWidth()
	}
	m.preferredCol = m.cursor.col
}

// deleteWordBackward deletes from the cursor back to the start of the previous word.
// If a selection is active, it deletes the selection instead (consistent with deleteBackward).
// Word boundary follows isWordChar: letters, digits, underscore.
// At col 0 on a non-first line, deletes the preceding newline (joins lines).
func (m *Model) deleteWordBackward() {
	m.clampCursorCol()
	if _, _, active := m.selectionRange(); active {
		m.deleteSelection()
		return
	}
	if m.cursor.col == 0 {
		if m.cursor.line == 0 {
			return // at buffer start, nothing to delete
		}
		// Join with previous line by deleting the preceding newline.
		prevLineLen := m.lineContentLen(m.cursor.line - 1)
		offset := m.cursorOffset()
		m.buf.Delete(offset-1, offset)
		m.cursor.line--
		m.cursor.col = prevLineLen
		m.recomputeGutterWidth()
		m.preferredCol = m.cursor.col
		return
	}
	// Compute start of word to delete.
	line := m.buf.LineAt(m.cursor.line)
	col := m.cursor.col
	// Skip trailing non-word chars.
	for col > 0 {
		r, size := utf8.DecodeLastRuneInString(line[:col])
		if isWordChar(r) {
			break
		}
		col -= size
	}
	// Skip word chars.
	for col > 0 {
		r, size := utf8.DecodeLastRuneInString(line[:col])
		if !isWordChar(r) {
			break
		}
		col -= size
	}
	end := m.cursorOffset()
	start := m.buf.OffsetForLine(m.cursor.line) + col
	m.buf.Delete(start, end)
	m.cursor.col = col
	m.preferredCol = col
}

// deleteForward deletes the rune immediately after the cursor (or the following newline).
func (m *Model) deleteForward() {
	m.clampCursorCol()
	lineLen := m.lineContentLen(m.cursor.line)
	if m.cursor.col < lineLen {
		line := m.buf.LineAt(m.cursor.line)
		_, size := utf8.DecodeRuneInString(line[m.cursor.col:])
		offset := m.cursorOffset()
		m.buf.Delete(offset, offset+size)
	} else {
		// Delete the newline (joining with the next line).
		lastLine := m.buf.LineCount() - 1
		if m.cursor.line < lastLine {
			offset := m.cursorOffset()
			m.buf.Delete(offset, offset+1) // delete \n
			m.recomputeGutterWidth()
		}
	}
}

// save writes the current buffer to disk, applying the configured
// trailing-whitespace trim and final-newline insertion. Used for explicit saves
// (ctrl+s and save-on-quit).
func (m *Model) save() tea.Cmd {
	return m.saveInternal(true)
}

// saveVerbatim writes the current buffer to disk exactly as-is. Background
// auto-save persistence must never rewrite the user's content, so trailing
// spaces and a missing final newline are preserved (issue #56).
func (m *Model) saveVerbatim() tea.Cmd {
	return m.saveInternal(false)
}

func (m *Model) saveInternal(applyTransforms bool) tea.Cmd {
	if m.path == "" || m.buf == nil || m.cannotDisplayFile() {
		return nil
	}
	content := m.buf.String()

	if applyTransforms {
		if m.cfg.Editor.TrimTrailingWhitespaceOnSave {
			content = trimTrailingWhitespace(content)
		}
		if m.cfg.Editor.InsertFinalNewlineOnSave {
			if !strings.HasSuffix(content, "\n") {
				content += "\n"
			}
		}
	}

	path := m.path
	bufferID := m.bufferID

	// Sync the buffer to the trimmed/finalized content.
	if content != m.buf.String() {
		m.buf = buffer.NewEditBuffer(content)
		// The trimmed/final-newline-normalized content can be shorter than the
		// current line, leaving a stale cursor.col that would panic on the next
		// edit (slice bounds out of range). Clamp the cursor back in bounds.
		m.clampCursor()
	}
	m.buf.MarkSaved()

	return tea.Batch(
		func() tea.Msg { return messages.FileSavingMsg{BufferID: bufferID, Path: path} },
		func() tea.Msg {
			if err := os.WriteFile(path, []byte(content), 0644); err != nil {
				return messages.FileSaveFailedMsg{BufferID: bufferID, Path: path, Err: err}
			}
			return messages.FileSavedMsg{BufferID: bufferID, Path: path}
		},
	)
}

func (m Model) cannotDisplayFile() bool {
	return m.binaryFile || m.loadError != ""
}

func (m Model) unavailableFileRows() ([]string, int) {
	if m.viewHeight <= 1 {
		return []string{m.openExternalButtonLabel()}, 0
	}

	title := "Unable to open file"
	if m.binaryFile {
		title = "Binary file \u2014 cannot display"
	}

	name := filepath.Base(m.path)
	if name == "." || name == string(filepath.Separator) {
		name = m.path
	}

	rows := []string{title}
	if name != "" && m.viewHeight >= 4 {
		rows = append(rows, name)
	}
	if m.loadError != "" && m.viewHeight >= 5 {
		rows = append(rows, fitPlainText(m.loadError, m.viewWidth))
	}
	if m.viewHeight >= len(rows)+2 {
		rows = append(rows, "")
	}
	buttonIndex := len(rows)
	rows = append(rows, m.openExternalButtonLabel())
	return rows, buttonIndex
}

func (m Model) openExternalButtonLabel() string {
	if lipgloss.Width(openExternalButtonText) <= m.viewWidth {
		return openExternalButtonText
	}
	if lipgloss.Width(openExternalCompactButtonText) <= m.viewWidth {
		return openExternalCompactButtonText
	}
	return fitPlainText(openExternalCompactButtonText, m.viewWidth)
}

func (m Model) openExternalButtonBounds() (x, y, w int, ok bool) {
	if !m.cannotDisplayFile() || m.path == "" || m.viewWidth <= 0 || m.viewHeight <= 0 {
		return 0, 0, 0, false
	}

	rows, buttonIndex := m.unavailableFileRows()
	if buttonIndex < 0 || buttonIndex >= len(rows) {
		return 0, 0, 0, false
	}

	label := rows[buttonIndex]
	w = lipgloss.Width(label)
	if w <= 0 || w > m.viewWidth {
		return 0, 0, 0, false
	}

	startY := (m.viewHeight - len(rows)) / 2
	if startY < 0 {
		startY = 0
	}
	y = startY + buttonIndex
	if y < 0 || y >= m.viewHeight {
		return 0, 0, 0, false
	}

	x = (m.viewWidth - w) / 2
	return x, y, w, true
}

func (m Model) openExternalButtonHit(x, y int) bool {
	btnX, btnY, btnW, ok := m.openExternalButtonBounds()
	return ok && y == btnY && x >= btnX && x < btnX+btnW
}

func (m Model) unavailableFileView() tea.View {
	bgColor := lipgloss.Color(m.uiColor("background", ""))
	fg := m.uiColor("foreground", "")
	fgColor := lipgloss.Color(fg)
	mutedColor := lipgloss.Color(m.uiColor("breadcrumbs_fg", fg))
	buttonBG := m.uiColor("completion_selected", m.uiColor("selection", m.uiColor("line_highlight", "")))
	buttonFG := m.uiColor("completion_fg", fg)

	baseStyle := lipgloss.NewStyle().
		Background(bgColor).
		Foreground(fgColor).
		Width(m.viewWidth)
	padStyle := lipgloss.NewStyle().
		Background(bgColor).
		Foreground(fgColor)
	messageStyle := baseStyle.Copy().
		Foreground(mutedColor).
		Align(lipgloss.Center)
	buttonStyle := lipgloss.NewStyle().
		Background(lipgloss.Color(buttonBG)).
		Foreground(lipgloss.Color(buttonFG))

	rows, buttonIndex := m.unavailableFileRows()
	startY := (m.viewHeight - len(rows)) / 2
	if startY < 0 {
		startY = 0
	}

	var sb strings.Builder
	for row := 0; row < m.viewHeight; row++ {
		contentIndex := row - startY
		if contentIndex >= 0 && contentIndex < len(rows) {
			line := rows[contentIndex]
			if contentIndex == buttonIndex {
				rendered := buttonStyle.Render(line)
				width := lipgloss.Width(rendered)
				leftPad := (m.viewWidth - width) / 2
				if leftPad < 0 {
					leftPad = 0
				}
				rightPad := m.viewWidth - leftPad - width
				if rightPad < 0 {
					rightPad = 0
				}
				sb.WriteString(padStyle.Render(strings.Repeat(" ", leftPad)))
				sb.WriteString(rendered)
				sb.WriteString(padStyle.Render(strings.Repeat(" ", rightPad)))
			} else {
				sb.WriteString(messageStyle.Render(fitPlainText(line, m.viewWidth)))
			}
		} else {
			sb.WriteString(baseStyle.Render(""))
		}
		if row < m.viewHeight-1 {
			sb.WriteByte('\n')
		}
	}

	v := tea.NewView(sb.String())
	v.AltScreen = true
	v.MouseMode = tea.MouseModeAllMotion
	return v
}

func (m Model) uiColor(key, fallback string) string {
	if m.theme == nil {
		return fallback
	}
	if c := m.theme.UI(key); c != "" {
		return c
	}
	return fallback
}

func fitPlainText(s string, width int) string {
	if width <= 0 {
		return ""
	}
	if lipgloss.Width(s) <= width {
		return s
	}
	if width <= 3 {
		return strings.Repeat(".", width)
	}

	runes := []rune(s)
	for len(runes) > 0 && lipgloss.Width(string(runes))+3 > width {
		runes = runes[:len(runes)-1]
	}
	return string(runes) + "..."
}

// ── View ─────────────────────────────────────────────────────────────────────

// View renders the editor: gutter (line numbers + git diff bar) + content.
func (m Model) View() tea.View {
	if m.viewHeight == 0 || m.viewWidth == 0 {
		return tea.NewView("")
	}

	// Unavailable file — render centered message with an external-open action.
	if m.cannotDisplayFile() {
		return m.unavailableFileView()
	}

	bgColor := lipgloss.Color(m.theme.UI("background"))
	fgColor := lipgloss.Color(m.theme.UI("foreground"))

	// Empty state: no file is open.
	if m.path == "" {
		emptyStyle := lipgloss.NewStyle().
			Width(m.viewWidth).
			Height(m.viewHeight).
			Background(bgColor).
			Foreground(fgColor).
			Align(lipgloss.Center, lipgloss.Center)
		return tea.NewView(emptyStyle.Render("No file open\nOpen a file from the file tree"))
	}

	gutterFgStr := m.theme.UI("gutter_fg")
	var gutterFg color.Color
	if gutterFgStr != "" {
		gutterFg = lipgloss.Color(gutterFgStr)
	} else {
		gutterFg = lipgloss.Color(m.theme.UI("foreground"))
	}
	lineHighlight := lipgloss.Color(m.theme.UI("line_highlight"))
	gutterStyle := lipgloss.NewStyle().Background(bgColor).Foreground(gutterFg)

	lineCount := m.buf.LineCount()
	var sb strings.Builder

	m.ensureFolds()
	lineNumWidth := m.lineNumWidth()

	// Hoist fold-aware viewport boundaries outside the per-row loop so we don't
	// recompute O(n) values on every screen row. Hidden lines contribute zero
	// rows to the table, so a collapsed region is skipped entirely.
	topRow := m.visualRowFromTop(m.viewportTop)
	totalRows := m.visualRowFromTop(lineCount)

	for screenRow := 0; screenRow < m.viewHeight; screenRow++ {
		// Map screen row → (bufLine, wrapped chunk).
		var bufLine, chunkIndex int
		targetRow := topRow + screenRow
		if targetRow >= totalRows {
			bufLine = lineCount // past end of buffer — renders as blank row
			chunkIndex = 0
		} else {
			bl, chunkStart := m.bufPosFromVisualRow(targetRow)
			bufLine = bl
			if bufLine < lineCount {
				chunkIndex = chunkContaining(m.lineChunks(bufLine), chunkStart)
			}
		}

		// ── Gutter ──────────────────────────────────────────────────────────
		lineNumStr := ""
		diffBar := ""
		foldCell := m.renderFoldCell(-1)
		if bufLine < lineCount {
			if !m.wrapMode || chunkIndex == 0 {
				lineNumStr = fmt.Sprintf("%*d", lineNumWidth, bufLine+1)
				var kind messages.GitLineKind
				if bufLine < len(m.lineKinds) {
					kind = m.lineKinds[bufLine]
				}
				diffBar = gitDiffBar(kind, m.theme)
				foldCell = m.renderFoldCell(bufLine)
			} else {
				// Continuation row: blank line number.
				lineNumStr = strings.Repeat(" ", lineNumWidth)
				diffBar = gitDiffBar(messages.GitLineUnchanged, m.theme)
			}
		} else {
			lineNumStr = strings.Repeat(" ", lineNumWidth)
			diffBar = gitDiffBar(messages.GitLineUnchanged, m.theme)
		}

		gutter := gutterStyle.Render(lineNumStr+" ") + diffBar + foldCell + gutterStyle.Render(" ")

		// ── Content ─────────────────────────────────────────────────────────
		isCurrentLine := bufLine == m.cursor.line

		var lineContent string
		if bufLine < lineCount {
			raw := m.buf.LineAt(bufLine)
			if len(raw) > 0 && raw[len(raw)-1] == '\n' {
				raw = raw[:len(raw)-1]
			}
			if m.wrapMode {
				chunks := m.lineChunks(bufLine)
				chunkStart := chunks[chunkIndex]
				var chunkEnd int
				if chunkIndex+1 < len(chunks) {
					chunkEnd = chunks[chunkIndex+1]
				} else {
					chunkEnd = len(raw)
				}
				if chunkStart > len(raw) {
					chunkStart = len(raw)
				}
				if chunkEnd > len(raw) {
					chunkEnd = len(raw)
				}
				lineContent = raw[chunkStart:chunkEnd]
			} else {
				lineContent = raw
				if m.viewportLeft > 0 && len(lineContent) > m.viewportLeft {
					lineContent = lineContent[m.viewportLeft:]
				} else if m.viewportLeft > 0 {
					lineContent = ""
				}
			}
		}

		// Content width available (subtract gutter).
		contentWidth := m.viewWidth - m.gutterWidth
		if contentWidth < 0 {
			contentWidth = 0
		}
		// lineOffset is the raw line-relative byte index where lineContent starts.
		lineOffset := m.viewportLeft
		if m.wrapMode && bufLine < lineCount {
			lineOffset = m.lineChunks(bufLine)[chunkIndex]
		}
		// Selection ranges, like syntax spans and find ranges, are raw
		// line-relative byte offsets. Keep that coordinate system even when
		// rendering a wrapped chunk or a horizontally scrolled slice.
		lineSelRange := m.selectionRangeForLine(bufLine, lineOffset, lineOffset+len(lineContent))
		findRanges := m.findRangesForLineRange(bufLine, lineOffset, lineOffset+len(lineContent))
		diagRanges := m.diagRangesForLine(bufLine, lineOffset, lineOffset+len(lineContent))

		var renderedContent string
		if isCurrentLine && m.focused {
			renderedContent = m.renderHighlightedLine(bufLine, lineContent, lineHighlight, contentWidth, lineSelRange, lineOffset, findRanges, diagRanges)
		} else {
			renderedContent = m.renderHighlightedLine(bufLine, lineContent, bgColor, contentWidth, lineSelRange, lineOffset, findRanges, diagRanges)
		}

		if screenRow > 0 {
			sb.WriteByte('\n')
		}
		sb.WriteString(gutter)
		sb.WriteString(renderedContent)
	}

	content := sb.String()
	var cursorScreenX, cursorScreenY int
	cursorOnScreen := true
	if m.focused {
		if m.wrapMode {
			chunks := m.lineChunks(m.cursor.line)
			chunkIdx := chunkContaining(chunks, m.cursor.col)
			cursorScreenX = m.gutterWidth + m.visualWidthForLineRange(m.cursor.line, chunks[chunkIdx], m.cursor.col)
			topVR := m.visualRowFromTop(m.viewportTop)
			cursorScreenY = m.visualRowOfCursor() - topVR
		} else {
			// A manual horizontal scroll can leave the cursor outside the
			// viewport. Compute its real offset so it can be hidden instead of
			// being pinned to the gutter.
			line := m.lineContent(m.cursor.line)
			tabWidth := m.cfg.Editor.TabWidth
			contentWidth := m.viewWidth - m.gutterWidth
			if contentWidth < 1 {
				contentWidth = 1
			}
			if m.viewportLeft > len(line) {
				cursorOnScreen = false
			} else {
				offset := displayColumnAtByte(line, m.cursor.col, tabWidth) -
					displayColumnAtByte(line, m.viewportLeft, tabWidth)
				cursorOnScreen = offset >= 0 && offset < contentWidth
				cursorScreenX = m.gutterWidth + offset
			}
			cursorScreenY = m.visualRowOfCursor() - m.visualRowFromTop(m.viewportTop)
		}
		if m.completion.visible {
			menu := renderCompletion(m.completion, m.viewWidth, m.theme)
			content = overlayCompletion(content, menu, cursorScreenX, cursorScreenY, m.viewWidth, m.viewHeight)
		}
		if m.quickfix.visible {
			menu := renderQuickfix(m.quickfix, m.viewWidth, m.theme)
			content = overlayCompletion(content, menu, cursorScreenX, cursorScreenY, m.viewWidth, m.viewHeight)
		}
		if m.hover.visible && m.theme != nil {
			tooltip := renderHover(m.hover, m.hoverX, m.hoverY, m.viewHeight, m.theme)
			content = overlayHover(content, tooltip, m.hoverX, m.hoverY, m.viewWidth, m.viewHeight)
		}
	}

	v := tea.NewView(content)
	if m.focused && cursorOnScreen {
		v.Cursor = &tea.Cursor{
			Position: tea.Position{X: cursorScreenX, Y: cursorScreenY},
			Shape:    tea.CursorBar,
			Blink:    true,
		}
	}
	return v
}

// renderHighlightedLine renders a line with syntax highlighting applied.
// If padWidth > 0, pads the result to that width with the background color.
// selRange, if non-nil, is a [start, end) pair of raw line-relative byte offsets
// (before lineOffset adjustment) indicating the selected region.
// lineOffset is the raw line-relative byte index where `text` starts (normally m.viewportLeft).
// diagRanges are diagnostic spans in the same raw line-relative coordinate
// system; they are rendered as underlines in the severity's theme color.
func (m Model) renderHighlightedLine(bufLine int, text string, bg color.Color, padWidth int, selRange *[2]int, lineOffset int, findRanges []lineFindMatch, diagRanges []lineDiagRange) string {
	// Determine selection background.
	var selBg color.Color = lipgloss.Color("#45475a") // default
	if m.theme != nil {
		if s := m.theme.UI("selection"); s != "" {
			selBg = lipgloss.Color(s)
		}
	}

	matchBg := selBg
	currentBg := selBg
	var matchFg color.Color
	var currentFg color.Color
	if m.theme != nil {
		if s := m.theme.UI("search_match_bg"); s != "" {
			matchBg = lipgloss.Color(s)
		}
		if s := m.theme.UI("search_current_bg"); s != "" {
			currentBg = lipgloss.Color(s)
		}
		if s := m.theme.UI("search_match_fg"); s != "" {
			matchFg = lipgloss.Color(s)
		}
		if s := m.theme.UI("search_current_fg"); s != "" {
			currentFg = lipgloss.Color(s)
		}
	}

	var fgColor color.Color
	if m.theme != nil {
		fgColor = lipgloss.Color(m.theme.UI("foreground"))
	}
	baseStyle := lipgloss.NewStyle().Background(bg).Foreground(fgColor)

	// offset is the raw line-relative byte index where `text` starts.
	offset := lineOffset

	// bgAt returns the background for a raw line-relative byte position.
	bgAt := func(rawPos int) color.Color {
		for _, r := range findRanges {
			if rawPos >= r.start && rawPos < r.end {
				if r.current {
					return currentBg
				}
				return matchBg
			}
		}
		if selRange != nil && rawPos >= selRange[0] && rawPos < selRange[1] {
			return selBg
		}
		return bg
	}

	fgAt := func(rawPos int) color.Color {
		for _, r := range findRanges {
			if rawPos >= r.start && rawPos < r.end {
				if r.current {
					return currentFg
				}
				return matchFg
			}
		}
		return nil
	}

	// diagAt returns the severity of the diagnostic covering rawPos, or 0.
	diagAt := func(rawPos int) int {
		for _, r := range diagRanges {
			if rawPos >= r.start && rawPos < r.end {
				return r.severity
			}
		}
		return 0
	}

	// renderSegment renders textSlice (a substring of `text`) where segStart is
	// the raw line-relative byte offset of textSlice[0]. It splits the slice at
	// selection, find-match, and diagnostic boundaries so each sub-chunk gets
	// the right background and underline.
	renderSegment := func(textSlice string, segStart int, fgStyle lipgloss.Style) string {
		if len(textSlice) == 0 {
			return ""
		}
		type chunk struct {
			s   string
			bg  color.Color
			fg  color.Color
			sev int // diagnostic severity containing this chunk, 0 if none
		}
		var chunks []chunk
		pos := segStart
		remaining := textSlice
		segEnd := segStart + len(textSlice)
		for len(remaining) > 0 {
			nextBoundary := segEnd
			if selRange != nil {
				if selRange[0] > pos && selRange[0] < nextBoundary {
					nextBoundary = selRange[0]
				}
				if selRange[1] > pos && selRange[1] < nextBoundary {
					nextBoundary = selRange[1]
				}
			}
			for _, r := range findRanges {
				if r.start > pos && r.start < nextBoundary {
					nextBoundary = r.start
				}
				if r.end > pos && r.end < nextBoundary {
					nextBoundary = r.end
				}
			}
			for _, r := range diagRanges {
				if r.start > pos && r.start < nextBoundary {
					nextBoundary = r.start
				}
				if r.end > pos && r.end < nextBoundary {
					nextBoundary = r.end
				}
			}
			if m.definitionLink.visible && m.definitionLink.line == bufLine {
				if m.definitionLink.start > pos && m.definitionLink.start < nextBoundary {
					nextBoundary = m.definitionLink.start
				}
				if m.definitionLink.end > pos && m.definitionLink.end < nextBoundary {
					nextBoundary = m.definitionLink.end
				}
			}
			chunkLen := nextBoundary - pos
			if chunkLen <= 0 || chunkLen > len(remaining) {
				chunkLen = len(remaining)
			}
			chunks = append(chunks, chunk{s: remaining[:chunkLen], bg: bgAt(pos), fg: fgAt(pos), sev: diagAt(pos)})
			remaining = remaining[chunkLen:]
			pos += chunkLen
		}
		var out strings.Builder
		renderPos := segStart
		tabWidth := normalizedTabWidth(m.cfg.Editor.TabWidth)
		renderColumn := displayColumnAtByte(m.lineContent(bufLine), segStart, tabWidth)
		for _, c := range chunks {
			style := fgStyle.Background(c.bg)
			if c.fg != nil {
				style = style.Foreground(c.fg)
			}
			if c.sev > 0 {
				style = style.Underline(true)
				if col := m.diagColor(c.sev); col != "" {
					style = style.UnderlineColor(lipgloss.Color(col))
				}
			}
			if m.definitionLink.visible && m.definitionLink.line == bufLine &&
				renderPos >= m.definitionLink.start && renderPos < m.definitionLink.end {
				style = style.Underline(true)
			}
			expanded := expandTabs(c.s, renderColumn, tabWidth)
			out.WriteString(style.Render(expanded))
			renderColumn += lipgloss.Width(expanded)
			renderPos += len(c.s)
		}
		return out.String()
	}

	if m.highlighter == nil || len(text) == 0 {
		rendered := renderSegment(text, offset, baseStyle)
		return fitRenderedLine(rendered, padWidth, baseStyle)
	}

	// Get the raw line content (with newline) for the highlighter.
	rawLine := ""
	if bufLine < m.buf.LineCount() {
		rawLine = m.buf.LineAt(bufLine)
	}

	spans := m.highlighter.HighlightLine(bufLine, rawLine)
	if len(spans) == 0 {
		rendered := renderSegment(text, offset, baseStyle)
		return fitRenderedLine(rendered, padWidth, baseStyle)
	}

	// Adjust spans for viewport left offset.
	var adjustedSpans []syntax.Span
	for _, s := range spans {
		s.Start -= offset
		s.End -= offset
		if s.End <= 0 {
			continue
		}
		if s.Start < 0 {
			s.Start = 0
		}
		if s.End > len(text) {
			s.End = len(text)
		}
		if s.Start < s.End {
			adjustedSpans = append(adjustedSpans, s)
		}
	}

	// Sort by start offset.
	sort.Slice(adjustedSpans, func(i, j int) bool {
		return adjustedSpans[i].Start < adjustedSpans[j].Start
	})

	var out strings.Builder
	pos := 0
	for _, span := range adjustedSpans {
		if span.Start < pos {
			// Overlapping span — already rendered this region; skip.
			continue
		}
		if span.Start > pos {
			// gap before this span: segStart is pos+offset (raw line-relative)
			out.WriteString(renderSegment(text[pos:span.Start], pos+offset, baseStyle))
		}
		spanStyle := m.theme.SyntaxStyle(span.Style)
		out.WriteString(renderSegment(text[span.Start:span.End], span.Start+offset, spanStyle))
		pos = span.End
	}
	if pos < len(text) {
		out.WriteString(renderSegment(text[pos:], pos+offset, baseStyle))
	}

	return fitRenderedLine(out.String(), padWidth, baseStyle)
}

func fitRenderedLine(rendered string, width int, style lipgloss.Style) string {
	if width <= 0 {
		return rendered
	}
	visualWidth := lipgloss.Width(rendered)
	if visualWidth > width {
		return ansi.Truncate(rendered, width, "")
	}
	if visualWidth < width {
		return rendered + style.Render(strings.Repeat(" ", width-visualWidth))
	}
	return rendered
}

// lineDiagRange is a diagnostic span on a single rendered line, in raw
// line-relative byte offsets.
type lineDiagRange struct {
	start, end int
	severity   int
}

// diagRangesForLine returns the diagnostic spans intersecting the byte range
// [rangeStart, rangeEnd) of bufLine, in raw line-relative byte offsets. LSP
// columns are UTF-16 code units, so they are converted to byte offsets before
// clamping to the visible slice.
func (m Model) diagRangesForLine(bufLine, rangeStart, rangeEnd int) []lineDiagRange {
	if bufLine < 0 || rangeEnd <= rangeStart || len(m.diagnostics) == 0 {
		return nil
	}
	raw := m.lineContent(bufLine)
	var ranges []lineDiagRange
	for _, d := range m.diagnostics {
		if d.EndLine < bufLine || d.Line > bufLine {
			continue
		}
		start, end := 0, len(raw)
		if d.Line == bufLine {
			start = utf16ColToByte(raw, d.Col)
		}
		if d.EndLine == bufLine {
			end = utf16ColToByte(raw, d.EndCol)
		}
		if start < rangeStart {
			start = rangeStart
		}
		if end > rangeEnd {
			end = rangeEnd
		}
		if start < end {
			ranges = append(ranges, lineDiagRange{start: start, end: end, severity: d.Severity})
		}
	}
	return ranges
}

// diagColor returns the theme color for a diagnostic severity, or "" when no
// theme is available (e.g. in tests). Severity follows the LSP convention:
// 1=error, 2=warning, 3=info, 4=hint.
func (m Model) diagColor(severity int) string {
	if m.theme == nil {
		return ""
	}
	key := "diagnostic_hint"
	switch severity {
	case 1:
		key = "diagnostic_error"
	case 2:
		key = "diagnostic_warning"
	case 3:
		key = "diagnostic_info"
	}
	return m.theme.UI(key)
}

// ── Public accessors ─────────────────────────────────────────────────────────

// CursorLine returns the zero-based cursor line.
func (m Model) CursorLine() int { return m.cursor.line }

// CursorCol returns the zero-based cursor byte column.
func (m Model) CursorCol() int { return m.cursor.col }

// Focus gives the editor keyboard focus.
func (m *Model) Focus() { m.focused = true }

// Blur removes keyboard focus from the editor.
func (m *Model) Blur() {
	m.focused = false
	m.completion.hide()
	m.quickfix.hide()
	m.hover.hide()
}

// IsModified returns true if the current buffer has unsaved changes.
func (m Model) IsModified() bool {
	if m.buf == nil {
		return false
	}
	return m.buf.Modified()
}

// emitModified returns a Cmd that dispatches a BufferModifiedMsg reflecting
// the current modified state of the buffer. Returns nil when no buffer is
// loaded or when the buffer ID has not been assigned (bufferID == 0, which
// is the case before a file is opened via fileLoadedMsg).
func (m Model) emitModified() tea.Cmd {
	if m.buf == nil || m.bufferID == 0 {
		return nil
	}
	modified := m.buf.Modified()
	bufferID := m.bufferID
	return func() tea.Msg {
		return messages.BufferModifiedMsg{BufferID: bufferID, Modified: modified}
	}
}

// ── Internal helpers ─────────────────────────────────────────────────────────

// cursorOffset returns the absolute byte offset of the cursor in the buffer.
func (m *Model) cursorOffset() int {
	return m.buf.OffsetForLine(m.cursor.line) + m.cursor.col
}

// lineContentLen returns the byte length of the line content excluding any trailing newline.
func (m *Model) lineContentLen(line int) int {
	raw := m.buf.LineAt(line)
	if len(raw) > 0 && raw[len(raw)-1] == '\n' {
		return len(raw) - 1
	}
	return len(raw)
}

func (m *Model) lineContent(line int) string {
	raw := m.buf.LineAt(line)
	if len(raw) > 0 && raw[len(raw)-1] == '\n' {
		return raw[:len(raw)-1]
	}
	return raw
}

func visualWidth(s string) int {
	return displayColumnAtByte(s, len(s), defaultTabWidth)
}

func (m *Model) visualWidthForLineRange(line, start, end int) int {
	content := m.lineContent(line)
	start = clampByteCol(content, start)
	end = clampByteCol(content, end)
	if end < start {
		end = start
	}
	return displayWidthForByteRange(content, start, end, m.cfg.Editor.TabWidth)
}

func byteColForVisualCol(content string, start, visualCol, tabWidth int) int {
	return byteColForDisplayOffset(content, start, visualCol, tabWidth)
}

func clampByteCol(s string, col int) int {
	if col <= 0 {
		return 0
	}
	if col >= len(s) {
		return len(s)
	}
	for col > 0 && !utf8.RuneStart(s[col]) {
		col--
	}
	return col
}

// clampCol returns col clamped to [0, lineContentLen(line)], with respect to
// preferredCol for vertical navigation.
func (m *Model) clampCol(line, preferred int) int {
	maxCol := m.lineContentLen(line)
	if preferred > maxCol {
		return maxCol
	}
	return preferred
}

// clampCursorCol clamps m.cursor.col to the current line's content length.
// Guards the line-slicing edit/navigation operations against a stale cursor
// column (e.g. after the buffer was replaced wholesale by save-time whitespace
// trimming or JSON reformatting), so line[:col] stays in bounds.
func (m *Model) clampCursorCol() {
	if m.buf == nil {
		m.cursor.col = 0
		return
	}
	if max := m.lineContentLen(m.cursor.line); m.cursor.col > max {
		m.cursor.col = max
	}
}

// clampCursor ensures cursor stays within valid buffer bounds after an undo/redo
// and reveals it when it lands inside a collapsed fold.
func (m *Model) clampCursor() {
	lineCount := m.buf.LineCount()
	if lineCount == 0 {
		m.cursor = cursorPos{}
		return
	}
	if m.cursor.line >= lineCount {
		m.cursor.line = lineCount - 1
	}
	maxCol := m.lineContentLen(m.cursor.line)
	if m.cursor.col > maxCol {
		m.cursor.col = maxCol
	}
	m.revealLine(m.cursor.line)
	m.preferredCol = m.cursor.col
}

// ── Selection helpers ────────────────────────────────────────────────────────

// selectionRange returns the normalized (start ≤ end) selection endpoints.
// active is false when selectionAnchor is nil.
func (m *Model) selectionRange() (start, end cursorPos, active bool) {
	if m.selectionAnchor == nil {
		return cursorPos{}, cursorPos{}, false
	}
	a, b := *m.selectionAnchor, m.cursor
	if a.line > b.line || (a.line == b.line && a.col > b.col) {
		a, b = b, a
	}
	return a, b, true
}

// selectionRangeForLine returns the selected portion of the visible line
// range as raw line-relative byte offsets. visibleStart and visibleEnd are
// also raw line-relative offsets, so the result works for wrapped chunks and
// horizontally scrolled lines alike.
func (m *Model) selectionRangeForLine(line, visibleStart, visibleEnd int) *[2]int {
	start, end, active := m.selectionRange()
	if !active || line < 0 || line >= m.buf.LineCount() {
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

// clearSelection sets selectionAnchor to nil.
func (m *Model) clearSelection() {
	m.selectionAnchor = nil
}

// ensureAnchor sets the selection anchor to the current cursor position
// if no selection is active. Call before moving the cursor to extend a selection.
func (m *Model) ensureAnchor() {
	if m.selectionAnchor == nil {
		anchor := m.cursor
		m.selectionAnchor = &anchor
	}
}

// selectedText returns the text covered by the current selection without
// modifying the buffer. Returns "" if no selection is active.
func (m *Model) selectedText() string {
	start, end, active := m.selectionRange()
	if !active {
		return ""
	}
	startOff := m.buf.OffsetForLine(start.line) + start.col
	endOff := m.buf.OffsetForLine(end.line) + end.col
	return m.buf.Slice(startOff, endOff)
}

// deleteSelection deletes the selected byte range from the buffer, moves the
// cursor to the selection start, clears the anchor, and returns the deleted
// text. Returns "" and is a no-op when no selection is active.
func (m *Model) deleteSelection() string {
	start, end, active := m.selectionRange()
	if !active {
		return ""
	}
	startOff := m.buf.OffsetForLine(start.line) + start.col
	endOff := m.buf.OffsetForLine(end.line) + end.col
	text := m.buf.Slice(startOff, endOff)
	m.buf.Delete(startOff, endOff)
	m.cursor = start
	m.preferredCol = start.col
	m.selectionAnchor = nil
	m.recomputeGutterWidth()
	return text
}

// ── Mouse helpers ─────────────────────────────────────────────────────────────

// screenToBuffer translates a screen (X, Y) position to a buffer (line, col).
func (m *Model) screenToBuffer(x, y int) (line, col int) {
	m.ensureFolds()
	topRow := m.visualRowFromTop(m.viewportTop)
	targetRow := topRow + y
	if targetRow < 0 {
		targetRow = 0
	}
	if total := m.totalRows(); total > 0 && targetRow >= total {
		targetRow = total - 1
	}
	bufLine, chunkStart := m.bufPosFromVisualRow(targetRow)
	if m.wrapMode {
		visualCol := x - m.gutterWidth
		if visualCol < 0 {
			visualCol = 0
		}
		bufCol := byteColForVisualCol(m.lineContent(bufLine), chunkStart, visualCol, m.cfg.Editor.TabWidth)
		return bufLine, bufCol
	}

	line = bufLine
	visualCol := x - m.gutterWidth
	col = byteColForVisualCol(m.lineContent(line), m.viewportLeft, visualCol, m.cfg.Editor.TabWidth)
	return line, col
}

// selectWordAt sets selectionAnchor and cursor to cover the word at pos.
func (m *Model) selectWordAt(pos cursorPos) {
	line := m.buf.LineAt(pos.line)
	col := pos.col
	if col > len(line) {
		col = len(line)
	}
	start := col
	for start > 0 {
		r, size := utf8.DecodeLastRuneInString(line[:start])
		if !isWordChar(r) {
			break
		}
		start -= size
	}
	end := col
	lineLen := m.lineContentLen(pos.line)
	for end < lineLen {
		r, size := utf8.DecodeRuneInString(line[end:])
		if !isWordChar(r) {
			break
		}
		end += size
	}
	anchor := cursorPos{line: pos.line, col: start}
	m.selectionAnchor = &anchor
	m.cursor = cursorPos{line: pos.line, col: end}
	m.preferredCol = end
}

// abs returns the absolute value of n.
func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// bottomPadding returns the number of blank rows to reserve below the last
// line of content when scrolled to the bottom of a file. It is read from the
// editor config; negative values are treated as zero (no padding).
func (m Model) bottomPadding() int {
	pad := m.cfg.Editor.BottomPadding
	if pad < 0 {
		return 0
	}
	return pad
}

// clampViewport scrolls the viewport so the cursor is visible and, when the
// buffer is taller than the viewport, keeps a few blank rows (`bottomPadding`)
// below the last line of content so it is not glued to the bottom edge. The
// vertical math is row-based, so folded (hidden) lines are simply absent from
// the scrollable extent.
func (m *Model) clampViewport() {
	m.ensureFolds()
	// The cursor must never sit on a hidden line.
	m.revealLine(m.cursor.line)

	pad := m.bottomPadding()
	if m.mouseDragging {
		// While a selection drag is in flight the pointer owns the viewport
		// edge. Reserving bottom padding here would scroll the content up on
		// every motion event, so the row under the pointer keeps changing and
		// the selection runs away.
		pad = 0
	}
	// The padding can never exceed the viewport height: clamp it so the
	// cursor-visible trigger below still fires on tiny viewports.
	if pad >= m.viewHeight {
		pad = m.viewHeight - 1
	}
	if pad < 0 {
		pad = 0
	}

	if m.wrapMode {
		m.viewportLeft = 0
	}

	lineCount := m.buf.LineCount()
	if lineCount == 0 || m.viewHeight <= 0 {
		m.viewportTop = m.visibleLineAtOrAfter(m.viewportTop)
		return
	}

	m.ensureWrapCache()
	m.ensureViewportVisible()

	cursorRow := m.visualRowOfCursor()
	topRow := m.visualRowFromTop(m.viewportTop)
	totalRows := m.totalRows()

	// Cursor above the viewport: anchor the viewport on the cursor's line.
	if cursorRow < topRow {
		m.viewportTop = m.cursor.line
		topRow = cursorRow
	}

	// Cursor too close to the bottom edge (or below the viewport): scroll so it
	// ends up at least `pad` rows above the bottom edge.
	if cursorRow >= topRow+m.viewHeight-pad {
		targetTopRow := cursorRow - m.viewHeight + pad + 1
		m.viewportTop = m.lineAtRowOrAfter(targetTopRow)
	}

	// Never scroll so far that the end of the buffer can sit closer than `pad`
	// rows to the bottom edge. When the buffer fits the viewport this clamps to
	// the top, keeping the content anchored there.
	if minTopRow := totalRows - m.viewHeight + pad; minTopRow > 0 &&
		m.visualRowFromTop(m.viewportTop) > minTopRow {
		m.viewportTop = m.lineAtRowOrAfter(minTopRow)
	}

	m.ensureViewportVisible()
	if m.wrapMode {
		return
	}

	// Horizontal: ensure the cursor's display cell is visible. Buffer columns
	// remain byte offsets, while tabs and wide runes occupy multiple cells.
	line := m.lineContent(m.cursor.line)
	tabWidth := m.cfg.Editor.TabWidth
	cursorDisplayCol := displayColumnAtByte(line, m.cursor.col, tabWidth)
	leftDisplayCol := displayColumnAtByte(line, m.viewportLeft, tabWidth)
	cursorScreenCol := cursorDisplayCol - leftDisplayCol
	contentWidth := m.viewWidth - m.gutterWidth
	if contentWidth < 1 {
		contentWidth = 1
	}
	// The cursor is left of the viewport when the viewport's first visible byte
	// is past the cursor's byte column. displayColumnAtByte clamps its byte
	// offset to the line length, so the subtraction above reports 0 whenever the
	// viewport has scrolled past the line; compare raw offsets instead. When the
	// cursor line is scrolled off entirely (viewportLeft >= len(line)) snap to
	// the line start so it is readable again, otherwise scroll the minimum
	// needed to reveal the cursor.
	if m.viewportLeft > m.cursor.col {
		if m.viewportLeft >= len(line) {
			m.viewportLeft = 0
		} else {
			m.viewportLeft = m.cursor.col
		}
		cursorScreenCol = cursorDisplayCol - displayColumnAtByte(line, m.viewportLeft, tabWidth)
	}
	if cursorScreenCol >= contentWidth {
		targetDisplayCol := cursorDisplayCol - contentWidth + 1
		m.viewportLeft = byteColAtOrAfterDisplayColumn(line, targetDisplayCol, tabWidth)
	}
}

// scrollHorizontal shifts the horizontal viewport by delta display columns in
// non-wrap mode. The viewport is sized against the longest line currently on
// screen so scrolling stops at the end of visible content instead of drifting
// into empty space. Wrap mode has no horizontal scroll: every line starts at
// the viewport's left edge.
func (m *Model) scrollHorizontal(delta int) {
	if m.wrapMode || m.buf == nil || m.viewWidth <= 0 {
		return
	}
	line := m.horizontalReferenceLine()
	tabWidth := m.cfg.Editor.TabWidth
	targetCol := displayColumnAtByte(line, m.viewportLeft, tabWidth) + delta
	if targetCol < 0 {
		targetCol = 0
	}
	next := byteColForDisplayOffset(line, 0, targetCol, tabWidth)
	// Keep at least the last character of the longest visible line on screen.
	if max := clampByteCol(line, len(line)-1); next > max {
		next = max
	}
	if next < 0 {
		next = 0
	}
	m.viewportLeft = next
}

// horizontalReferenceLine returns the content of the longest line currently
// visible in non-wrap mode, falling back to the cursor line when the viewport
// is empty. It defines both the scrollable extent and the tab expansion used
// when stepping the viewport by display columns.
func (m *Model) horizontalReferenceLine() string {
	lineCount := m.buf.LineCount()
	best := ""
	bestWidth := -1
	tabWidth := m.cfg.Editor.TabWidth
	topRow := m.visualRowFromTop(m.viewportTop)
	totalRows := m.totalRows()
	for row := 0; row < m.viewHeight; row++ {
		if topRow+row >= totalRows {
			break
		}
		line := m.lineAtRow(topRow + row)
		if line < 0 || line >= lineCount || m.isHidden(line) {
			continue
		}
		content := m.lineContent(line)
		if width := displayColumnAtByte(content, len(content), tabWidth); width > bestWidth {
			bestWidth = width
			best = content
		}
	}
	if bestWidth < 0 {
		return m.lineContent(m.cursor.line)
	}
	return best
}

// recomputeGutterWidth updates the gutter width based on the current line count.
func (m *Model) recomputeGutterWidth() {
	lineCount := m.buf.LineCount()
	if lineCount < 1 {
		lineCount = 1
	}
	digits := len(fmt.Sprintf("%d", lineCount))
	// gutter = digits + 1 space + diff bar (1) + fold cell + 1 space
	m.gutterWidth = digits + gutterChrome
}

// formatJSON pretty-prints the current buffer content as JSON. If the content
// cannot be parsed as JSON the buffer is left unchanged.
func (m *Model) formatJSON() {
	raw := m.buf.String()
	var parsed interface{}
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		return // not valid JSON — leave the buffer as-is
	}
	formatted, err := json.MarshalIndent(parsed, "", "  ")
	if err != nil {
		return
	}
	m.buf.Delete(0, len(raw))
	m.buf.Insert(0, string(formatted))
	if len(formatted) > 0 && formatted[len(formatted)-1] != '\n' {
		m.buf.Insert(len(formatted), "\n")
	}
}

// reparseSyntax re-parses the syntax tree from the current buffer content.
// Call this after any operation that mutates m.buf so that HighlightLine
// reflects the current text rather than the stale tree from file load.
func (m *Model) reparseSyntax() {
	if m.highlighter == nil || m.buf == nil {
		return
	}
	m.highlighter.Parse([]byte(m.buf.String()))
}

// leadingWhitespace returns the leading whitespace of a line string.
func leadingWhitespace(line string) string {
	for i, ch := range line {
		if ch != ' ' && ch != '\t' {
			return line[:i]
		}
	}
	// Whole line is whitespace (or empty).
	// Strip trailing newline before returning.
	if len(line) > 0 && line[len(line)-1] == '\n' {
		return line[:len(line)-1]
	}
	return line
}

// trimTrailingWhitespace removes trailing whitespace from each line of content.
func trimTrailingWhitespace(content string) string {
	lines := strings.Split(content, "\n")
	for i, l := range lines {
		lines[i] = strings.TrimRight(l, " \t")
	}
	return strings.Join(lines, "\n")
}

// isMarkdownPath returns true if path has a .md or .markdown extension.
func isMarkdownPath(path string) bool {
	ext := strings.ToLower(filepath.Ext(path))
	return ext == ".md" || ext == ".markdown"
}

// isTextPath reports whether path is prose that wraps by default. Source code
// is excluded so indentation and alignment stay intact; set editor.word_wrap to
// wrap those anyway.
func isTextPath(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".md", ".markdown", ".mdown", ".txt", ".text", ".rst", ".adoc", ".org", ".log":
		return true
	}
	return false
}
