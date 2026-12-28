package app

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	uv "github.com/charmbracelet/ultraviolet"

	"github.com/paradise-runner/toast/internal/components/breadcrumbs"
	"github.com/paradise-runner/toast/internal/components/closedialog"
	"github.com/paradise-runner/toast/internal/components/commandpalette"
	"github.com/paradise-runner/toast/internal/components/editor"
	"github.com/paradise-runner/toast/internal/components/filetree"
	"github.com/paradise-runner/toast/internal/components/findreplace"
	"github.com/paradise-runner/toast/internal/components/gotoline"
	"github.com/paradise-runner/toast/internal/components/headingpicker"
	"github.com/paradise-runner/toast/internal/components/lspinstall"
	"github.com/paradise-runner/toast/internal/components/preview"
	"github.com/paradise-runner/toast/internal/components/quickopen"
	"github.com/paradise-runner/toast/internal/components/quitdialog"
	"github.com/paradise-runner/toast/internal/components/search"
	"github.com/paradise-runner/toast/internal/components/settings"
	"github.com/paradise-runner/toast/internal/components/statusbar"
	"github.com/paradise-runner/toast/internal/components/tabbar"
	"github.com/paradise-runner/toast/internal/components/themepicker"
	"github.com/paradise-runner/toast/internal/config"
	"github.com/paradise-runner/toast/internal/git"
	"github.com/paradise-runner/toast/internal/lsp"
	"github.com/paradise-runner/toast/internal/messages"
	"github.com/paradise-runner/toast/internal/session"
	"github.com/paradise-runner/toast/internal/theme"
	"github.com/paradise-runner/toast/internal/watcher"
)

// FocusTarget identifies which component currently has keyboard focus.
type FocusTarget int

const (
	FocusEditor FocusTarget = iota
	FocusFileTree
	FocusSearch
)

// statusFlashDuration is how long the statusbar's transient confirmation
// flash stays visible after a command palette selection.
const statusFlashDuration = 1500 * time.Millisecond

// Model is the top-level application model that composes all components.
type Model struct {
	cfg   config.Config
	theme *theme.Manager
	focus FocusTarget

	width, height  int
	sidebarWidth   int
	sidebarVisible bool
	ready          bool

	// Sidebar resize state
	sidebarDragging bool
	dragStartX      int
	dragStartWidth  int

	rootDir    string
	searchOpen bool

	themePickerOpen bool
	themePicker     themepicker.Model
	settingsOpen    bool
	settings        settings.Model
	themeDir        string
	configPath      string

	quickOpenOpen bool
	quickOpen     quickopen.Model

	commandPaletteOpen bool
	commandPalette     commandpalette.Model

	// workspacePromptVisible shows the Select Workspace button in the editor
	// area (bundled app's fresh-open state: no file, no workspace).
	workspacePromptVisible bool

	closeDialogOpen  bool
	closePendingID   int
	closePendingPath string
	closeDialog      closedialog.Model

	goToLineOpen bool
	goToLine     gotoline.Model

	headingPicker headingpicker.Model

	findReplaceOpen bool
	findReplace     findreplace.Model

	quitDialogOpen bool
	quitDialog     quitdialog.Model

	lspInstall        lspinstall.Model
	pendingDefinition *messages.DefinitionResultMsg

	// pendingQuit is set while a save-then-quit sequence is in progress.
	pendingQuit bool

	// File to open immediately on startup (empty = none).
	initialFile string

	// Next buffer ID counter for opening files.
	nextBufferID int

	// isSavingPath holds the path of the file being written to disk.
	// It is non-empty while a save is in-flight and suppresses the
	// watcher-triggered reload for that specific path on FileChangedOnDiskMsg.
	isSavingPath string

	// movingPath holds the source path of a sidebar drag/drop that is being
	// completed. It suppresses watcher-triggered handling of the Remove/Create
	// events our own rename produces, until FileMovedMsg rebinds the buffers.
	movingPath string

	// autoSaveGen is bumped for every edit while auto-save is enabled. A
	// firing AutoSaveTickMsg is only acted on when its generation is current,
	// which debounces saves to the configured inactivity window.
	autoSaveGen int

	// gitStatusGen is bumped for every on-disk change the watcher reports. A
	// firing GitStatusTickMsg only runs git status when its generation is
	// current, so a burst of file events produces one run.
	gitStatusGen int

	// Mapping of path -> bufferID for open files.
	openBuffers map[string]int

	// previewOpen is true when the markdown preview pane is displayed instead of the editor.
	previewOpen bool

	// previewByBuffer tracks which buffer IDs have preview mode enabled, so
	// each markdown tab remembers its preview state across tab switches.
	previewByBuffer map[int]bool

	// bufferSnapshots stores the editor state for each open background buffer
	// so that unsaved edits are preserved when switching between tabs.
	bufferSnapshots map[int]editor.BufferSnapshot

	// closedSnapshots stores the editing state of closed tabs that had
	// unsaved changes. Keyed by file path. Preserved until quit so the user
	// can be prompted to save them. Re-opening the file restores from here.
	closedSnapshots map[string]editor.BufferSnapshot

	// sessionStore persists per-root session state (tabs, tree expansion,
	// sidebar geometry) across launches. Nil until ConfigureSession is called.
	sessionStore *session.Store
	// sessionRoot is the resolved directory the session is keyed on.
	sessionRoot string
	// sessionPersist and sessionRestore select the two directions of session
	// state: writing it on change/quit, and reading it on launch.
	sessionPersist bool
	sessionRestore bool
	// sessionGen is bumped for every session-relevant change; a firing
	// SessionTickMsg is only acted on when its generation is current, which
	// debounces writes.
	sessionGen int
	// sessionSaveWarned limits the unwritable-state-directory warning to one
	// per process instead of one per debounce tick.
	sessionSaveWarned bool
	// pendingTabState holds the saved editing state for tabs restored from a
	// session that have not been loaded into the editor yet. Keyed by absolute
	// path, applied when the file finishes loading.
	pendingTabState map[string]editor.SessionState

	// pendingQuitSaves counts how many async saves are still in-flight during
	// a save-then-quit sequence. The app quits when this reaches zero.
	pendingQuitSaves int

	// Component models
	fileTree   filetree.Model
	tabBar     tabbar.Model
	editor     editor.Model
	statusBar  statusbar.Model
	breadcrumb breadcrumbs.Model
	search     search.Model
	preview    preview.Model

	// Services (initialized lazily via SetLSPSend)
	lspMgr  *lsp.Manager
	watcher *watcher.Watcher

	// treeWatched is the set of directories the sidebar holds a watch on: the
	// tree's loaded directories as of the last syncTreeWatches.
	treeWatched map[string]bool

	// send is bubbletea's Program.Send, used to recreate the LSP manager and
	// file watcher when the workspace root changes (see restartServices).
	send func(tea.Msg)
}

// New creates a new application model with all component sub-models.
// initialFile is an optional absolute path to open immediately on startup.
func New(cfg config.Config, themeDir, rootDir, initialFile string) (*Model, error) {
	tm, err := theme.NewManager(cfg.Theme, themeDir)
	if err != nil {
		return nil, err
	}

	configPath, err := config.DefaultPath()
	if err != nil {
		configPath = ""
	}

	return &Model{
		cfg:             cfg,
		theme:           tm,
		focus:           FocusEditor,
		sidebarWidth:    cfg.Sidebar.Width,
		sidebarVisible:  cfg.Sidebar.Visible,
		rootDir:         rootDir,
		initialFile:     initialFile,
		nextBufferID:    1,
		openBuffers:     make(map[string]int),
		previewByBuffer: make(map[int]bool),
		bufferSnapshots: make(map[int]editor.BufferSnapshot),
		closedSnapshots: make(map[string]editor.BufferSnapshot),
		themeDir:        themeDir,
		configPath:      configPath,
		themePicker:     themepicker.New(tm, themeDir, cfg.Theme),
		goToLine:        gotoline.NewWithTheme(tm),
		headingPicker:   headingpicker.New(tm),
		findReplace:     findreplace.New(tm),
		quickOpen:       quickopen.New(tm, rootDir, cfg.IgnoredPatterns),
		commandPalette:  commandpalette.New(tm, cfg.Keybindings),
		lspInstall:      lspinstall.New(tm),

		fileTree:   filetree.New(tm, cfg, rootDir),
		tabBar:     tabbar.New(tm),
		editor:     editor.New(tm, cfg),
		statusBar:  statusbar.New(tm),
		breadcrumb: breadcrumbs.New(tm, rootDir),
		search:     search.New(tm, rootDir, cfg.Search),
		preview:    preview.New(tm),
	}, nil
}

// ShowWorkspacePrompt shows the Select Workspace button in the editor area.
// Used by the bundled desktop app's fresh-open state (no file, no workspace);
// activating it opens the native folder picker.
func (m *Model) ShowWorkspacePrompt() {
	m.workspacePromptVisible = true
}

// SetLSPSend creates the LSP manager and file watcher using the provided
// send function (typically bubbletea's Program.Send).
func (m *Model) SetLSPSend(send func(tea.Msg)) {
	m.send = send
	m.restartServices()
}

// restartServices (re)creates the LSP manager and file watcher. It is called
// on startup and whenever the workspace root changes.
func (m *Model) restartServices() {
	if m.send == nil {
		return
	}
	if m.lspMgr != nil {
		m.lspMgr.ShutdownAll()
	}
	m.lspMgr = lsp.NewManager(m.cfg, m.rootDir, m.send)
	if m.watcher != nil {
		m.watcher.Close()
	}
	m.watcher = nil
	m.treeWatched = nil
	w, err := watcher.New(m.send)
	if err == nil {
		m.watcher = w
	}
	m.syncTreeWatches()
}

// syncTreeWatches watches every directory the sidebar has loaded and drops the
// watches on directories it no longer holds.
func (m *Model) syncTreeWatches() {
	if m.watcher == nil {
		return
	}
	next := make(map[string]bool)
	for _, dir := range m.fileTree.LoadedDirs() {
		next[dir] = true
	}
	for dir := range m.treeWatched {
		if !next[dir] {
			_ = m.watcher.Unwatch(dir)
		}
	}
	for dir := range next {
		if !m.treeWatched[dir] {
			// A failed watch stays in the set so it is not retried on every
			// message; Unwatch of a path never added is a no-op.
			_ = m.watcher.Watch(dir)
		}
	}
	m.treeWatched = next
}

// ShutdownLSP shuts down all LSP servers and closes the file watcher.
func (m *Model) ShutdownLSP() {
	if m.lspMgr != nil {
		m.lspMgr.ShutdownAll()
	}
	if m.watcher != nil {
		m.watcher.Close()
	}
}

func (m *Model) requestSystemThemeColors() tea.Cmd {
	if !m.theme.IsSystem() {
		return nil
	}
	return tea.Batch(
		tea.RequestBackgroundColor,
		tea.RequestForegroundColor,
		tea.RequestCursorColor,
		tea.Raw(theme.SystemPaletteQuery()),
	)
}

// Init satisfies tea.Model.
func (m *Model) Init() tea.Cmd {
	var cmds []tea.Cmd
	cmds = append(cmds, m.runGitStatus())
	if cmd := m.requestSystemThemeColors(); cmd != nil {
		cmds = append(cmds, cmd)
	}
	if m.initialFile != "" {
		path := m.initialFile
		cmds = append(cmds, func() tea.Msg {
			return messages.FileSelectedMsg{Path: path}
		})
	} else if cmd := m.restoreSession(); cmd != nil {
		// No explicit file on the command line: resume the saved session for
		// this root. An explicit path always wins, so "toast foo.go" opens what
		// was asked for.
		cmds = append(cmds, cmd)
	}
	if cmd := m.pruneSessionsCmd(); cmd != nil {
		cmds = append(cmds, cmd)
	}
	return tea.Batch(cmds...)
}

