package messages

import (
	"github.com/paradise-runner/toast/internal/config"
)

// FileSelectedMsg - emitted when user selects a file in tree or search result
type FileSelectedMsg struct{ Path string }

// BufferOpenedMsg - emitted when a file is loaded into a buffer
type BufferOpenedMsg struct {
	BufferID int
	Path     string
}

// BufferClosedMsg - emitted when a tab/buffer is closed
type BufferClosedMsg struct{ BufferID int }

// BufferModifiedMsg - emitted when buffer content changes
type BufferModifiedMsg struct {
	BufferID int
	Modified bool
}

// ActiveBufferChangedMsg - emitted when active tab changes
type ActiveBufferChangedMsg struct {
	BufferID int
	Path     string
}

// FileSavedMsg - emitted after successful save
type FileSavedMsg struct {
	BufferID int
	Path     string
}

// FileSavingMsg - emitted by the editor immediately before writing to disk
type FileSavingMsg struct {
	BufferID int
	Path     string
}

// FileSaveFailedMsg - emitted when writing to disk fails
type FileSaveFailedMsg struct {
	BufferID int
	Path     string
	Err      error
}

// SaveBufferMsg - requests the editor to save the buffer for path to disk
// (used by auto-save; the editor no-ops when the active buffer does not match).
type SaveBufferMsg struct {
	BufferID int
	Path     string
}

// AutoSaveTickMsg - a debounce timer fired after the auto-save inactivity
// delay. Generation identifies which edit the timer was started for; stale
// ticks (an edit arrived since) are ignored by the app.
type AutoSaveTickMsg struct {
	Generation int
}

// GitStatusTickMsg - the debounced git-status timer for on-disk changes
// fired. Generation identifies which change the timer was started for; stale
// ticks (a newer change arrived since) are ignored by the app.
type GitStatusTickMsg struct {
	Generation int
}

// SessionTickMsg - the debounced session-save timer fired. Generation
// identifies which change the timer was started for; stale ticks (a newer
// change arrived since) are ignored by the app.
type SessionTickMsg struct {
	Generation int
}

// SessionDirtyMsg - a component changed something the session persists (tab
// list, tree expansion, sidebar geometry) and the debounced save should be
// re-armed. The app reads the current state when the timer fires.
type SessionDirtyMsg struct{}

// SessionSaveFailedMsg - writing the session file failed. Reported once per
// process: an unwritable state directory must not spam stderr on every tick.
type SessionSaveFailedMsg struct {
	Err error
}

// DiagnosticsUpdatedMsg - emitted when LSP publishes diagnostics
type DiagnosticsUpdatedMsg struct {
	Path        string
	Diagnostics []Diagnostic
}

// Diagnostic - single LSP diagnostic
type Diagnostic struct {
	Line, Col, EndLine, EndCol int
	Severity                   int // 1=error, 2=warning, 3=info, 4=hint
	Message, Source            string
}

// CompletionRequestMsg - editor wants completion items
type CompletionRequestMsg struct {
	BufferID   int
	Generation int
	Path       string
	Line, Col  int
}

// CompletionResultMsg - completion items from LSP
type CompletionResultMsg struct {
	BufferID   int
	Generation int
	Path       string
	Line, Col  int
	Items      []CompletionItem
}

// CompletionItem - single completion item
type CompletionItem struct {
	Label, Detail, Documentation, InsertText string
	Kind, InsertTextFormat                   int
	TextEdit                                 *TextEdit
}

// TextEdit is a ranged replacement in LSP UTF-16 coordinates.
type TextEdit struct {
	Line, Col, EndLine, EndCol int
	NewText                    string
}

// CodeActionRequestMsg - editor wants LSP code actions for the diagnostic at
// the cursor.
type CodeActionRequestMsg struct {
	BufferID   int
	Generation int
	Path       string
	Diagnostic Diagnostic
}

// CodeActionResultMsg - code actions from LSP
// CodeAction entries carry only edits for the requested file.
type CodeActionResultMsg struct {
	BufferID   int
	Generation int
	Path       string
	Diagnostic Diagnostic
	Actions    []CodeAction
}

// CodeAction - single quick-fix action with text edits for the active file.
type CodeAction struct {
	Title, Kind string
	Edits       []TextEdit
}

// HoverRequestMsg - editor wants hover info
type HoverRequestMsg struct {
	BufferID  int
	Path      string
	Line, Col int
}

// HoverResultMsg - hover content from LSP
type HoverResultMsg struct {
	BufferID                                       int
	Contents                                       string
	RangeLine, RangeCol, RangeEndLine, RangeEndCol int
}

// DefinitionRequestMsg - go-to-definition
type DefinitionRequestMsg struct {
	BufferID  int
	Path      string
	Line, Col int
	Navigate  bool
}

