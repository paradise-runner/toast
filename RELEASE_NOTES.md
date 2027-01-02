# Release Notes

## [0.18.0](https://github.com/paradise-runner/toast/compare/v0.17.0...v0.18.0) (2027-01-02)


### Features

* **editor:** jump to a Markdown heading from the command palette ([#135](https://github.com/paradise-runner/toast/issues/135)) ([d85bb12](https://github.com/paradise-runner/toast/commit/d85bb12bcf992db54bf589409ff55659a0409f52))

## [0.17.0](https://github.com/paradise-runner/toast/compare/v0.16.0...v0.17.0) (2026-12-21)


### Features

* **editor:** continue Markdown lists and blockquotes on Enter ([#131](https://github.com/paradise-runner/toast/issues/131)) ([5d46cdf](https://github.com/paradise-runner/toast/commit/5d46cdfd6bdfc557271064eb65dec924d2143124))


### Fixes

* **ci:** stop shipping the experimental macOS app bundle ([caa3a61](https://github.com/paradise-runner/toast/commit/caa3a61fa45fa6a2116847b8b2943216e524a1f7))

## [0.16.0](https://github.com/paradise-runner/toast/compare/v0.15.2...v0.16.0) (2026-12-14)


### Features

* refresh the sidebar when files change on disk ([#119](https://github.com/paradise-runner/toast/issues/119)) ([32eeaa5](https://github.com/paradise-runner/toast/commit/32eeaa515aadb4fbbd43ad56421dc896b99ec9a3))

## [0.15.2](https://github.com/paradise-runner/toast/compare/v0.15.1...v0.15.2) (2026-11-24)


### Fixes

* wrap text files by default ([#117](https://github.com/paradise-runner/toast/issues/117)) ([2d7c082](https://github.com/paradise-runner/toast/commit/2d7c08217d4f5f65dcdd5a8fe87f0a5e2232d06c)), closes [#116](https://github.com/paradise-runner/toast/issues/116)

## [0.15.1](https://github.com/paradise-runner/toast/compare/v0.15.0...v0.15.1) (2026-11-17)


### Fixes

* **ci:** ship a Linux arm64 build and wire it into the tap ([#111](https://github.com/paradise-runner/toast/issues/111)) ([#113](https://github.com/paradise-runner/toast/issues/113)) ([cf2ca85](https://github.com/paradise-runner/toast/commit/cf2ca8512623df7c62df5cfa36be0e72f5616b9d))

## [0.15.0](https://github.com/paradise-runner/toast/compare/v0.14.2...v0.15.0) (2026-11-17)


### Features

* persist per-folder session state across launches ([#112](https://github.com/paradise-runner/toast/issues/112)) ([55abdfb](https://github.com/paradise-runner/toast/commit/55abdfb7eb5b68b0ed293e25b21c057ea2290925)), closes [#107](https://github.com/paradise-runner/toast/issues/107)


### Fixes

* **ci:** assert the tap formula survives the shell heredoc ([#110](https://github.com/paradise-runner/toast/issues/110)) ([6ef2e35](https://github.com/paradise-runner/toast/commit/6ef2e35f5ad87ba4faa9f19e48af364fbb953b4e))
* **ci:** give the Homebrew formula an on_linux branch ([#108](https://github.com/paradise-runner/toast/issues/108)) ([9dd1ab9](https://github.com/paradise-runner/toast/commit/9dd1ab95edaced72579c2a827bd5b8a43e3fd2e1))

## [0.14.2](https://github.com/paradise-runner/toast/compare/v0.14.1...v0.14.2) (2026-11-09)


### Fixes

* **ci:** keep the Intel formula warning on one line ([#102](https://github.com/paradise-runner/toast/issues/102)) ([f2fdea9](https://github.com/paradise-runner/toast/commit/f2fdea9766294400bf3463bcf5e53b78c05a3af4))
* **ci:** stop building the Intel macOS release binary ([#100](https://github.com/paradise-runner/toast/issues/100)) ([3d0b23f](https://github.com/paradise-runner/toast/commit/3d0b23f0aeffefd13e5048327990e91dfab4487b))
* report the real version for builds that set no ldflags ([#103](https://github.com/paradise-runner/toast/issues/103)) ([13b606d](https://github.com/paradise-runner/toast/commit/13b606d3c7fcb8779dc26eec404bf4e7faad7fa0))

## [0.14.1](https://github.com/paradise-runner/toast/compare/v0.14.0...v0.14.1) (2026-11-09)


### Fixes

* rename module to github.com/paradise-runner/toast ([#98](https://github.com/paradise-runner/toast/issues/98)) ([cf6f00d](https://github.com/paradise-runner/toast/commit/cf6f00d3199d74dbbf15c299ed90ad1c2c4630b3)), closes [#97](https://github.com/paradise-runner/toast/issues/97)

## [0.14.0](https://github.com/paradise-runner/toast/compare/v0.13.1...v0.14.0) (2026-10-26)


### Features

* foldable regions with gutter carets ([#94](https://github.com/paradise-runner/toast/issues/94)) ([7fed790](https://github.com/paradise-runner/toast/commit/7fed790c529c768502e4ee652b5effafe334f0c2))

## [0.13.1](https://github.com/paradise-runner/toast/compare/v0.13.0...v0.13.1) (2026-10-26)


### Fixes

* keep sidebar context menu reachable when taller than the window ([#86](https://github.com/paradise-runner/toast/issues/86)) ([9797488](https://github.com/paradise-runner/toast/commit/9797488a085bf7968d57f7ef5d54b83b6fe374fd)), closes [#81](https://github.com/paradise-runner/toast/issues/81)

## [0.13.0](https://github.com/paradise-runner/toast/compare/v0.12.2...v0.13.0) (2026-10-26)

The theme release: 32 new builtin themes converted from the most popular Zed
theme extensions, the Zed theme importer they were generated with (#3, #17), and
a theme picker that scrolls instead of growing past the terminal.

### Themes
- 32 new builtins alongside `toast-dark`, `toast-light` and `system`: Catppuccin (`catppuccin-latte`, `-frappe`, `-macchiato`, `-mocha`), Tokyo Night (`tokyo-night`, `-storm`, `-moon`, `-light`), GitHub (`github-light`, `-light-high-contrast`, `-dark`, `-dark-high-contrast`, `-dark-dimmed`), Dracula (`dracula`, `-solid`, `-light-alucard`), Nord (`nord-dark`, `-darker`, `-light`), Kanagawa (`kanagawa`, `-wave`, `-dragon`, `-lotus`), Nightfox (`nightfox`, `dayfox`, `dawnfox`, `duskfox`, `nordfox`, `terafox`, `carbonfox`) and macOS Classic (`macos-classic-light`, `-dark`).
- Chosen by Zed extension download counts (Catppuccin 1.2M, macOS Classic 507k, Tokyo Night 463k, GitHub 294k, Nightfox 279k, Dracula 267k, Nord 153k, Kanagawa 109k). Colorblind/tritanopia, "No Italics" and "blurred" variants are left out, and the Nightfox ` - opaque` suffix is dropped.
- Every upstream theme is MIT licensed; repository, commit and the verbatim license text are recorded in `internal/theme/builtin/SOURCES.md` and `internal/theme/builtin/licenses/`, together with the regeneration steps.

### Theme importer
- `toast migrate-theme zed <file> [out-dir]` converts a Zed theme file. One Zed file usually holds a whole family, so every variant becomes its own Toast theme; an optional output directory keeps the source tree tidy when generating builtins.
- Translucent Zed surfaces (`#rrggbbaa`) are composited over the editor background instead of dropping the alpha channel, so a theme's `element.selected` stays the subtle highlight its author intended.
- Token names Zed spells differently resolve through fallback chains (`namespace` → Toast's `module`, `variable.special`/`preproc` → `builtin`), with `font_weight: 700` and `font_style: "italic"` carrying over as bold and italic.
- Search-highlight foregrounds are picked by WCAG contrast, so highlights that are darker than the editor background (a translucent tint in Nightfox and Kanagawa) stay readable instead of turning into invisible text.
- `toKebab` folds accents, so "Catppuccin Frappé" becomes `catppuccin-frappe` rather than `catppuccin-frapp`.
- Missing-token errors now name the source format ("VSCode" or "Zed"), sharing one report between both importers.

### Theme picker
- The list scrolls in a 12-row window with clickable `▲`/`▼` arrows, `pgup`/`pgdn`/`home`/`end`, and click mapping through the scroll offset. Previously the dialog grew with the theme count and clipped the action row on a 24-row terminal.
- The arrows scroll the viewport only: they never move the selection or preview a theme. The next selection key anchors the highlight onto the visible page (down to the top row, up to the bottom row) instead of bouncing the list back to the off-screen selection.
- The dialog's hit box now matches its rendered size — clicks used to arrive one column to the right of the drawn box — so the one-column arrows are reachable and confirm/cancel/folder hit exactly where they are drawn.
- Rows are measured with `lipgloss.Width` against the real inner width (the border is part of the configured width), and over-long custom theme names are ellipsised instead of wrapping the dialog.
- `Discover` sorts a family's base theme ahead of its variants (`dracula` before `dracula-solid`) and pins `system` first.

### Fixes
* keep cursor in place on watcher-triggered reloads ([#83](https://github.com/paradise-runner/toast/issues/83)) ([#84](https://github.com/paradise-runner/toast/issues/84)) ([b018385](https://github.com/paradise-runner/toast/commit/b018385cae9c583b1399f44497f090b8c78fe3d0))

### Docs & misc
- README lists the new themes, points at `SOURCES.md`, and documents both importers plus the default output directory.
- `TestAllBuiltinThemesLoad` fails if a shipped theme is missing any UI, syntax or git token the UI needs; `TestDimensionsMatchRender` and an end-to-end arrow-click test keep the picker's drawn geometry and hit-testing in sync.

## [0.12.2](https://github.com/paradise-runner/toast/compare/v0.12.1...v0.12.2) (2026-10-19)


### Fixes

* keep sidebar context menu clickable at the window edge ([#80](https://github.com/paradise-runner/toast/issues/80)) ([6426548](https://github.com/paradise-runner/toast/commit/64265486d6e9922fa2f977b73e854e81d63ebab8)), closes [#60](https://github.com/paradise-runner/toast/issues/60)

## [0.12.1](https://github.com/paradise-runner/toast/compare/v0.12.0...v0.12.1) (2026-10-19)


### Fixes

* keep mouse selection drag tracking past viewport edges ([#77](https://github.com/paradise-runner/toast/issues/77)) ([cc05cc3](https://github.com/paradise-runner/toast/commit/cc05cc317be0223c8ef0e3ae737904c0142b0804))

## v0.10.0 — 2026-10-16

Fixes horizontal scrolling getting stuck after scrolling right on a long line: shorter lines rendered blank and clicks mapped to line ends, with no way back except moving the caret to column 0. Also adds horizontal wheel / shift+wheel scrolling in non-wrap mode, clamped to the longest visible line, and hides the caret instead of pinning it to the gutter when scrolled off-screen.

### Fixes
- `clampViewport` now compares raw byte offsets instead of display columns, so a cursor line scrolled entirely off-screen snaps back to the line start; otherwise the viewport scrolls the minimum needed to reveal the cursor. Regression tests in `hscroll_test.go` cover short/blank line recovery, wheel and shift+wheel scrolling, clamping, wrap-mode no-op, and caret hiding.
- Horizontal wheel (`MouseWheelLeft`/`Right`) and shift+wheel scroll the viewport without moving the caret in non-wrap mode, clamped to the longest visible line so it cannot drift into empty space.

Addresses #68.

## v0.9.0 — 2026-08-29

The command palette (issue #26) — `Ctrl+Shift+P` fuzzy search over every editor action — with keybinding hints, live toggle-state pills, MRU ordering, a rotating-tips footer, and a status-bar confirmation flash.

### Command palette
- `Ctrl+Shift+P` opens a fuzzy-search palette over every editor action: type to filter by label or category, arrows to navigate, Enter to run, Escape to dismiss. The selected command's description shows beneath the list, and a rotating tips footer cycles on each open.
- Rows show each command's keybinding hint (right-aligned) and a live `●on` / `○off` pill for toggle commands (e.g. sidebar, markdown preview), tracked through the settings state at open time.
- Results are ordered most-recently-used-first on an empty query, with fuzzy score, usage, then label as tie-breakers once you type.
- The overlay gets an accent-glow border in the theme's `find_replace_border` accent (purple in the builtin themes), shifts to the accent color when the palette locks onto a single result, and the page behind it is faint-dimmed; the footer tips render in a new `muted` secondary-text token for legibility.
- Choosing a command flashes a branded confirmation in the status bar (`⌄ Saved main.go`, ~1.5 s), and when a command has a keybinding you could have pressed instead, a coach nudge shows it (`⌄ next time: ctrl+s`).
- App-level key dispatch was refactored into `runAction` keyed by `config.Action*` IDs — keybinding cases delegate to it with no behavior change — and a shared fuzzy matcher was extracted into `internal/fuzzy` so quick-open and the palette score identically. The palette also gains a Theme Picker action.

### Docs & misc
- README: command palette feature bullet, `Ctrl+Shift+P` in the keybinding table, and `command_palette` / `theme_picker` added to the available-actions list.

---

## v0.8.2 — 2026-08-29

Auto-save now writes files verbatim — intentional trailing spaces (e.g. markdown hard line breaks) survive background saves, and only an explicit ctrl+s applies the configured trim — and cursor positioning correctly handles multi-cell emoji. The README also gains a features/trade-offs comparison table.

### Fixes
- Auto-save writes the buffer **verbatim** (issue #56): background saves no longer strip trailing whitespace or force a final newline, so intentional trailing spaces survive auto-save. Only an explicit ctrl+s (or the settings toggle) applies the configured `trim_trailing_whitespace_on_save`. Regression tests cover trailing spaces on disk and mid-file edits.
- Cursor, layout, and wrapping math now use per-grapheme-cluster display widths, fixing the off-by-one cursor column after wide emoji (e.g. ⚠️ renders 2 cells) and misaligned wrapped lines. Regression tests cover emoji/VS16 sequences.

### Docs & misc
- README adds a features/trade-offs comparison table (toast vs vim/emacs/vscode/zed): no AI features, no telemetry, built-in file tree, mouse support — toast is the only one that checks every box.
- New `docs/experimental/side-by-side-editors.md` design & learnings doc for the in-progress side-by-side editors feature (issue #49).
- LICENSE updated with the maintainer's pledge: if toast ever gains irrelevant features (AI agents, AI chat, telemetry) that don't make it a better text editor, you can come kick the maintainer's ass.

---

## v0.8.1 — 2026-08-06

Fixes a crash (panic) when editing multi-line text: auto-save's trailing-whitespace trim replaced the buffer without moving the cursor, so the next backspace sliced past the end of a now-shorter line.

### Stability
- Fixed the `slice bounds out of range` panic on backspace after an auto-save trimmed trailing whitespace (e.g. deleting spaces at the end of a line that then became empty). The cursor is now clamped back inside the buffer when save-time whitespace trimming or JSON reformatting shortens a line.
- Line-slicing edit/navigation operations (backspace, word-delete, arrow/word movement, forward-delete, completion insert) now defensively clamp a stale cursor column before reading the line, so any out-of-bounds cursor state can never panic the editor again.
- Regression tests cover backspace after a whitespace-trimming save (empty line and mid-line cases) plus a deliberately corrupted cursor column.

---

## v0.8.0 — 2026-08-05

Toast now ships as a **standalone macOS app**: the TUI bundled inside a libghostty terminal window, so you can run toast as a native desktop application — dock icon, menu bar, and all — without a terminal or Homebrew.

### Standalone macOS app
- Every release now includes `toast-app-darwin-arm64.zip` (Apple Silicon) and `toast-app-darwin-amd64.zip` (Intel): download, unzip, drag **Toast.app** into Applications.
- Native macOS menu bar (Toast / File / Edit / View) with Cmd key equivalents and `NSOpenPanel` file/folder pickers, an About dialog with the version and a GitHub link, and a **Select Workspace** button for choosing a folder when the app opens fresh.
- Opening a file or folder re-roots the whole workspace — file tree, breadcrumbs, quick-open, search, git status, and LSP all follow.
- ⚠️ Experimental: the app wraps toast in a bundled terminal and has more rough edges than the TUI — the terminal version (Homebrew or release binary) remains the primary install.
- Built by `scripts/build-libghostty-bundle.sh` (`make app`); see `docs/experimental/libghostty-bundle.md` for how it works and its limitations.

---

## v0.7.0 — 2026-08-04

Toast now saves your work automatically: by default, dirty files are written to disk shortly after you stop typing, so an unexpected quit can never lose edits again.

### Auto-save
- Enabled by default: after 300ms of inactivity — the debounce resets with every keystroke — the file you're editing is written to disk, along with any other dirty open tabs.
- Configurable in `~/.config/toast/config.json`: `editor.auto_save` selects `"auto"` or `"manual"` (manual restores the classic ctrl+s workflow), and `editor.auto_save_delay_ms` tunes the inactivity window.
- Both options are also live-adjustable from the Settings dialog (`Ctrl+,` → Editor): an Auto Save auto/manual cycle and an Auto Save Delay preset cycle (100ms–10s).
- Auto-save uses the same pipeline as manual save, so git status stays fresh and the file watcher never mistakes toast's own writes for external changes. (issue #45)

---

## v0.6.0 — 2026-08-04

The new settings dialog: open it from the statusbar gear button or `Ctrl+,` to browse and tweak toast's configuration from inside the editor.

### Settings
- Two-pane dialog: a group list on the left (Appearance, etc.) and the selected group's settings on the right. Navigate with `Tab`/`←`/`→` to switch panes, `↑`/`↓` to move the selection, `h`/`l` (or `◄`/`►`) to adjust stepper values, `Enter` to toggle switches, and `Esc` to close.
- Full mouse support: hovering a group or setting moves the selection, clicking activates it — toggles flip, and stepper/cycle controls respond to their arrows.
- Changes apply live: every control reads and writes the same config object the editor uses, so toggling an option or picking a theme takes effect immediately (the theme picker is now a group inside the dialog).
- New `settings_*` theme tokens (bg, fg, selected, separator, border) for the dialog, added to the built-in dark/light/system themes with a fallback for older user themes.
- Opened from the statusbar gear button or `Ctrl+,`; settings persist to disk on change.
- Tests cover keyboard navigation, toggles, steppers, mouse hit-testing, and the new theme tokens.

---

## v0.5.0 — 2026-08-03

Right-clicking a file or folder in the sidebar now reveals it in your OS file manager, so you can find it in Finder (macOS), your file manager (Linux), or Explorer (Windows) without leaving the editor.

### File tree
- New **View in Finder** / **View in Folder** / **View in Explorer** context menu item (label matches the OS). Selecting it reveals the clicked file or folder in the file manager: `open -R` on macOS, `explorer /select,` on Windows, and the freedesktop `FileManager1` D-Bus interface (with an `xdg-open` fallback) on Linux. Right-clicking empty sidebar space reveals the directory under the cursor. (issue #50)

---

## v0.4.3 — 2026-08-03

A small UX patch: the sidebar context menu (New File / New Folder / Delete) now highlights the item under the mouse as you hover.

### File tree
- The context menu's selection highlight follows the mouse: hovering an item moves the highlight there, on top of the existing keyboard navigation (up/down). Hover is tracked across the whole menu box, including when the menu extends past the sidebar's right edge. (issue #51)

---

## v0.4.2 — 2026-08-03

A patch release fixing an escape-key trap in the sidebar's file/folder creation flow.

### File tree
- Escape now always dismisses the sidebar context menu, inline file/folder creation row, and delete confirmation dialog, regardless of which component has keyboard focus. Previously, right-clicking to start a creation and then clicking into the editor left the creation UI stuck open with Escape going to the editor instead. (issue #48)

---

## v0.4.1 — 2026-08-03

A patch release fixing paste consistency on macOS.

### Editor
- Fixed Ctrl+V and Cmd+V pasting different text when content was copied outside toast: in-app paste now reads the real system clipboard (`pbpaste` on macOS, `wl-paste`/`xclip`/`xsel` on Linux, PowerShell on Windows) instead of only toast's internal fallback, so both shortcuts always paste the same content. The internal store is kept as a fallback when no system clipboard tool is readable, with tests covering system-first paste, fallback, and hermetic editor tests.

---

## v0.4.0 — 2026-08-03

A small polish release.

### Landing page 🌈
- Redesigned the landing page as a full marketing site with rainbow branding: hero with a real demo GIF in a terminal frame, tech marquee, bento feature grid, keyboard shortcuts section, and install tabs with copy buttons. Colors derive from the toast-logo rainbow palette.
- Fixed the reported binary size on the page.

### Editor
- Added bottom padding to the editor so content doesn't sit flush against the bottom edge, with tests covering the change and line wrapping.

---

*Keep this file updated with a `## vX.Y.Z` section for each release — the pre-push hook (prek) refuses to push a tag without matching notes here.*