// Update handles all incoming messages, routing them to the appropriate
// component(s) and orchestrating cross-component communication.
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmds []tea.Cmd

	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.ready = true
		cmds = append(cmds, m.resizeComponents()...)

	case tea.BackgroundColorMsg:
		m.theme.ApplySystemBackground(msg.Color, msg.IsDark())

	case tea.ForegroundColorMsg:
		m.theme.ApplySystemForeground(msg.Color)

	case tea.CursorColorMsg:
		m.theme.ApplySystemCursor(msg.Color)

	case uv.UnknownOscEvent:
		if index, c, ok := theme.ParseSystemPaletteResponse(string(msg)); ok {
			m.theme.ApplySystemPaletteColor(index, c)
			break
		}
		if cmd := m.handleToastOSC(string(msg)); cmd != nil {
			cmds = append(cmds, cmd)
		}

	case tea.KeyPressMsg:
		cmd := m.handleKey(msg)
		if cmd != nil {
			cmds = append(cmds, cmd)
		}

	case tea.MouseClickMsg:
		cmd := m.handleMouseClick(msg)
		if cmd != nil {
			cmds = append(cmds, cmd)
		}

	case tea.MouseReleaseMsg:
		endedSidebarDrag := m.sidebarDragging && msg.Button == tea.MouseLeft
		cmd := m.handleMouseRelease(msg)
		if cmd != nil {
			cmds = append(cmds, cmd)
		}
		if endedSidebarDrag {
			// Persist the width once the drag settles, not on every motion event.
			if saveCmd := m.scheduleSessionSave(); saveCmd != nil {
				cmds = append(cmds, saveCmd)
			}
		}

	case tea.MouseMotionMsg:
		cmd := m.handleMouseMotion(msg)
		if cmd != nil {
			cmds = append(cmds, cmd)
		}

	case tea.MouseWheelMsg:
		cmd := m.handleMouseWheel(msg)
		if cmd != nil {
			cmds = append(cmds, cmd)
		}

	case tea.PasteMsg:
		if m.headingPicker.IsOpen() {
			m.headingPicker, _ = m.headingPicker.Update(msg)
		} else if m.findReplaceOpen {
			updated, cmd := m.findReplace.Update(msg)
			m.findReplace = updated
			if !m.findReplace.IsOpen() {
				m.findReplaceOpen = false
			}
			if cmd != nil {
				cmds = append(cmds, cmd)
			}
		} else {
			cmd := m.updateFocused(msg)
			if cmd != nil {
				cmds = append(cmds, cmd)
			}
		}

	case messages.FileSelectedMsg:
		m.workspacePromptVisible = false
		closeSearch := m.searchOpen
		closeQuickOpen := m.quickOpenOpen
		cmd := m.handleFileSelected(msg)
		if cmd != nil {
			cmds = append(cmds, cmd)
		}
		if closeSearch {
			m.closeSearch()
		}
		if closeQuickOpen {
			m.closeQuickOpen()
		}

	case messages.CloseTabRequestMsg:
		cmd := m.requestCloseTab(msg.BufferID, msg.Path)
		if cmd != nil {
			cmds = append(cmds, cmd)
		}

	case messages.CloseTabConfirmedMsg:
		// The close dialog is no longer shown on tab close; this case is kept
		// for safety but should not be reached in normal operation.
		m.closeDialogOpen = false

	case messages.BufferClosedMsg:
		// Remove from openBuffers map and unwatch.
		for path, id := range m.openBuffers {
			if id == msg.BufferID {
				if m.lspMgr != nil {
					if language := m.languageForPath(path); language != "" {
						m.lspMgr.DidClose(path, language)
					}
				}
				delete(m.openBuffers, path)
				delete(m.previewByBuffer, id)
				// A cold restored tab keeps its saved state until first load; drop it
				// with the tab.
				delete(m.pendingTabState, path)
				// Preserve unsaved changes so the user can be prompted at quit.
				if snap, ok := m.bufferSnapshots[id]; ok {
					if snap.Modified() {
						m.closedSnapshots[path] = snap
					}
					delete(m.bufferSnapshots, id)
				} else if m.editor.BufferID() == id && m.editor.IsModified() {
					// Active buffer being closed — snapshot its current state.
					snap := m.editor.Snapshot()
					snap.Path = path
					m.closedSnapshots[path] = snap
				}
				if m.watcher != nil {
					_ = m.watcher.Unwatch(filepath.Dir(path))
				}
				break
			}
		}
		// Update the tab bar.
		var closeCmd tea.Cmd
		m.tabBar, closeCmd = m.tabBar.Update(msg)
		if closeCmd != nil {
			cmds = append(cmds, closeCmd)
		}
		// Switch to the new active tab, or clear the editor if none remain.
		if active := m.tabBar.ActiveTab(); active != nil {
			switchCmd := m.handleFileSelected(messages.FileSelectedMsg{Path: active.Path})
			if switchCmd != nil {
				cmds = append(cmds, switchCmd)
			}
		} else {
			// No tabs remain: reset the editor to its empty state.
			m.editor = editor.New(m.theme, m.cfg)
			sidebarW := 0
			if m.sidebarVisible {
				sidebarW = m.sidebarWidth
			}
			editorWidth := m.width - sidebarW
			if editorWidth < 0 {
				editorWidth = 0
			}
			contentHeight := m.height - 3 // tabBar + breadcrumb + statusBar
			if contentHeight < 0 {
				contentHeight = 0
			}
			updated, _ := m.editor.Update(tea.WindowSizeMsg{Width: editorWidth, Height: contentHeight})
			m.editor = updated.(editor.Model)
		}

	case messages.BufferOpenedMsg:
		var cmd tea.Cmd
		m.tabBar, cmd = m.tabBar.Update(msg)
		if cmd != nil {
			cmds = append(cmds, cmd)
		}
		m.updateBreadcrumbs(messages.ActiveBufferChangedMsg{BufferID: msg.BufferID, Path: msg.Path})
		m.updateStatusBar(messages.ActiveBufferChangedMsg{BufferID: msg.BufferID, Path: msg.Path})
		// Start git diff for the newly opened buffer
		cmds = append(cmds, m.runGitDiff(msg.BufferID, msg.Path))

	case messages.BufferModifiedMsg:
		m.tabBar, _ = m.tabBar.Update(msg)
		m.updateStatusBar(msg)

	case messages.FileSavingMsg:
		m.isSavingPath = msg.Path

	case messages.FileSavedMsg:
		if m.isSavingPath == msg.Path {
			m.isSavingPath = ""
		}
		// Remove saved file from closedSnapshots if present.
		delete(m.closedSnapshots, msg.Path)
		// Refresh git status after save
		cmds = append(cmds, m.runGitStatus())
		// If a save-then-quit was requested, quit once all saves complete.
		if m.pendingQuit {
			m.pendingQuitSaves--
			if m.pendingQuitSaves <= 0 {
				m.pendingQuit = false
				return m, tea.Batch(append(cmds, m.quitCmd())...)
			}
		}

	case messages.FileCreatedMsg:
		cmds = append(cmds, m.runGitStatus())
		cmd := m.handleFileSelected(messages.FileSelectedMsg{Path: msg.Path})
		if cmd != nil {
			cmds = append(cmds, cmd)
		}

	case messages.DirCreatedMsg:
		cmds = append(cmds, m.runGitStatus())

	case messages.FileDeletedMsg:
		cmds = append(cmds, m.runGitStatus())
		if cmd := m.forceCloseTab(msg.Path); cmd != nil {
			cmds = append(cmds, cmd)
		}
		m.fileTree, _ = m.fileTree.Update(msg)

	case messages.DirDeletedMsg:
		cmds = append(cmds, m.runGitStatus())
		prefix := msg.Path + string(filepath.Separator)
		for path := range m.openBuffers {
			if strings.HasPrefix(path, prefix) {
				if cmd := m.forceCloseTab(path); cmd != nil {
					cmds = append(cmds, cmd)
				}
			}
		}
		m.fileTree, _ = m.fileTree.Update(msg)

	case messages.FileMovedMsg:
		m.movingPath = ""
		cmds = append(cmds, m.runGitStatus())
		m.rebindMovedPath(msg)
		m.fileTree, _ = m.fileTree.Update(msg)

	case messages.SaveConfigMsg:
		if cfg, ok := msg.Config.(config.Config); ok {
			m.cfg = cfg
			_ = config.Save(cfg, m.configPath)
		}

	case messages.ActiveBufferChangedMsg:
		m.tabBar, _ = m.tabBar.Update(msg)
		m.updateBreadcrumbs(msg)
		m.updateStatusBar(msg)
		// Load the file in the editor if switching tabs
		cmd := m.handleFileSelected(messages.FileSelectedMsg{Path: msg.Path})
		if cmd != nil {
			cmds = append(cmds, cmd)
		}

	case messages.DiagnosticsUpdatedMsg:
		m.updateEditor(msg)
		m.updateStatusBar(msg)

	case messages.GitStatusUpdatedMsg:
		m.fileTree, _ = m.fileTree.Update(msg)
		m.updateStatusBar(msg)

	case messages.GitDiffUpdatedMsg:
		m.updateEditor(msg)

	case messages.CompletionResultMsg:
		m.updateEditor(msg)

	case messages.CompletionRequestMsg:
		if m.lspMgr != nil {
			if language := m.languageForPath(msg.Path); language != "" {
				m.lspMgr.Completion(msg.BufferID, msg.Generation, msg.Path, language, msg.Line, msg.Col)
			}
		}

	case messages.HoverResultMsg:
		m.updateEditor(msg)

	case messages.DefinitionRequestMsg:
		if m.lspMgr != nil {
			if language := m.languageForPath(msg.Path); language != "" {
				m.lspMgr.Definition(msg.BufferID, msg.Path, language, msg.Line, msg.Col, msg.Navigate)
			}
		}

	case messages.DefinitionResultMsg:
		if msg.Navigate {
			if cmd := m.navigateToDefinition(msg); cmd != nil {
				cmds = append(cmds, cmd)
			}
		} else {
			m.updateEditor(msg)
		}

	case messages.LSPInstallPromptMsg:
		m.lspInstall.Show(msg.Language, msg.Name)

	case messages.LSPInstallRequestMsg:
		if m.lspMgr != nil {
			go m.lspMgr.Install(msg.Language)
		}

	case messages.LSPInstallStatusMsg:
		var cmd tea.Cmd
		m.lspInstall, cmd = m.lspInstall.Update(msg)
		cmds = append(cmds, cmd)

	case messages.LSPInstallTickMsg:
		var cmd tea.Cmd
		m.lspInstall, cmd = m.lspInstall.Update(msg)
		cmds = append(cmds, cmd)

	case messages.SearchOpenMsg:
		m.openSearch()

	case messages.SearchCloseMsg:
		m.closeSearch()

	case messages.QuickOpenOpenMsg:
		cmd := m.openQuickOpen()
		if cmd != nil {
			cmds = append(cmds, cmd)
		}

	case messages.QuickOpenCloseMsg:
		m.closeQuickOpen()

	case messages.CommandPaletteOpenMsg:
		cmd := m.openCommandPalette()
		if cmd != nil {
			cmds = append(cmds, cmd)
		}

	case messages.CommandPaletteCloseMsg:
		m.closeCommandPalette()

	case messages.CommandPaletteSelectMsg:
		// Close the palette for every action except the palette itself: for
		// ActionCommandPalette, runAction toggles it closed (it is still open
		// here), and no flash is shown.
		if msg.ActionID != config.ActionCommandPalette {
			m.closeCommandPalette()
		}
		if cmd := m.runAction(msg.ActionID); cmd != nil {
			cmds = append(cmds, cmd)
		}
		// Branded confirmation flash + keybinding coach nudge.
		if msg.ActionID != config.ActionCommandPalette {
			flash := "✓ " + msg.Label
			if hint := m.cfg.Keybindings.FirstKey(msg.ActionID); hint != "" {
				flash += " — next time: " + hint
			}
			m.statusBar.SetFlash(flash)
			cmds = append(cmds, tea.Tick(statusFlashDuration, func(time.Time) tea.Msg {
				return messages.StatusFlashClearMsg{}
			}))
		}

	case messages.StatusFlashClearMsg:
		m.statusBar.ClearFlash()

	case quickopen.LoadFilesMsg:
		updated, cmd := m.quickOpen.Update(msg)
		m.quickOpen = updated
		if cmd != nil {
			cmds = append(cmds, cmd)
		}

	case messages.FindReplaceOpenMsg:
		m.openFindReplace("")

	case messages.FindReplaceCloseMsg:
		m.closeFindReplace()

	case messages.FindReplaceQueryChangedMsg:
		if cmd := m.updateEditor(msg); cmd != nil {
			cmds = append(cmds, cmd)
		}
		m.syncFindReplaceStatus()

	case messages.FindReplaceNavigateMsg:
		if cmd := m.updateEditor(msg); cmd != nil {
			cmds = append(cmds, cmd)
		}
		m.syncFindReplaceStatus()

	case messages.FindReplaceReplaceCurrentMsg:
		if cmd := m.updateEditor(msg); cmd != nil {
			cmds = append(cmds, cmd)
		}
		m.syncFindReplaceStatus()

	case messages.FindReplaceReplaceAllMsg:
		if cmd := m.updateEditor(msg); cmd != nil {
			cmds = append(cmds, cmd)
		}
		m.syncFindReplaceStatus()

	case messages.LSPServerStatusMsg:
		m.updateStatusBar(msg)
		var cmd tea.Cmd
		m.lspInstall, cmd = m.lspInstall.Update(msg)
		cmds = append(cmds, cmd)

	case messages.FileSaveFailedMsg:
		if m.isSavingPath == msg.Path {
			m.isSavingPath = ""
		}
		fmt.Fprintf(os.Stderr, "toast: save failed for %s: %v\n", msg.Path, msg.Err)

	case messages.AutoSaveTickMsg:
		// Ignore stale debounce ticks — a newer edit superseded this one.
		if msg.Generation != m.autoSaveGen {
			break
		}
		cmds = append(cmds, m.autoSaveDirtyBuffers()...)

	case messages.SessionTickMsg:
		// Ignore stale debounce ticks — a newer change superseded this one.
		if msg.Generation != m.sessionGen {
			break
		}
		if cmd := m.writeSession(); cmd != nil {
			cmds = append(cmds, cmd)
		}

	case messages.SessionSaveFailedMsg:
		// A session is advisory state: warn once and keep editing.
		if !m.sessionSaveWarned {
			m.sessionSaveWarned = true
			fmt.Fprintf(os.Stderr, "toast: session save failed: %v\n", msg.Err)
		}

	case messages.SessionDirtyMsg:
		// Handled by the session debounce at the end of Update; the tree emits
		// this when a directory is expanded or collapsed.

	case messages.FileChangedOnDiskMsg:
		// Skip git status and reload when this is our own save write, or when the
		// event is the Remove/Create pair produced by our own drag/drop rename
		// (FileMovedMsg will rebind the buffers instead).
		if m.isSavingPath == msg.Path || m.isOwnMovePath(msg.Path) {
			break
		}
		// Refresh git status on external file changes
		cmds = append(cmds, m.scheduleGitStatus())
		// If the changed file is currently open and unmodified, silently reload it.
		if msg.Path == m.editor.Path() && !m.editor.IsModified() {
			cmd := m.editor.ReloadFile(m.editor.BufferID(), msg.Path)
			if cmd != nil {
				cmds = append(cmds, cmd)
			}
		}

	case messages.DirsChangedOnDiskMsg:
		m.fileTree.ForgetChildren(msg.Removed)
		m.fileTree.RefreshDirs(msg.Dirs)
		// Drop the sidebar watch on removed directories so syncTreeWatches
		// watches a recreated one again.
		for _, p := range msg.Removed {
			if m.treeWatched[p] {
				_ = m.watcher.Unwatch(p)
				delete(m.treeWatched, p)
			}
		}
		cmds = append(cmds, m.scheduleGitStatus())

	case messages.GitStatusTickMsg:
		// Ignore stale debounce ticks — a newer change superseded this one.
		if msg.Generation != m.gitStatusGen {
			break
		}
		cmds = append(cmds, m.runGitStatus())

	case messages.MarkdownPreviewToggleMsg:
		if isMarkdownPath(m.editor.Path()) {
			m.togglePreview()
		}

	case messages.FileLoadedMsg:
		if m.lspMgr != nil {
			if language := m.languageForPath(msg.Path); language != "" {
				m.lspMgr.DidOpen(msg.Path, language, msg.Content)
			}
		}
		if m.pendingDefinition != nil && m.pendingDefinition.Path == msg.Path {
			m.updateEditor(messages.GoToPositionMsg{Line: m.pendingDefinition.Line, Col: m.pendingDefinition.Col})
			m.pendingDefinition = nil
		}
		// Restore per-buffer preview state when a file finishes loading.
		wasOpen := m.previewByBuffer[msg.BufferID]
		if isMarkdownPath(msg.Path) && wasOpen {
			m.previewOpen = true
			m.preview.SetContent(msg.Content)
		} else {
			m.previewOpen = false
		}
		m.breadcrumb.SetPreviewOpen(m.previewOpen)
		// A tab restored from a session is loaded cold on first activation; its
		// saved cursor, viewport and folds are applied now that the file is in
		// the buffer.
		if st, ok := m.pendingTabState[msg.Path]; ok {
			delete(m.pendingTabState, msg.Path)
			m.editor.ApplySessionState(st)
		}

	case messages.OpenExternalFileMsg:
		if cmd := openExternalFile(msg.Path); cmd != nil {
			cmds = append(cmds, cmd)
		}

	case messages.RevealInFileManagerMsg:
		if cmd := revealInFileManager(msg.Path); cmd != nil {
			cmds = append(cmds, cmd)
		}

	case messages.SidebarToggleMsg:
		m.sidebarVisible = !m.sidebarVisible
		cmds = append(cmds, m.resizeComponents()...)

	case messages.QuitRequestMsg:
		cmd := m.requestQuit()
		if cmd != nil {
			cmds = append(cmds, cmd)
		}

	case messages.QuitConfirmedMsg:
		m.quitDialogOpen = false
		if msg.Cancelled {
			break
		}
		if msg.Save {
			// Save every unsaved buffer (active editor + open snapshots + closed snapshots).
			var saveCmds []tea.Cmd
			if m.editor.IsModified() {
				updated, saveCmd := m.editor.Update(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
				m.editor = updated.(editor.Model)
				if saveCmd != nil {
					saveCmds = append(saveCmds, saveCmd)
				}
			}
			for bufID, snap := range m.bufferSnapshots {
				if snap.Modified() {
					saveCmd := snap.SaveToDisk(bufID, snap.Path, m.cfg, true)
					m.bufferSnapshots[bufID] = snap
					if saveCmd != nil {
						saveCmds = append(saveCmds, saveCmd)
					}
				}
			}
			for path, snap := range m.closedSnapshots {
				if snap.Modified() {
					saveCmd := snap.SaveToDisk(0, path, m.cfg, true)
					m.closedSnapshots[path] = snap
					if saveCmd != nil {
						saveCmds = append(saveCmds, saveCmd)
					}
				}
			}
			if len(saveCmds) == 0 {
				return m, m.quitCmd()
			}
			m.pendingQuit = true
			m.pendingQuitSaves = len(saveCmds)
			cmds = append(cmds, saveCmds...)
		} else {
			return m, m.quitCmd()
		}

	case messages.ThemePickerOpenMsg:
		m.themePicker = themepicker.New(m.theme, m.themeDir, m.theme.Name())
		m.themePicker, _ = m.themePicker.Init()
		m.themePickerOpen = true

	case messages.GoToLineCancelMsg:
		m.goToLineOpen = false

	case messages.GoToLineMsg:
		m.goToLineOpen = false
		// Forward to editor so it moves the cursor.
		cmd := m.updateEditor(msg)
		if cmd != nil {
			cmds = append(cmds, cmd)
		}

	case messages.HeadingSelectedMsg:
		// The preview covers the editor, so the jump would not be visible.
		if m.previewOpen {
			m.togglePreview()
		}
		m.setFocus(FocusEditor)
		if cmd := m.updateEditor(messages.GoToLineMsg{Line: msg.Line}); cmd != nil {
			cmds = append(cmds, cmd)
		}

	case messages.ThemePickerClosedMsg:
		m.themePickerOpen = false
		_ = m.theme.Reload(msg.ThemeName, m.themeDir)
		if cmd := m.requestSystemThemeColors(); cmd != nil {
			cmds = append(cmds, cmd)
		}
		m.cfg.Theme = msg.ThemeName
		_ = config.Save(m.cfg, m.configPath)

	case messages.ThemeChangedMsg:
		_ = m.theme.Reload(msg.ThemeName, m.themeDir)
		if cmd := m.requestSystemThemeColors(); cmd != nil {
			cmds = append(cmds, cmd)
		}

	case messages.SettingsOpenMsg:
		m.settings = settings.New(m.theme, m.themeDir, m.cfg)
		m.settingsOpen = true

	case messages.SettingsClosedMsg:
		m.settingsOpen = false

	case messages.SettingsChangedMsg:
		cfg := msg.Config
		if cfg.Theme != m.cfg.Theme {
			_ = m.theme.Reload(cfg.Theme, m.themeDir)
			if cmd := m.requestSystemThemeColors(); cmd != nil {
				cmds = append(cmds, cmd)
			}
		}
		sidebarChanged := cfg.Sidebar.Visible != m.sidebarVisible || cfg.Sidebar.Width != m.sidebarWidth
		m.cfg = cfg
		_ = config.Save(cfg, m.configPath)
		m.sidebarVisible = cfg.Sidebar.Visible
		m.sidebarWidth = cfg.Sidebar.Width
		if sidebarChanged {
			cmds = append(cmds, m.resizeComponents()...)
		}
		// Push the updated config into components that keep their own copy.
		if cmd := m.updateEditor(msg); cmd != nil {
			cmds = append(cmds, cmd)
		}
		ftUpdated, ftCmd := m.fileTree.Update(msg)
		m.fileTree = ftUpdated
		if ftCmd != nil {
			cmds = append(cmds, ftCmd)
		}

	default:
		// Forward unknown messages to focused component
		cmd := m.updateFocused(msg)
		if cmd != nil {
			cmds = append(cmds, cmd)
		}
	}

	// Update cursor position in status bar after any message
	m.statusBar.SetCursor(m.editor.CursorLine(), m.editor.CursorCol())

	m.syncTreeWatches()

	if sessionRelevant(msg) {
		if cmd := m.scheduleSessionSave(); cmd != nil {
			cmds = append(cmds, cmd)
		}
	}

	return m, tea.Batch(cmds...)
}