// DefinitionResultMsg - definition location
type DefinitionResultMsg struct {
	BufferID              int
	SourceLine, SourceCol int
	Path                  string
	Line, Col             int
	Navigate              bool
}

// GoToPositionMsg moves the editor cursor to an LSP location. Col is a UTF-16
// code-unit offset, as required by the language-server protocol.
type GoToPositionMsg struct{ Line, Col int }

// ThemeChangedMsg - active theme changed
type ThemeChangedMsg struct{ ThemeName string }

// GitStatusUpdatedMsg - git status refreshed
type GitStatusUpdatedMsg struct {
	FileStatuses  map[string]GitStatus
	Branch        string
	Ahead, Behind int
}

// GitStatus represents the git status of a file
type GitStatus int

const (
	GitStatusClean GitStatus = iota
	GitStatusModified
	GitStatusAdded
	GitStatusDeleted
	GitStatusUntracked
	GitStatusConflict
	GitStatusIgnored
)

// GitDiffUpdatedMsg - line-level diff for gutter
type GitDiffUpdatedMsg struct {
	BufferID  int
	Path      string
	LineKinds []GitLineKind
}

// GitLineKind represents the kind of change on a line
type GitLineKind int

const (
	GitLineUnchanged GitLineKind = iota
	GitLineAdded
	GitLineModified
	GitLineDeleted
)

// SearchOpenMsg - open the search panel
type SearchOpenMsg struct{}

// SearchCloseMsg - close the search panel
type SearchCloseMsg struct{}

// SearchResultMsg - single search result
type SearchResultMsg struct {
	Path                 string
	Line, Col            int
	Content              string
	MatchStart, MatchEnd int
}

// SearchDoneMsg - search finished
type SearchDoneMsg struct {
	TotalMatches, TotalFiles int
}

// FindReplaceOpenMsg - open the in-file find/replace overlay.
type FindReplaceOpenMsg struct{}

// FindReplaceCloseMsg - close the in-file find/replace overlay.
type FindReplaceCloseMsg struct{}

// FindReplaceQueryChangedMsg - find query/options changed.
type FindReplaceQueryChangedMsg struct {
	Query     string
	MatchCase bool
	WholeWord bool
}

// FindReplaceNavigateMsg - move to the previous/next in-file match.
type FindReplaceNavigateMsg struct{ Forward bool }

// FindReplaceReplaceCurrentMsg - replace the current in-file match.
type FindReplaceReplaceCurrentMsg struct {
	Query       string
	Replacement string
	MatchCase   bool
	WholeWord   bool
}

// FindReplaceReplaceAllMsg - replace every in-file match.
type FindReplaceReplaceAllMsg struct {
	Query       string
	Replacement string
	MatchCase   bool
	WholeWord   bool
}

// SidebarToggleMsg - toggle sidebar visibility
type SidebarToggleMsg struct{}

// SidebarResizeMsg - resize the sidebar
type SidebarResizeMsg struct{ Width int }

// FileChangedOnDiskMsg - fsnotify external change
type FileChangedOnDiskMsg struct{ Path string }

// DirsChangedOnDiskMsg - entries were created, removed or renamed in these
// watched directories (debounced batch). Removed lists the paths removed or
// renamed away in the batch; some may exist again by the time it arrives.
type DirsChangedOnDiskMsg struct {
	Dirs    []string
	Removed []string
}

// LSPServerStatusMsg - language server status
type LSPServerStatusMsg struct {
	Language string
	Status   LSPServerStatus
	Message  string
}

// LSPServerStatus represents the status of a language server
type LSPServerStatus int

const (
	LSPServerStarting LSPServerStatus = iota
	LSPServerReady
	LSPServerCrashed
	LSPServerNotFound
)

// LSPInstallPromptMsg asks the app to offer an opt-in managed installation.
type LSPInstallPromptMsg struct {
	Language string
	Name     string
}

// LSPInstallRequestMsg is emitted when the user accepts an install prompt.
type LSPInstallRequestMsg struct{ Language string }

// LSPInstallStatusMsg reports managed install progress and failures.
type LSPInstallStatusMsg struct {
	Language string
	Status   LSPInstallStatus
	Message  string
}

// LSPInstallTickMsg advances the install-progress spinner while a managed
// install is running.
type LSPInstallTickMsg struct{}

// LSPInstallStatus identifies the current managed installation phase.
type LSPInstallStatus int

const (
	LSPInstallRunning LSPInstallStatus = iota
	LSPInstallSucceeded
	LSPInstallFailed
)

// ThemePickerOpenMsg - open the theme picker dialog
type ThemePickerOpenMsg struct{}