// handleKey processes key messages, checking app-level bindings first then
// forwarding to the focused component.
func (m *Model) handleKey(msg tea.KeyPressMsg) tea.Cmd {
	if m.lspInstall.Visible() {
		updated, cmd := m.lspInstall.Update(msg)
		m.lspInstall = updated
		return cmd
	}
	if m.quitDialogOpen {
		// Ctrl+Q while dialog is open force-quits without saving.
		if m.isQuit(msg) {
			m.quitDialogOpen = false
			return m.quitCmd()
		}
		updated, cmd := m.quitDialog.Update(msg)
		m.quitDialog = updated
		return cmd
	}

	if m.closeDialogOpen {
		updated, cmd := m.closeDialog.Update(msg)
		m.closeDialog = updated
		return cmd
	}

	if m.themePickerOpen {
		updated, cmd := m.themePicker.Update(msg)
		m.themePicker = updated
		return cmd
	}

	if m.settingsOpen {
		updated, cmd := m.settings.Update(msg)
		m.settings = updated
		return cmd
	}

	if m.goToLineOpen {
		updated, cmd := m.goToLine.Update(msg)
		m.goToLine = updated
		return cmd
	}

	if m.headingPicker.IsOpen() {
		if m.isEscape(msg) {
			m.headingPicker = m.headingPicker.Close()
			return nil
		}
		updated, cmd := m.headingPicker.Update(msg)
		m.headingPicker = updated
		return cmd
	}

	if m.quickOpenOpen {
		// Forward keypresses to the quick open overlay.
		if m.isEscape(msg) {
			m.closeQuickOpen()
			return nil
		}
		updated, cmd := m.quickOpen.Update(msg)
		m.quickOpen = updated
		if !m.quickOpen.IsOpen() {
			m.quickOpenOpen = false
		}
		return cmd
	}

	if m.commandPaletteOpen {
		// Forward keypresses to the command palette overlay.
		if m.isEscape(msg) {
			m.closeCommandPalette()
			return nil
		}
		if m.isCommandPalette(msg) {
			// Palette toggle key closes it again.
			m.closeCommandPalette()
			return nil
		}
		updated, cmd := m.commandPalette.Update(msg)
		m.commandPalette = updated
		if !m.commandPalette.IsOpen() {
			m.commandPaletteOpen = false
		}
		return cmd
	}

	if m.findReplaceOpen {
		if m.isEscape(msg) {
			m.closeFindReplace()
			return nil
		}
		if m.isFindReplace(msg) {
			m.openFindReplace("")
			return nil
		}
		updated, cmd := m.findReplace.Update(msg)
		m.findReplace = updated
		if !m.findReplace.IsOpen() {
			m.findReplaceOpen = false
		}
		return cmd
	}

	if m.workspacePromptVisible {
		// The Select Workspace button owns the keyboard; quit still works.
		if m.isQuit(msg) {
			return m.requestQuit()
		}
		if msg.String() == "enter" {
			return requestWorkspacePickerCmd()
		}
		if msg.String() == "esc" {
			m.workspacePromptVisible = false
		}
		return nil
	}

	// App-level keys always checked first. Every case delegates to runAction so
	// the command palette triggers the exact same code paths as the keybindings.
	switch {
	case m.isQuit(msg):
		return m.runAction(config.ActionQuit)

	case m.isToggleSidebar(msg):
		return m.runAction(config.ActionToggleSidebar)

	case m.isCloseTab(msg):
		return m.runAction(config.ActionCloseTab)

	case m.isSearch(msg):
		return m.runAction(config.ActionSearch)

	case m.isFindReplace(msg):
		return m.runAction(config.ActionFindReplace)

	case m.isGoToLine(msg):
		return m.runAction(config.ActionGoToLine)

	case m.isGoToHeading(msg):
		return m.runAction(config.ActionGoToHeading)

	case m.isQuickOpen(msg):
		return m.runAction(config.ActionQuickOpen)

	case m.isCommandPalette(msg):
		return m.runAction(config.ActionCommandPalette)

	case m.isSettings(msg):
		return m.runAction(config.ActionOpenSettings)

	case m.isGoToDefinition(msg):
		return m.runAction(config.ActionGoToDefinition)

	case m.isToggleFold(msg):
		return m.runAction(config.ActionToggleFold)

	case m.isFoldAll(msg):
		return m.runAction(config.ActionFoldAll)

	case m.isUnfoldAll(msg):
		return m.runAction(config.ActionUnfoldAll)

	case m.isTriggerCompletion(msg):
		return m.runAction(config.ActionTriggerCompletion)

	case m.isMarkdownPreview(msg):
		return m.runAction(config.ActionMarkdownPreview)

	case m.isNextTab(msg):
		return m.runAction(config.ActionNextTab)

	case m.isPrevTab(msg):
		return m.runAction(config.ActionPrevTab)

	case m.isEscape(msg):
		if m.searchOpen {
			m.closeSearch()
			return nil
		}
		// Escape must always dismiss the filetree's transient interactions
		// (context menu, inline create input, delete dialog) no matter which
		// component currently has focus — the user right-clicked to start a
		// file/folder creation and must be able to escape from it even after
		// clicking into the editor.
		if m.fileTree.HasTransientInteraction() {
			var cmd tea.Cmd
			m.fileTree, cmd = m.fileTree.Update(msg)
			return cmd
		}
		if m.focus == FocusFileTree {
			m.setFocus(FocusEditor)
			return nil
		}

	case m.isToggleFocus(msg):
		return m.runAction(config.ActionToggleFocus)
	}

	// Forward to focused component.
	return m.updateFocused(msg)
}

// runAction executes an action identified by a config.Action* constant. It
// backs both the app-level keybindings (the switch in Update) and the command
// palette, so every keybinding-able action is also a palette command.
func (m *Model) runAction(action string) tea.Cmd {
	switch action {
	case config.ActionQuit:
		return m.requestQuit()

	case config.ActionToggleSidebar:
		m.sidebarVisible = !m.sidebarVisible
		cmds := m.resizeComponents()
		return tea.Batch(cmds...)

	case config.ActionCloseTab:
		if tab := m.tabBar.ActiveTab(); tab != nil {
			return m.requestCloseTab(tab.BufferID, tab.Path)
		}
		return nil

	case config.ActionSearch:
		m.openSearch()
		return nil

	case config.ActionFindReplace:
		m.openFindReplace(m.editor.SelectedText())
		return nil

	case config.ActionGoToLine:
		m.goToLine = m.goToLine.Open(m.editor.LineCount())
		m.goToLineOpen = true
		return nil

	case config.ActionGoToHeading:
		m.headingPicker = m.headingPicker.Open(m.editor.Headings(), m.editor.CursorLine())
		return nil

	case config.ActionQuickOpen:
		return m.openQuickOpen()

	case config.ActionCommandPalette:
		if m.commandPaletteOpen {
			m.closeCommandPalette()
			return nil
		}
		return m.openCommandPalette()

	case config.ActionOpenSettings:
		if m.settingsOpen {
			m.settingsOpen = false
		} else {
			m.settings = settings.New(m.theme, m.themeDir, m.cfg)
			m.settingsOpen = true
		}
		return nil

	case config.ActionThemePicker:
		return func() tea.Msg { return messages.ThemePickerOpenMsg{} }

	case config.ActionGoToDefinition:
		if m.editor.Path() == "" {
			return nil
		}
		return func() tea.Msg {
			return messages.DefinitionRequestMsg{
				BufferID: m.editor.BufferID(), Path: m.editor.Path(),
				Line: m.editor.CursorLine(), Col: m.editor.CursorCol(), Navigate: true,
			}
		}

	case config.ActionTriggerCompletion:
		if m.focus != FocusEditor || m.editor.Path() == "" {
			return nil
		}
		return func() tea.Msg {
			return messages.CompletionRequestMsg{
				BufferID: m.editor.BufferID(), Generation: m.editor.BufferGeneration(), Path: m.editor.Path(),
				Line: m.editor.CursorLine(), Col: m.editor.CursorCol(),
			}
		}

	case config.ActionMarkdownPreview:
		if isMarkdownPath(m.editor.Path()) {
			m.togglePreview()
		}
		return nil

	case config.ActionToggleFold:
		if m.editor.Path() == "" {
			return nil
		}
		m.setFocus(FocusEditor)
		m.editor.ToggleFold()
		return nil

	case config.ActionFoldAll:
		if m.editor.Path() == "" {
			return nil
		}
		m.setFocus(FocusEditor)
		m.editor.FoldAll()
		return nil

	case config.ActionUnfoldAll:
		if m.editor.Path() == "" {
			return nil
		}
		m.setFocus(FocusEditor)
		m.editor.UnfoldAll()
		return nil

	case config.ActionNextTab:
		return m.tabBar.NextTab()

	case config.ActionPrevTab:
		return m.tabBar.PrevTab()

	case config.ActionToggleFocus:
		if m.focus == FocusFileTree {
			m.setFocus(FocusEditor)
		} else {
			m.setFocus(FocusFileTree)
		}
		return nil

	case config.ActionSave:
		// Editor-owned action: ensure editor focus, then synthesize the ctrl+s
		// keypress, mirroring the save-on-quit path in Update.
		if m.editor.Path() == "" {
			return nil
		}
		m.setFocus(FocusEditor)
		updated, saveCmd := m.editor.Update(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
		m.editor = updated.(editor.Model)
		return saveCmd

	case config.ActionUndo:
		if m.editor.Path() == "" {
			return nil
		}
		m.setFocus(FocusEditor)
		updated, _ := m.editor.Update(tea.KeyPressMsg{Code: 'z', Mod: tea.ModCtrl})
		m.editor = updated.(editor.Model)
		return nil

	case config.ActionRedo:
		if m.editor.Path() == "" {
			return nil
		}
		m.setFocus(FocusEditor)
		updated, _ := m.editor.Update(tea.KeyPressMsg{Code: 'y', Mod: tea.ModCtrl})
		m.editor = updated.(editor.Model)
		return nil

	default:
		return nil
	}
}

// requestCloseTab checks if the buffer is modified and either closes it
// immediately or opens the confirmation dialog.
// requestQuit checks for unsaved changes and either quits immediately or opens
// the quit confirmation dialog.
// unsavedFiles returns the count of files with unsaved changes and the path
// of one representative file (for single-file dialog titles).
func (m *Model) unsavedFiles() (count int, path string) {
	if m.editor.IsModified() {
		count++
		path = m.editor.Path()
	}
	for _, snap := range m.bufferSnapshots {
		if snap.Modified() {
			count++
			if path == "" {
				path = snap.Path
			}
		}
	}
	for _, snap := range m.closedSnapshots {
		if snap.Modified() {
			count++
			if path == "" {
				path = snap.Path
			}
		}
	}
	return count, path
}

func (m *Model) requestQuit() tea.Cmd {
	count, path := m.unsavedFiles()
	if count == 0 {
		return m.quitCmd()
	}
	m.quitDialog = quitdialog.New(m.theme, path, count)
	m.quitDialogOpen = true
	return nil
}

func (m *Model) requestCloseTab(bufferID int, path string) tea.Cmd {
	// Always close immediately — unsaved changes are preserved in closedSnapshots
	// and the user will be prompted at quit time.
	return func() tea.Msg {
		return messages.BufferClosedMsg{BufferID: bufferID}
	}
}

// forceCloseTab closes the tab for path without prompting to save.
// It removes the entry from openBuffers, tells the tab bar, and switches focus.
func (m *Model) forceCloseTab(path string) tea.Cmd {
	bufID, ok := m.openBuffers[path]
	if !ok {
		return nil
	}
	delete(m.openBuffers, path)
	if m.lspMgr != nil {
		if language := m.languageForPath(path); language != "" {
			m.lspMgr.DidClose(path, language)
		}
	}
	if m.watcher != nil {
		_ = m.watcher.Unwatch(filepath.Dir(path))
	}
	var closeCmd tea.Cmd
	m.tabBar, closeCmd = m.tabBar.Update(messages.BufferClosedMsg{BufferID: bufID})
	if active := m.tabBar.ActiveTab(); active != nil {
		switchCmd := m.handleFileSelected(messages.FileSelectedMsg{Path: active.Path})
		return tea.Batch(closeCmd, switchCmd)
	}
	// No tabs remain: reset editor
	m.editor = editor.New(m.theme, m.cfg)
	sidebarW := 0
	if m.sidebarVisible {
		sidebarW = m.sidebarWidth
	}
	editorWidth := m.width - sidebarW
	if editorWidth < 0 {
		editorWidth = 0
	}
	contentHeight := m.height - 3
	if contentHeight < 0 {
		contentHeight = 0
	}
	updated, _ := m.editor.Update(tea.WindowSizeMsg{Width: editorWidth, Height: contentHeight})
	m.editor = updated.(editor.Model)
	return closeCmd
}

// rebindMovedPath updates every open buffer, tab, snapshot, language-server
// document, and watcher entry that lived under a path renamed on disk. The
// buffer ID is preserved so edits, undo history, and per-buffer snapshots
// survive the move; only path-keyed state is rebased.
func (m *Model) rebindMovedPath(msg messages.FileMovedMsg) {
	sep := string(filepath.Separator)

	rebase := func(p string) (string, bool) {
		if p == msg.OldPath {
			return msg.NewPath, true
		}
		if msg.IsDir && strings.HasPrefix(p, msg.OldPath+sep) {
			return msg.NewPath + strings.TrimPrefix(p, msg.OldPath), true
		}
		return "", false
	}

	type move struct {
		oldPath string
		newPath string
		bufID   int
	}
	// Collect first so the openBuffers map is not mutated during iteration.
	var moves []move
	for path, id := range m.openBuffers {
		if newPath, ok := rebase(path); ok {
			moves = append(moves, move{oldPath: path, newPath: newPath, bufID: id})
		}
	}

	for _, mv := range moves {
		delete(m.openBuffers, mv.oldPath)
		m.openBuffers[mv.newPath] = mv.bufID

		// A cold restored tab keeps its saved state keyed by path, so it has to
		// follow the rename too.
		if st, ok := m.pendingTabState[mv.oldPath]; ok {
			delete(m.pendingTabState, mv.oldPath)
			m.pendingTabState[mv.newPath] = st
		}

		pathMsg := messages.BufferPathChangedMsg{
			BufferID: mv.bufID,
			OldPath:  mv.oldPath,
			NewPath:  mv.newPath,
		}
		m.tabBar, _ = m.tabBar.Update(pathMsg)
		active := m.editor.BufferID() == mv.bufID
		if active {
			m.editor.SetPath(mv.newPath)
			m.updateBreadcrumbs(pathMsg)
			m.updateStatusBar(pathMsg)
		} else if snap, ok := m.bufferSnapshots[mv.bufID]; ok {
			snap.Path = mv.newPath
			m.bufferSnapshots[mv.bufID] = snap
		}

		// Re-open the renamed document so diagnostics/completions keep working.
		if m.lspMgr != nil {
			if lang := m.languageForPath(mv.oldPath); lang != "" {
				content := ""
				if active {
					content = m.editor.Content()
				} else if snap, ok := m.bufferSnapshots[mv.bufID]; ok {
					content = snap.Content()
				}
				m.lspMgr.DidClose(mv.oldPath, lang)
				m.lspMgr.DidOpen(mv.newPath, lang, content)
			}
		}

		// Follow the moved file with the filesystem watcher.
		if m.watcher != nil {
			_ = m.watcher.Unwatch(filepath.Dir(mv.oldPath))
			_ = m.watcher.Watch(filepath.Dir(mv.newPath))
		}
	}

	// Re-key snapshots for files that were closed after editing at the old path.
	for path, snap := range m.closedSnapshots {
		if newPath, ok := rebase(path); ok {
			delete(m.closedSnapshots, path)
			snap.Path = newPath
			m.closedSnapshots[newPath] = snap
		}
	}
}

// isOwnMovePath reports whether path is the source (or under the source) of a
// sidebar drag/drop rename currently being completed, so its watcher events
// can be ignored until FileMovedMsg rebinds the buffers.
func (m *Model) isOwnMovePath(path string) bool {
	if m.movingPath == "" {
		return false
	}
	return path == m.movingPath || strings.HasPrefix(path, m.movingPath+string(filepath.Separator))
}

// handleMouseClick routes mouse click events to the appropriate component based on position.
func (m *Model) handleMouseClick(msg tea.MouseClickMsg) tea.Cmd {
	if m.workspacePromptVisible {
		// Only clicks on the Select Workspace button itself open the picker.
		if bx, by, bw, bh := m.workspaceButtonRect(); msg.X >= bx && msg.X < bx+bw && msg.Y >= by && msg.Y < by+bh {
			return requestWorkspacePickerCmd()
		}
		return nil
	}
	if m.headingPicker.IsOpen() {
		// A click dismisses the picker and goes no further: on a tab it would
		// switch files while the picker still lists the old one's headings.
		m.headingPicker = m.headingPicker.Close()
		return nil
	}
	if m.lspInstall.Visible() {
		ow, oh := m.lspInstall.Dimensions()
		startX := m.width - ow - 1
		startY := m.height - oh - 1
		if startX < 0 {
			startX = 0
		}
		if startY < 0 {
			startY = 0
		}
		if msg.X >= startX && msg.X < startX+ow && msg.Y >= startY && msg.Y < startY+oh {
			local := tea.MouseClickMsg{Button: msg.Button, Mod: msg.Mod, X: msg.X - startX, Y: msg.Y - startY}
			updated, cmd := m.lspInstall.Update(local)
			m.lspInstall = updated
			return cmd
		}
	}
	if m.quitDialogOpen {
		ow, oh := m.quitDialog.Dimensions()
		startX := (m.width - ow) / 2
		startY := (m.height - oh) / 2
		if startX < 0 {
			startX = 0
		}
		if startY < 0 {
			startY = 0
		}
		localX := msg.X - startX
		localY := msg.Y - startY
		if localX < 0 || localX >= ow || localY < 0 || localY >= oh {
			// Click outside the dialog: cancel.
			return func() tea.Msg { return messages.QuitConfirmedMsg{Cancelled: true} }
		}
		local := tea.MouseClickMsg{Button: msg.Button, X: localX, Y: localY}
		updated, cmd := m.quitDialog.Update(local)
		m.quitDialog = updated
		return cmd
	}

	if m.settingsOpen {
		ow, oh := m.settings.Dimensions()
		startX := (m.width - ow) / 2
		startY := (m.height - oh) / 2
		if startX < 0 {
			startX = 0
		}
		if startY < 0 {
			startY = 0
		}
		localX := msg.X - startX
		localY := msg.Y - startY
		if localX < 0 || localX >= ow || localY < 0 || localY >= oh {
			// Click outside the dialog: close it.
			return func() tea.Msg { return messages.SettingsClosedMsg{} }
		}
		local := tea.MouseClickMsg{Button: msg.Button, Mod: msg.Mod, X: localX, Y: localY}
		updated, cmd := m.settings.Update(local)
		m.settings = updated
		return cmd
	}

	if m.themePickerOpen {
		ow, oh := m.themePicker.Dimensions()
		startX := (m.width - ow) / 2
		startY := (m.height - oh) / 2
		if startX < 0 {
			startX = 0
		}
		if startY < 0 {
			startY = 0
		}
		localX := msg.X - startX
		localY := msg.Y - startY
		if localX < 0 || localX >= ow || localY < 0 || localY >= oh {
			// Click outside the picker: revert and close.
			orig := m.themePicker.ActiveTheme()
			return func() tea.Msg { return messages.ThemePickerClosedMsg{ThemeName: orig} }
		}
		local := tea.MouseClickMsg{Button: msg.Button, X: localX, Y: localY}
		updated, cmd := m.themePicker.Update(local)
		m.themePicker = updated
		return cmd
	}

	if m.findReplaceOpen {
		ow, oh := m.findReplace.Dimensions()
		startX := (m.width - ow) / 2
		startY := (m.height - oh) / 2
		if startX < 0 {
			startX = 0
		}
		if startY < 0 {
			startY = 0
		}
		localX := msg.X - startX
		localY := msg.Y - startY
		if localX >= 0 && localX < ow && localY >= 0 && localY < oh {
			local := tea.MouseClickMsg{Button: msg.Button, Mod: msg.Mod, X: localX, Y: localY}
			updated, cmd := m.findReplace.Update(local)
			m.findReplace = updated
			return cmd
		}
	}

	// If delete dialog is open in the filetree, forward all left-clicks to it.
	if msg.Button == tea.MouseLeft && m.fileTree.HasDeleteDialog() {
		var cmd tea.Cmd
		m.fileTree, cmd = m.fileTree.Update(msg)
		return cmd
	}

	tabBarHeight := 1
	statusBarHeight := 1
	breadcrumbHeight := 1

	sidebarW := 0
	if m.sidebarVisible {
		sidebarW = m.sidebarWidth
	}

	x := msg.Mouse().X
	y := msg.Mouse().Y

	// Context menu takes precedence over regular region routing: the box can
	// overhang the sidebar edge and is drawn above the editor, so a click on that
	// overhang must reach the tree (which owns the menu) instead of the editor.
	// Menu bounds are content-relative, so compare against contentY.
	contentY := y - tabBarHeight
	if menuX, menuY, menuW, menuH, ok := m.fileTree.ContextMenuBounds(); ok {
		if x >= menuX && x < menuX+menuW && contentY >= menuY && contentY < menuY+menuH {
			adjustedMsg := tea.MouseClickMsg{
				Button: msg.Button,
				Mod:    msg.Mod,
				X:      x,
				Y:      contentY,
			}
			var cmd tea.Cmd
			m.fileTree, cmd = m.fileTree.Update(adjustedMsg)
			return cmd
		}
	}

	// Handle sidebar resize drag start
	if msg.Button == tea.MouseLeft && m.sidebarVisible {
		if x >= sidebarW-1 && x <= sidebarW+1 && y > tabBarHeight && y < m.height-statusBarHeight {
			m.sidebarDragging = true
			m.dragStartX = x
			m.dragStartWidth = m.sidebarWidth
			return nil
		}
	}

	// Route click to appropriate component region
	if y == 0 {
		// Tab bar
		var cmd tea.Cmd
		m.tabBar, cmd = m.tabBar.Update(msg)
		return cmd
	}

	if y >= m.height-statusBarHeight {
		// Normalize Y to 0 — statusbar occupies exactly one row and
		// its click handler expects row-local coordinates.
		normalizedMsg := tea.MouseClickMsg{Button: msg.Button, Mod: msg.Mod, X: x, Y: 0}
		updated, cmd := m.statusBar.Update(normalizedMsg)
		m.statusBar = updated.(statusbar.Model)
		return cmd
	}

	if m.sidebarVisible && x < sidebarW {
		m.setFocus(FocusFileTree)
		adjustedMsg := tea.MouseClickMsg{
			Button: msg.Button,
			Mod:    msg.Mod,
			X:      x,
			Y:      contentY,
		}
		var cmd tea.Cmd
		m.fileTree, cmd = m.fileTree.Update(adjustedMsg)
		return cmd
	}

	editorX := x - sidebarW
	if editorX < 0 {
		editorX = 0
	}

	if y == tabBarHeight && !m.searchOpen {
		m.setFocus(FocusEditor)
		// Forward to breadcrumbs so the preview button can handle clicks.
		crumbMsg := tea.MouseClickMsg{Button: msg.Button, Mod: msg.Mod, X: editorX, Y: 0}
		updated, cmd := m.breadcrumb.Update(crumbMsg)
		m.breadcrumb = updated.(breadcrumbs.Model)
		if cmd != nil {
			return cmd
		}
		return nil
	}

	adjustedY := contentY - breadcrumbHeight
	if adjustedY < 0 {
		adjustedY = 0
	}

	if m.searchOpen {
		m.setFocus(FocusSearch)
		adjustedMsg := tea.MouseClickMsg{
			Button: msg.Button,
			Mod:    msg.Mod,
			X:      editorX,
			Y:      adjustedY,
		}
		var cmd tea.Cmd
		m.search, cmd = m.search.Update(adjustedMsg)
		return cmd
	}

	m.setFocus(FocusEditor)
	adjustedMsg := tea.MouseClickMsg{
		Button: msg.Button,
		Mod:    msg.Mod,
		X:      editorX,
		Y:      adjustedY,
	}
	updated, cmd := m.editor.Update(adjustedMsg)
	m.editor = updated.(editor.Model)
	return cmd
}

// handleMouseRelease handles mouse button release events (ends sidebar drag and editor drag).
func (m *Model) handleMouseRelease(msg tea.MouseReleaseMsg) tea.Cmd {
	if m.themePickerOpen || m.closeDialogOpen || m.settingsOpen {
		return nil
	}
	if msg.Button == tea.MouseLeft {
		m.sidebarDragging = false
	}
	tabBarHeight := 1
	statusBarHeight := 1
	breadcrumbHeight := 1

	sidebarW := 0
	if m.sidebarVisible {
		sidebarW = m.sidebarWidth
	}

	x := msg.Mouse().X
	y := msg.Mouse().Y

	// A release that ends a sidebar file drag is always routed to the file
	// tree — even on the tab bar or status bar rows, where it cancels the drag
	// instead of dropping on an off-screen row.
	if msg.Button == tea.MouseLeft && m.fileTree.IsDragging() {
		m.movingPath = m.fileTree.DragSourcePath()
		treeY := y - tabBarHeight
		if y <= 0 || y >= m.height-statusBarHeight {
			treeY = -1 // outside the viewport: cancel, do not move
		}
		var cmd tea.Cmd
		m.fileTree, cmd = m.fileTree.Update(tea.MouseReleaseMsg{
			Button: msg.Button,
			Mod:    msg.Mod,
			X:      x,
			Y:      treeY,
		})
		if cmd == nil {
			m.movingPath = "" // drag cancelled or failed; nothing to rebind
		}
		return cmd
	}

	// A release that ends an editor selection drag always goes to the editor,
	// even when the pointer is over the tab bar, breadcrumbs, or status bar, so
	// the drag state and auto-scroll loop are torn down.
	if msg.Button == tea.MouseLeft && m.editor.IsDraggingSelection() {
		editorX := x - sidebarW
		if editorX < 0 {
			editorX = 0
		}
		adjustedMsg := tea.MouseReleaseMsg{
			Button: msg.Button,
			Mod:    msg.Mod,
			X:      editorX,
			Y:      y - tabBarHeight - breadcrumbHeight,
		}
		updated, cmd := m.editor.Update(adjustedMsg)
		m.editor = updated.(editor.Model)
		return cmd
	}

	// Route tab bar row to tab bar (close button × and middle-click).
	if y == 0 {
		var cmd tea.Cmd
		m.tabBar, cmd = m.tabBar.Update(msg)
		return cmd
	}

	if y >= m.height-statusBarHeight {
		return nil
	}

	contentY := y - tabBarHeight

	// Route plain clicks over the sidebar to the file tree so they activate on
	// release.
	if m.sidebarVisible && x < sidebarW {
		adjustedMsg := tea.MouseReleaseMsg{
			Button: msg.Button,
			Mod:    msg.Mod,
			X:      x,
			Y:      contentY,
		}
		var cmd tea.Cmd
		m.fileTree, cmd = m.fileTree.Update(adjustedMsg)
		return cmd
	}

	if m.searchOpen {
		editorX := x - sidebarW
		if editorX < 0 {
			editorX = 0
		}
		adjustedY := contentY - breadcrumbHeight
		if adjustedY < 0 {
			adjustedY = 0
		}
		adjustedMsg := tea.MouseReleaseMsg{
			Button: msg.Button,
			Mod:    msg.Mod,
			X:      editorX,
			Y:      adjustedY,
		}
		var cmd tea.Cmd
		m.search, cmd = m.search.Update(adjustedMsg)
		return cmd
	}

	// Forward release to editor so it can reset its drag state.
	editorX := x - sidebarW
	if editorX < 0 {
		editorX = 0
	}
	adjustedY := contentY - breadcrumbHeight
	if adjustedY < 0 {
		adjustedY = 0
	}
	adjustedMsg := tea.MouseReleaseMsg{
		Button: msg.Button,
		Mod:    msg.Mod,
		X:      editorX,
		Y:      adjustedY,
	}
	updated, cmd := m.editor.Update(adjustedMsg)
	m.editor = updated.(editor.Model)
	return cmd
}

// handleMouseWheel routes scroll-wheel events to the component under the pointer.
func (m *Model) handleMouseWheel(msg tea.MouseWheelMsg) tea.Cmd {
	if m.themePickerOpen || m.closeDialogOpen || m.settingsOpen {
		return nil
	}
	tabBarHeight := 1
	statusBarHeight := 1
	breadcrumbHeight := 1

	sidebarW := 0
	if m.sidebarVisible {
		sidebarW = m.sidebarWidth
	}

	x := msg.Mouse().X
	y := msg.Mouse().Y

	if y == 0 || y >= m.height-statusBarHeight {
		return nil
	}

	contentY := y - tabBarHeight

	// Context menu takes precedence over region routing: the box can overhang the
	// sidebar edge, and a wheel there should scroll the menu viewport rather than
	// the editor. Menu bounds are content-relative, so compare against contentY.
	if menuX, menuY, menuW, menuH, ok := m.fileTree.ContextMenuBounds(); ok {
		if x >= menuX && x < menuX+menuW && contentY >= menuY && contentY < menuY+menuH {
			adjustedMsg := tea.MouseWheelMsg{
				Button: msg.Button,
				Mod:    msg.Mod,
				X:      x,
				Y:      contentY,
			}
			var cmd tea.Cmd
			m.fileTree, cmd = m.fileTree.Update(adjustedMsg)
			return cmd
		}
	}

	if m.sidebarVisible && x < sidebarW {
		adjustedMsg := tea.MouseWheelMsg{
			Button: msg.Button,
			Mod:    msg.Mod,
			X:      x,
			Y:      contentY,
		}
		var cmd tea.Cmd
		m.fileTree, cmd = m.fileTree.Update(adjustedMsg)
		return cmd
	}

	editorX := x - sidebarW
	if editorX < 0 {
		editorX = 0
	}
	adjustedY := contentY - breadcrumbHeight
	if adjustedY < 0 {
		adjustedY = 0
	}
	adjustedMsg := tea.MouseWheelMsg{
		Button: msg.Button,
		Mod:    msg.Mod,
		X:      editorX,
		Y:      adjustedY,
	}

	if m.searchOpen {
		var cmd tea.Cmd
		m.search, cmd = m.search.Update(adjustedMsg)
		return cmd
	}
	if m.previewOpen {
		var cmd tea.Cmd
		m.preview, cmd = m.preview.Update(adjustedMsg)
		return cmd
	}
	updated, cmd := m.editor.Update(adjustedMsg)
	m.editor = updated.(editor.Model)
	return cmd
}

// handleMouseMotion routes mouse motion events, handling sidebar drag.
func (m *Model) handleMouseMotion(msg tea.MouseMotionMsg) tea.Cmd {
	if m.themePickerOpen {
		return nil
	}
	if m.settingsOpen {
		// Route hover into the dialog so the selection follows the pointer.
		ow, oh := m.settings.Dimensions()
		startX := (m.width - ow) / 2
		startY := (m.height - oh) / 2
		if startX < 0 {
			startX = 0
		}
		if startY < 0 {
			startY = 0
		}
		x := msg.Mouse().X
		y := msg.Mouse().Y
		localX := x - startX
		localY := y - startY
		if localX >= 0 && localX < ow && localY >= 0 && localY < oh {
			local := tea.MouseMotionMsg{Button: msg.Button, Mod: msg.Mod, X: localX, Y: localY}
			updated, cmd := m.settings.Update(local)
			m.settings = updated
			return cmd
		}
		return nil
	}
	tabBarHeight := 1
	statusBarHeight := 1
	breadcrumbHeight := 1

	sidebarW := 0
	if m.sidebarVisible {
		sidebarW = m.sidebarWidth
	}

	x := msg.Mouse().X
	y := msg.Mouse().Y

	if m.sidebarDragging {
		delta := x - m.dragStartX
		newWidth := m.dragStartWidth + delta
		if newWidth < 15 {
			newWidth = 15
		}
		if newWidth > m.width/2 {
			newWidth = m.width / 2
		}
		m.sidebarWidth = newWidth
		cmds := m.resizeComponents()
		return tea.Batch(cmds...)
	}

	// Keep feeding motion to the file tree while a file drag is in flight — even
	// when the pointer leaves the sidebar — so the drop target updates or clears.
	if m.fileTree.IsDragging() {
		adjustedMsg := tea.MouseMotionMsg{
			Button: msg.Button,
			Mod:    msg.Mod,
			X:      x,
			Y:      y - tabBarHeight,
		}
		var cmd tea.Cmd
		m.fileTree, cmd = m.fileTree.Update(adjustedMsg)
		return cmd
	}

	// An in-flight editor selection drag owns the pointer until release. Motion
	// and release events must keep reaching the editor even when the pointer
	// crosses the tab bar, breadcrumbs, or status bar, otherwise the selection
	// freezes at whatever row it had when the pointer left the text area. The
	// editor clamps the pointer row to its viewport and scrolls on its own.
	if m.editor.IsDraggingSelection() {
		return m.routeMotionToEditor(x, y, msg)
	}

	// Route motion to appropriate component region
	if y == 0 {
		var cmd tea.Cmd
		m.tabBar, cmd = m.tabBar.Update(msg)
		return cmd
	}

	if y >= m.height-statusBarHeight {
		return nil
	}

	contentY := y - tabBarHeight

	// Context menu hover: route motion to the file tree whenever the pointer is
	// inside the open menu's box, even if it extends past the sidebar edge.
	if menuX, menuY, menuW, menuH, ok := m.fileTree.ContextMenuBounds(); ok {
		if x >= menuX && x < menuX+menuW && contentY >= menuY && contentY < menuY+menuH {
			adjustedMsg := tea.MouseMotionMsg{
				Button: msg.Button,
				Mod:    msg.Mod,
				X:      x,
				Y:      contentY,
			}
			var cmd tea.Cmd
			m.fileTree, cmd = m.fileTree.Update(adjustedMsg)
			return cmd
		}
	}

	if m.sidebarVisible && x < sidebarW {
		adjustedMsg := tea.MouseMotionMsg{
			Button: msg.Button,
			Mod:    msg.Mod,
			X:      x,
			Y:      contentY,
		}
		var cmd tea.Cmd
		m.fileTree, cmd = m.fileTree.Update(adjustedMsg)
		return cmd
	}

	editorX := x - sidebarW
	if editorX < 0 {
		editorX = 0
	}

	if y == tabBarHeight && !m.searchOpen {
		return nil
	}

	adjustedY := contentY - breadcrumbHeight
	if adjustedY < 0 {
		adjustedY = 0
	}

	if m.searchOpen {
		adjustedMsg := tea.MouseMotionMsg{
			Button: msg.Button,
			Mod:    msg.Mod,
			X:      editorX,
			Y:      adjustedY,
		}
		var cmd tea.Cmd
		m.search, cmd = m.search.Update(adjustedMsg)
		return cmd
	}

	adjustedMsg := tea.MouseMotionMsg{
		Button: msg.Button,
		Mod:    msg.Mod,
		X:      editorX,
		Y:      adjustedY,
	}
	updated, cmd := m.editor.Update(adjustedMsg)
	m.editor = updated.(editor.Model)
	return cmd
}

// routeMotionToEditor forwards a motion event to the editor as editor-local
// coordinates, without the region gating used for ordinary hover routing. It is
// used while a selection drag is in flight so the drag keeps tracking the
// pointer across the tab bar, breadcrumbs, and status bar.
func (m *Model) routeMotionToEditor(x, y int, msg tea.MouseMotionMsg) tea.Cmd {
	sidebarW := 0
	if m.sidebarVisible {
		sidebarW = m.sidebarWidth
	}
	editorX := x - sidebarW
	if editorX < 0 {
		editorX = 0
	}
	// tabBar + breadcrumb rows sit above the editor's own row 0.
	editorY := y - 2
	adjustedMsg := tea.MouseMotionMsg{
		Button: msg.Button,
		Mod:    msg.Mod,
		X:      editorX,
		Y:      editorY,
	}
	updated, cmd := m.editor.Update(adjustedMsg)
	m.editor = updated.(editor.Model)
	return cmd
}

// handleFileSelected opens a file when selected from file tree or search.
func (m *Model) handleFileSelected(msg messages.FileSelectedMsg) tea.Cmd {
	path := msg.Path

	// Save the current buffer's state before switching away from it, but only
	// if it is still open. When called from BufferClosedMsg the editor still
	// holds the closed buffer; saving it here would duplicate the entry that
	// BufferClosedMsg already moved to closedSnapshots.
	if curID := m.editor.BufferID(); curID != 0 {
		for _, id := range m.openBuffers {
			if id == curID {
				m.bufferSnapshots[curID] = m.editor.Snapshot()
				break
			}
		}
	}

	// Check if file is already open
	if bufID, ok := m.openBuffers[path]; ok {
		// Switch to existing buffer
		m.tabBar, _ = m.tabBar.Update(messages.ActiveBufferChangedMsg{BufferID: bufID, Path: path})
		m.updateBreadcrumbs(messages.ActiveBufferChangedMsg{BufferID: bufID, Path: path})
		m.updateStatusBar(messages.ActiveBufferChangedMsg{BufferID: bufID, Path: path})
		m.setFocus(FocusEditor)
		// Restore saved buffer state if available, otherwise load from disk.
		if snap, ok := m.bufferSnapshots[bufID]; ok {
			delete(m.bufferSnapshots, bufID)
			m.editor.RestoreSnapshot(snap, bufID, path)
			return nil
		}
		cmd := m.editor.OpenFile(bufID, path)
		return cmd
	}

	// Assign a new buffer ID
	bufID := m.nextBufferID
	m.nextBufferID++
	m.openBuffers[path] = bufID

	// If this file was previously closed with unsaved changes, restore from
	// the preserved snapshot instead of loading the (older) on-disk content.
	if snap, ok := m.closedSnapshots[path]; ok {
		delete(m.closedSnapshots, path)
		m.editor.RestoreSnapshot(snap, bufID, path)
		openCmd := func() tea.Msg {
			return messages.BufferOpenedMsg{BufferID: bufID, Path: path}
		}
		if m.watcher != nil {
			_ = m.watcher.Watch(filepath.Dir(path))
		}
		if m.lspMgr != nil {
			lang := m.languageForPath(path)
			if lang != "" {
				m.lspMgr.DidOpen(path, lang, m.editor.Content())
			}
		}
		m.setFocus(FocusEditor)
		return openCmd
	}

	// Open file in editor
	cmd := m.editor.OpenFile(bufID, path)

	// Emit BufferOpenedMsg
	openCmd := func() tea.Msg {
		return messages.BufferOpenedMsg{BufferID: bufID, Path: path}
	}

	// Watch the file for external changes
	if m.watcher != nil {
		_ = m.watcher.Watch(filepath.Dir(path))
	}

	// Start LSP for this file type
	if m.lspMgr != nil {
		lang := m.languageForPath(path)
		if lang != "" {
			go m.lspMgr.EnsureServer(lang)
		}
	}

	m.setFocus(FocusEditor)

	return tea.Batch(cmd, openCmd)
}

// setFocus changes keyboard focus to the given target.
func (m *Model) setFocus(target FocusTarget) {
	m.focus = target

	// Update focused state on components
	if target == FocusEditor {
		m.editor.Focus()
		m.fileTree.Blur()
	} else if target == FocusFileTree {
		m.editor.Blur()
		m.fileTree.Focus()
	} else if target == FocusSearch {
		m.editor.Blur()
		m.fileTree.Blur()
	}
}

func (m *Model) openSearch() {
	m.searchOpen = true
	m.setFocus(FocusSearch)
	m.search, _ = m.search.Update(messages.SearchOpenMsg{})
}

func (m *Model) closeSearch() {
	m.searchOpen = false
	m.setFocus(FocusEditor)
	m.search, _ = m.search.Update(messages.SearchCloseMsg{})
}

func (m *Model) openFindReplace(seed string) {
	if strings.Contains(seed, "\n") {
		seed = ""
	}
	if m.searchOpen {
		m.closeSearch()
	}
	m.findReplaceOpen = true
	m.setFocus(FocusEditor)
	m.findReplace = m.findReplace.Open(seed)
	if m.findReplace.Query() != "" {
		_ = m.updateEditor(messages.FindReplaceQueryChangedMsg{
			Query:     m.findReplace.Query(),
			MatchCase: m.findReplace.MatchCase(),
			WholeWord: m.findReplace.WholeWord(),
		})
	}
	m.syncFindReplaceStatus()
}

func (m *Model) closeFindReplace() {
	m.findReplaceOpen = false
	m.findReplace, _ = m.findReplace.Update(messages.FindReplaceCloseMsg{})
	_ = m.updateEditor(messages.FindReplaceCloseMsg{})
}

func (m *Model) openQuickOpen() tea.Cmd {
	if m.searchOpen {
		m.closeSearch()
	}
	if m.findReplaceOpen {
		m.closeFindReplace()
	}
	m.quickOpenOpen = true
	updated, cmd := m.quickOpen.Open()
	m.quickOpen = updated
	return cmd
}

func (m *Model) closeQuickOpen() {
	m.quickOpenOpen = false
	m.quickOpen, _ = m.quickOpen.Update(messages.QuickOpenCloseMsg{})
}

func (m *Model) openCommandPalette() tea.Cmd {
	if m.searchOpen {
		m.closeSearch()
	}
	if m.findReplaceOpen {
		m.closeFindReplace()
	}
	if m.quickOpenOpen {
		m.closeQuickOpen()
	}
	m.commandPalette.SetToggleState(config.ActionToggleSidebar, m.sidebarVisible)
	m.commandPalette.SetToggleState(config.ActionMarkdownPreview, m.previewOpen)
	m.commandPalette = m.commandPalette.Open()
	m.commandPaletteOpen = true
	return nil
}

func (m *Model) closeCommandPalette() {
	m.commandPaletteOpen = false
	m.commandPalette, _ = m.commandPalette.Update(messages.CommandPaletteCloseMsg{})
}

func (m *Model) syncFindReplaceStatus() {
	current, total := m.editor.FindStatus()
	m.findReplace.SetMatchStatus(current, total)
}

// updateFocused sends a message to whichever component currently has focus.
func (m *Model) updateFocused(msg tea.Msg) tea.Cmd {
	switch m.focus {
	case FocusEditor:
		// When preview is open, user-input events (keys, mouse) go to the
		// preview for scrolling. All other messages — internal editor events,
		// LSP results, git diffs, etc. — must still reach the editor so it
		// stays up to date even while the preview is displayed.
		if m.previewOpen {
			switch msg.(type) {
			case tea.KeyPressMsg, tea.MouseClickMsg, tea.MouseMotionMsg,
				tea.MouseReleaseMsg, tea.MouseWheelMsg:
				var cmd tea.Cmd
				m.preview, cmd = m.preview.Update(msg)
				return cmd
			}
		}
		beforePath := m.editor.Path()
		beforeContent := m.editor.Content()
		updated, cmd := m.editor.Update(msg)
		m.editor = updated.(editor.Model)
		m.syncLSPChange(beforePath, beforeContent)
		if autoCmd := m.scheduleAutoSave(beforePath, beforeContent); autoCmd != nil {
			return tea.Batch(cmd, autoCmd)
		}
		return cmd
	case FocusFileTree:
		var cmd tea.Cmd
		m.fileTree, cmd = m.fileTree.Update(msg)
		return cmd
	case FocusSearch:
		var cmd tea.Cmd
		m.search, cmd = m.search.Update(msg)
		return cmd
	}
	return nil
}

// updateEditor forwards a message to the editor component with proper type assertion.
func (m *Model) updateEditor(msg tea.Msg) tea.Cmd {
	beforePath := m.editor.Path()
	beforeContent := m.editor.Content()
	updated, cmd := m.editor.Update(msg)
	m.editor = updated.(editor.Model)
	m.syncLSPChange(beforePath, beforeContent)
	if autoCmd := m.scheduleAutoSave(beforePath, beforeContent); autoCmd != nil {
		return tea.Batch(cmd, autoCmd)
	}
	return cmd
}

// scheduleAutoSave returns a debounced auto-save tick when a message just
// changed the editor content and auto-save is enabled. beforePath and
// beforeContent capture the editor state prior to the message that triggered
// the change, so cursor-only and reload messages never schedule a save.
func (m *Model) scheduleAutoSave(beforePath, beforeContent string) tea.Cmd {
	if m.cfg.Editor.AutoSave != "auto" || beforePath == "" || beforePath != m.editor.Path() || beforeContent == m.editor.Content() {
		return nil
	}
	if !m.editor.IsModified() || m.editor.Path() == "" {
		return nil
	}
	m.autoSaveGen++
	gen := m.autoSaveGen
	delay := time.Duration(m.cfg.Editor.AutoSaveDelayMs) * time.Millisecond
	return tea.Tick(delay, func(time.Time) tea.Msg {
		return messages.AutoSaveTickMsg{Generation: gen}
	})
}

// autoSaveDirtyBuffers saves the active buffer and any dirty background tab
// snapshots when auto-save is enabled. Returns the save commands, or nil when
// auto-save is off or nothing is dirty.
func (m *Model) autoSaveDirtyBuffers() []tea.Cmd {
	if m.cfg.Editor.AutoSave != "auto" {
		return nil
	}
	var cmds []tea.Cmd
	if m.editor.IsModified() && m.editor.Path() != "" {
		if cmd := m.updateEditor(messages.SaveBufferMsg{BufferID: m.editor.BufferID(), Path: m.editor.Path()}); cmd != nil {
			cmds = append(cmds, cmd)
		}
	}
	for bufID, snap := range m.bufferSnapshots {
		if snap.Modified() {
			if saveCmd := snap.SaveToDisk(bufID, snap.Path, m.cfg, false); saveCmd != nil {
				m.bufferSnapshots[bufID] = snap
				cmds = append(cmds, saveCmd)
			}
		}
	}
	return cmds
}

func (m *Model) syncLSPChange(beforePath, beforeContent string) {
	if m.lspMgr == nil || beforePath == "" || beforePath != m.editor.Path() || beforeContent == m.editor.Content() {
		return
	}
	if language := m.languageForPath(beforePath); language != "" {
		m.lspMgr.DidChange(beforePath, language, m.editor.Content())
	}
}

// updateBreadcrumbs forwards a message to the breadcrumbs component.
func (m *Model) updateBreadcrumbs(msg tea.Msg) {
	updated, _ := m.breadcrumb.Update(msg)
	m.breadcrumb = updated.(breadcrumbs.Model)
}

// updateStatusBar forwards a message to the status bar component.
func (m *Model) updateStatusBar(msg tea.Msg) {
	updated, _ := m.statusBar.Update(msg)
	m.statusBar = updated.(statusbar.Model)
}

// resizeComponents recalculates dimensions and forwards WindowSizeMsg to all components.
func (m *Model) resizeComponents() []tea.Cmd {
	tabBarHeight := 1
	statusBarHeight := 1
	breadcrumbHeight := 1

	// Keep the sidebar inside the same bounds the drag-resize handler enforces.
	// A width restored from a session (or from config) was chosen on a wider
	// terminal, and letting it through would squeeze the editor to nothing.
	if m.width > 0 {
		if m.sidebarWidth < minRestoredSidebarWidth {
			m.sidebarWidth = minRestoredSidebarWidth
		}
		if m.sidebarWidth > m.width/2 {
			m.sidebarWidth = m.width / 2
		}
	}

	sidebarW := 0
	if m.sidebarVisible {
		sidebarW = m.sidebarWidth
	}

	contentHeight := m.height - tabBarHeight - statusBarHeight
	if contentHeight < 0 {
		contentHeight = 0
	}
	editorWidth := m.width - sidebarW
	if editorWidth < 0 {
		editorWidth = 0
	}
	editorHeight := contentHeight - breadcrumbHeight
	if editorHeight < 0 {
		editorHeight = 0
	}

	var cmds []tea.Cmd

	// Tab bar: full width, 1 row
	m.tabBar, _ = m.tabBar.Update(tea.WindowSizeMsg{Width: m.width, Height: 1})

	// File tree: sidebar width, content height
	m.fileTree, _ = m.fileTree.Update(tea.WindowSizeMsg{Width: sidebarW, Height: contentHeight})

	// Breadcrumbs: editor width, 1 row
	updated, _ := m.breadcrumb.Update(tea.WindowSizeMsg{Width: editorWidth, Height: 1})
	m.breadcrumb = updated.(breadcrumbs.Model)

	// Editor: editor width, editor height
	edUpdated, _ := m.editor.Update(tea.WindowSizeMsg{Width: editorWidth, Height: editorHeight})
	m.editor = edUpdated.(editor.Model)

	// Search: editor width, editor height (shares space with editor)
	m.search, _ = m.search.Update(tea.WindowSizeMsg{Width: editorWidth, Height: editorHeight})

	// Find/replace overlay: sized to the editor pane.
	m.findReplace, _ = m.findReplace.Update(tea.WindowSizeMsg{Width: editorWidth, Height: editorHeight})

	// Preview: editor width, editor height (shares space with editor)
	m.preview, _ = m.preview.Update(tea.WindowSizeMsg{Width: editorWidth, Height: editorHeight})

	// Status bar: full width, 1 row
	sbUpdated, _ := m.statusBar.Update(tea.WindowSizeMsg{Width: m.width, Height: 1})
	m.statusBar = sbUpdated.(statusbar.Model)

	return cmds
}

func openExternalFile(path string) tea.Cmd {
	if path == "" {
		return nil
	}

	return func() tea.Msg {
		var cmd *exec.Cmd
		switch runtime.GOOS {
		case "darwin":
			cmd = exec.Command("open", path)
		case "windows":
			cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", path)
		default:
			cmd = exec.Command("xdg-open", path)
		}
		if err := cmd.Start(); err != nil {
			fmt.Fprintf(os.Stderr, "toast: open external failed for %s: %v\n", path, err)
		}
		return nil
	}
}

// revealInFileManager reveals a file/folder in the OS file manager: Finder on
// macOS, the default file manager on Linux, Explorer on Windows.
func revealInFileManager(path string) tea.Cmd {
	if path == "" {
		return nil
	}

	return func() tea.Msg {
		var cmd *exec.Cmd
		switch runtime.GOOS {
		case "darwin":
			// -R reveals the item in a Finder window instead of opening it.
			cmd = exec.Command("open", "-R", path)
		case "windows":
			cmd = exec.Command("explorer", "/select,", path)
		default:
			cmd = linuxRevealCmd(path)
		}
		if cmd != nil {
			if err := cmd.Start(); err != nil {
				fmt.Fprintf(os.Stderr, "toast: reveal in file manager failed for %s: %v\n", path, err)
			}
		}
		return nil
	}
}

// linuxRevealCmd builds a reveal command for Linux: it prefers the freedesktop
// FileManager1 D-Bus interface (which selects the item in the default file
// manager); if dbus-send is unavailable it falls back to xdg-open on the
// item's parent directory.
func linuxRevealCmd(path string) *exec.Cmd {
	fileURL := "file://" + filepath.ToSlash(path)
	dbusCmd := exec.Command("dbus-send", "--session", "--dest=org.freedesktop.FileManager1",
		"--type=method_call", "/org/freedesktop/FileManager1",
		"org.freedesktop.FileManager1.ShowItems",
		"array:string:"+fileURL, "string:")
	if err := dbusCmd.Start(); err == nil {
		return nil // launched successfully
	}
	target := path
	if fi, err := os.Stat(path); err == nil && !fi.IsDir() {
		target = filepath.Dir(path)
	}
	return exec.Command("xdg-open", target)
}

// runGitStatus runs git status asynchronously and returns a GitStatusUpdatedMsg.
// gitStatusDebounce is how long the watcher must stay quiet before an on-disk
// change re-runs git status.
const gitStatusDebounce = 200 * time.Millisecond

// scheduleGitStatus starts (or restarts) the debounce timer for a git status
// run triggered by an on-disk change.
func (m *Model) scheduleGitStatus() tea.Cmd {
	m.gitStatusGen++
	gen := m.gitStatusGen
	return tea.Tick(gitStatusDebounce, func(time.Time) tea.Msg {
		return messages.GitStatusTickMsg{Generation: gen}
	})
}

func (m *Model) runGitStatus() tea.Cmd {
	rootDir := m.rootDir
	return func() tea.Msg {
		result, err := git.Run(rootDir)
		if err != nil {
			return nil
		}
		// Convert git.FileStatus to messages.GitStatus
		fileStatuses := make(map[string]messages.GitStatus)
		for path, status := range result.Files {
			// Make paths absolute for matching
			absPath := path
			if !filepath.IsAbs(path) {
				absPath = filepath.Join(rootDir, path)
			}
			switch status {
			case git.StatusModified:
				fileStatuses[absPath] = messages.GitStatusModified
			case git.StatusAdded:
				fileStatuses[absPath] = messages.GitStatusAdded
			case git.StatusDeleted:
				fileStatuses[absPath] = messages.GitStatusDeleted
			case git.StatusUntracked:
				fileStatuses[absPath] = messages.GitStatusUntracked
			case git.StatusConflict:
				fileStatuses[absPath] = messages.GitStatusConflict
			case git.StatusIgnored:
				fileStatuses[absPath] = messages.GitStatusIgnored
			default:
				fileStatuses[absPath] = messages.GitStatusClean
			}
		}
		return messages.GitStatusUpdatedMsg{
			FileStatuses: fileStatuses,
			Branch:       result.Branch,
			Ahead:        result.Ahead,
			Behind:       result.Behind,
		}
	}
}

// runGitDiff runs git diff for a specific file and returns a GitDiffUpdatedMsg.
func (m *Model) runGitDiff(bufferID int, path string) tea.Cmd {
	rootDir := m.rootDir
	return func() tea.Msg {
		kinds, err := git.RunDiff(rootDir, path, 10000) // generous line count
		if err != nil {
			return nil
		}
		return messages.GitDiffUpdatedMsg{
			BufferID:  bufferID,
			Path:      path,
			LineKinds: kinds,
		}
	}
}

// View renders the full application layout.
// workspacePromptStrings renders the Select Workspace button and its hint,
// styled with the editor's own background so the button blends into the blank
// editor. Shared by the view and the mouse hit-test.
func (m *Model) workspacePromptStrings() (button, hint string) {
	bg := lipgloss.Color(m.theme.UI("background"))
	fg := lipgloss.Color(m.theme.UI("foreground"))
	accent := lipgloss.Color(m.theme.UI("sidebar_icon_fg"))
	muted := lipgloss.Color(m.theme.UI("gutter_fg"))

	button = lipgloss.NewStyle().
		Background(bg).
		Foreground(fg).
		Border(lipgloss.RoundedBorder()).
		BorderForeground(accent).
		BorderBackground(bg).
		Padding(0, 2).
		Render(" Select Workspace… ")

	hint = lipgloss.NewStyle().
		Foreground(muted).
		Background(bg).
		Render("open a folder to work on · enter or click · esc to dismiss")
	return button, hint
}

// workspacePromptView renders the Select Workspace button centered on a page
// painted with the same background the editor uses, so the button blends into
// the blank editor.
func (m *Model) workspacePromptView() string {
	editorWidth := m.width
	if m.sidebarVisible {
		editorWidth -= m.sidebarWidth
	}
	editorHeight := m.height - 3 // tab bar + breadcrumb + status bar
	if editorHeight < 1 {
		editorHeight = 1
	}

	bgStyle := lipgloss.NewStyle().Background(lipgloss.Color(m.theme.UI("background")))
	pad := func(n int) string {
		if n < 0 {
			n = 0
		}
		return bgStyle.Render(strings.Repeat(" ", n))
	}

	button, hint := m.workspacePromptStrings()
	buttonW, buttonH := lipgloss.Width(button), lipgloss.Height(button)
	hintW := lipgloss.Width(hint)
	contentW := buttonW
	if hintW > contentW {
		contentW = hintW
	}
	contentH := buttonH + lipgloss.Height(hint)

	startX := (editorWidth - contentW) / 2
	if startX < 0 {
		startX = 0
	}
	startY := (editorHeight - contentH) / 2
	if startY < 0 {
		startY = 0
	}

	buttonLines := strings.Split(button, "\n") // border top, text, border bottom
	buttonX := (contentW - buttonW) / 2
	hintX := (contentW - hintW) / 2

	rows := make([]string, 0, editorHeight)
	for y := 0; y < editorHeight; y++ {
		switch {
		case y >= startY && y < startY+buttonH:
			line := buttonLines[y-startY]
			rows = append(rows, pad(startX+buttonX)+line+pad(editorWidth-(startX+buttonX)-buttonW))
		case y == startY+buttonH:
			rows = append(rows, pad(startX+hintX)+hint+pad(editorWidth-(startX+hintX)-hintW))
		default:
			rows = append(rows, pad(editorWidth))
		}
	}
	return strings.Join(rows, "\n")
}

// workspaceButtonRect returns the on-screen rectangle of the Select Workspace
// button (app coordinates: X includes the sidebar, Y includes the tab bar and
// breadcrumb) for mouse hit-testing.
func (m *Model) workspaceButtonRect() (x, y, w, h int) {
	button, hint := m.workspacePromptStrings()
	buttonW, buttonH := lipgloss.Width(button), lipgloss.Height(button)
	contentW := buttonW
	if hw := lipgloss.Width(hint); hw > contentW {
		contentW = hw
	}
	contentH := buttonH + lipgloss.Height(hint)

	editorWidth := m.width
	if m.sidebarVisible {
		editorWidth -= m.sidebarWidth
	}
	editorHeight := m.height - 3 // tab bar + breadcrumb + status bar
	if editorHeight < 1 {
		editorHeight = 1
	}
	startX := (editorWidth - contentW) / 2
	startY := (editorHeight - contentH) / 2
	if startX < 0 {
		startX = 0
	}
	if startY < 0 {
		startY = 0
	}
	sidebarW := 0
	if m.sidebarVisible {
		sidebarW = m.sidebarWidth
	}
	// The main content pane starts two rows down (tab bar + breadcrumb); the
	// button is horizontally centered within the (wider) hint line.
	return sidebarW + startX + (contentW-buttonW)/2, 2 + startY, buttonW, buttonH
}

func (m *Model) View() tea.View {
	var v tea.View
	v.AltScreen = true
	// Definition discovery depends on receiving pointer movement without a
	// button held. CellMotion only reports drags; AllMotion reports hover.
	v.MouseMode = tea.MouseModeAllMotion

	if !m.ready {
		v.Content = "Loading..."
		return v
	}

	// Tab bar (full width, 1 row)
	tabBarView := m.tabBar.View().Content

	// Sidebar
	sidebarW := 0
	if m.sidebarVisible {
		sidebarW = m.sidebarWidth
	}

	// File tree view
	fileTreeView := ""
	if m.sidebarVisible {
		fileTreeView = m.fileTree.View().Content
	}

	// Breadcrumbs
	breadcrumbView := m.breadcrumb.View().Content

	// Editor, Search, or Markdown Preview
	var mainContentView string
	var editorCursor *tea.Cursor
	if m.searchOpen {
		mainContentView = m.search.View().Content
	} else if m.previewOpen {
		mainContentView = m.preview.View().Content
	} else if m.workspacePromptVisible {
		mainContentView = m.workspacePromptView()
	} else {
		editorView := m.editor.View()
		mainContentView = editorView.Content
		editorCursor = editorView.Cursor
	}

	// Right pane: breadcrumbs + editor/search
	rightPane := lipgloss.JoinVertical(lipgloss.Left, breadcrumbView, mainContentView)

	// Middle section: sidebar | right pane
	var middleSection string
	if m.sidebarVisible && sidebarW > 0 {
		middleSection = lipgloss.JoinHorizontal(lipgloss.Top, fileTreeView, rightPane)
	} else {
		middleSection = rightPane
	}

	// Status bar (full width, 1 row)
	statusBarView := m.statusBar.View().Content

	// Full layout: tabbar / middle / statusbar
	v.Content = lipgloss.JoinVertical(lipgloss.Left, tabBarView, middleSection, statusBarView)

	// Propagate the editor cursor to the app view with screen offset applied.
	if editorCursor != nil {
		const tabBarHeight = 1
		const breadcrumbHeight = 1
		c := *editorCursor
		c.X += sidebarW
		c.Y += tabBarHeight + breadcrumbHeight
		v.Cursor = &c
	}
	// Context menu overlay: apply after JoinHorizontal so lipgloss layout doesn't destroy it.
	// menuY is content-relative (tab bar already subtracted at click time), so add tabBarHeight
	// back to get full-screen row coordinates.
	if menuStr, menuX, menuY, ok := m.fileTree.ContextMenuOverlay(); ok {
		const tabBarHeight = 1
		v.Content = overlayAt(v.Content, menuStr, menuX, menuY+tabBarHeight, m.width, m.height)
	}
	if dragStr, dragX, dragY, ok := m.fileTree.DragOverlay(); ok {
		const tabBarHeight = 1
		v.Content = overlayAt(v.Content, dragStr, dragX, dragY+tabBarHeight, m.width, m.height)
	}
	if m.themePickerOpen {
		overlayStr := m.themePicker.Render()
		v.Content = overlayCenter(v.Content, overlayStr, m.width, m.height)
	}
	if m.settingsOpen {
		overlayStr := m.settings.Render()
		v.Content = overlayCenter(v.Content, overlayStr, m.width, m.height)
	}
	if m.closeDialogOpen {
		overlayStr := m.closeDialog.Render()
		v.Content = overlayCenter(v.Content, overlayStr, m.width, m.height)
	}
	if m.goToLineOpen {
		overlayStr := m.goToLine.Render()
		v.Content = overlayCenter(v.Content, overlayStr, m.width, m.height)
	}
	if m.headingPicker.IsOpen() {
		v.Content = overlayCenter(v.Content, m.headingPicker.Render(), m.width, m.height)
	}
	if m.quickOpenOpen {
		overlayStr := m.quickOpen.Render()
		v.Content = overlayCenter(v.Content, overlayStr, m.width, m.height)
	}
	if m.commandPaletteOpen {
		v.Content = dimContent(v.Content)
		overlayStr := m.commandPalette.Render()
		v.Content = overlayCenter(v.Content, overlayStr, m.width, m.height)
	}
	if m.findReplaceOpen {
		overlayStr := m.findReplace.Render()
		v.Content = overlayCenter(v.Content, overlayStr, m.width, m.height)
	}
	if m.quitDialogOpen {
		overlayStr := m.quitDialog.Render()
		v.Content = overlayCenter(v.Content, overlayStr, m.width, m.height)
	}
	if m.lspInstall.Visible() {
		overlayStr := m.lspInstall.Render()
		ow, oh := m.lspInstall.Dimensions()
		v.Content = overlayAt(v.Content, overlayStr, m.width-ow-1, m.height-oh-1, m.width, m.height)
	}
	if rendered, ok := m.fileTree.DeleteDialogOverlay(m.width, m.height); ok {
		v.Content = overlayCenter(v.Content, rendered, m.width, m.height)
	}
	return v
}

func (m *Model) languageForPath(path string) string {
	return lsp.LanguageForPathConfig(path, m.cfg.LSP)
}

func (m *Model) navigateToDefinition(msg messages.DefinitionResultMsg) tea.Cmd {
	if msg.Path == "" {
		return nil
	}
	m.pendingDefinition = &msg
	cmd := m.handleFileSelected(messages.FileSelectedMsg{Path: msg.Path})
	if m.editor.Path() == msg.Path {
		m.updateEditor(messages.GoToPositionMsg{Line: msg.Line, Col: msg.Col})
		m.pendingDefinition = nil
	}
	return cmd
}

// isMarkdownPath returns true when path has a markdown file extension.
func isMarkdownPath(path string) bool {
	lower := strings.ToLower(path)
	return strings.HasSuffix(lower, ".md") ||
		strings.HasSuffix(lower, ".markdown") ||
		strings.HasSuffix(lower, ".mdx")
}

// togglePreview opens or closes the markdown preview pane, loading the
// current editor content when opening.
func (m *Model) togglePreview() {
	m.previewOpen = !m.previewOpen
	m.previewByBuffer[m.editor.BufferID()] = m.previewOpen
	if m.previewOpen {
		m.preview.SetContent(m.editor.Content())
	}
	m.breadcrumb.SetPreviewOpen(m.previewOpen)
}