// ThemePickerClosedMsg - theme picker closed; ThemeName is the chosen theme
type ThemePickerClosedMsg struct{ ThemeName string }

// CloseTabRequestMsg - user requested closing a tab; app checks for unsaved changes.
type CloseTabRequestMsg struct {
	BufferID int
	Path     string
}

// CloseTabConfirmedMsg - result of the close-tab confirmation dialog.
// Cancelled=true means the user pressed Escape/Cancel.
// If Cancelled=false: Save=true means save first; Save=false means discard.
type CloseTabConfirmedMsg struct {
	BufferID  int
	Path      string
	Save      bool
	Cancelled bool
}

// FileCreatedMsg - emitted after a new file is created from the sidebar context menu
type FileCreatedMsg struct{ Path string }

// DirCreatedMsg - emitted after a new directory is created from the sidebar context menu
type DirCreatedMsg struct{ Path string }

// FileDeletedMsg - emitted after a file is removed from disk via the sidebar
type FileDeletedMsg struct{ Path string }

// DirDeletedMsg - emitted after a directory is removed from disk via the sidebar
type DirDeletedMsg struct{ Path string }

// FileMovedMsg - emitted after a sidebar drag/drop renames a path on disk.
// OldPath is the pre-move path; NewPath is the post-move path. IsDir is true
// when the moved entry was a directory (NewPath is then the new directory
// path and every open buffer under OldPath has been rebased).
type FileMovedMsg struct {
	OldPath string
	NewPath string
	IsDir   bool
}

// BufferPathChangedMsg - an open buffer's backing file was renamed on disk
// (sidebar move). Components that key tabs by path (tab bar, breadcrumbs,
// status bar) update to NewPath; the buffer ID is unchanged so edits, undo
// history, and snapshots are preserved.
type BufferPathChangedMsg struct {
	BufferID int
	OldPath  string
	NewPath  string
}

// SaveConfigMsg - emitted when a component needs app to persist updated config
type SaveConfigMsg struct{ Config interface{} }

// SettingsOpenMsg - open the settings dialog (e.g. from the statusbar button)
type SettingsOpenMsg struct{}

// SettingsClosedMsg - settings dialog dismissed
type SettingsClosedMsg struct{}

// SettingsChangedMsg - emitted by the settings dialog whenever a value
// changes. The app applies the config live and persists it.
type SettingsChangedMsg struct{ Config config.Config }

// GoToLineMsg - emitted by the go-to-line overlay to jump to a specific line.
// Line is zero-based (converted from the user's 1-based input).
type GoToLineMsg struct{ Line int }

// GoToLineCancelMsg - emitted when the go-to-line overlay is dismissed without jumping.
type GoToLineCancelMsg struct{}

// QuitRequestMsg - emitted when the user requests to quit (e.g. exit button click).
// The app layer intercepts this and checks for unsaved changes.
type QuitRequestMsg struct{}

// QuitConfirmedMsg - result of the quit confirmation dialog.
// Cancelled=true means the user pressed Escape/Cancel.
// If Cancelled=false: Save=true means save then quit; Save=false means discard and quit.
type QuitConfirmedMsg struct {
	Save      bool
	Cancelled bool
}

// QuickOpenOpenMsg - open the quick open file overlay (Ctrl+P).
type QuickOpenOpenMsg struct{}

// QuickOpenCloseMsg - close the quick open file overlay.
type QuickOpenCloseMsg struct{}

// MarkdownPreviewToggleMsg - toggle the markdown preview pane on/off.
type MarkdownPreviewToggleMsg struct{}

// FileLoadedMsg - emitted by the editor once an async file load is complete.
// Content is the full file text (empty for binary files).
type FileLoadedMsg struct {
	BufferID int
	Path     string
	Content  string
}

// OpenExternalFileMsg - open a file with the operating system's default app.
type OpenExternalFileMsg struct{ Path string }

// RevealInFileManagerMsg - reveal a file/folder in the OS file manager
// (Finder on macOS, the default file manager on Linux, Explorer on Windows).
type RevealInFileManagerMsg struct{ Path string }

// CommandPaletteOpenMsg - open the command palette overlay (Ctrl+Shift+P).
type CommandPaletteOpenMsg struct{}

// CommandPaletteCloseMsg - close the command palette overlay.
type CommandPaletteCloseMsg struct{}

// CommandPaletteSelectMsg - user picked a command in the palette; ActionID is
// a config.Action* identifier, Label is the displayed name (used for the
// statusbar confirmation flash).
type CommandPaletteSelectMsg struct {
	ActionID string
	Label    string
}

// StatusFlashClearMsg - clears the statusbar's transient confirmation flash
// (fired by a timer after a palette command executes).
type StatusFlashClearMsg struct{}
