package editor

import (
	"sort"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/paradise-runner/toast/internal/messages"
	"github.com/paradise-runner/toast/internal/theme"
)

// quickfixState is the code-action popup shown after a textDocument/codeAction
// response arrives for the diagnostic under the cursor.
type quickfixState struct {
	actions  []messages.CodeAction
	selected int
	visible  bool
}

func (qs *quickfixState) show(actions []messages.CodeAction) {
	qs.actions = actions
	qs.selected = 0
	qs.visible = len(actions) > 0
}

func (qs *quickfixState) hide() { qs.visible = false; qs.actions = nil }

func (qs *quickfixState) moveDown() {
	if len(qs.actions) > 0 {
		qs.selected = (qs.selected + 1) % len(qs.actions)
	}
}

func (qs *quickfixState) moveUp() {
	if len(qs.actions) > 0 {
		qs.selected = (qs.selected - 1 + len(qs.actions)) % len(qs.actions)
	}
}

func (qs *quickfixState) accept() *messages.CodeAction {
	if !qs.visible || len(qs.actions) == 0 {
		return nil
	}
	action := qs.actions[qs.selected]
	qs.hide()
	return &action
}

const (
	quickfixMaxVisible = 8
	quickfixWidth      = 48
)

func renderQuickfix(qs quickfixState, maxWidth int, tm *theme.Manager) string {
	if !qs.visible || len(qs.actions) == 0 {
		return ""
	}
	width := quickfixWidth
	if maxWidth < width {
		width = maxWidth
	}
	if width < 1 {
		return ""
	}
	bg := lipgloss.Color(tm.UI("completion_bg"))
	fg := lipgloss.Color(tm.UI("completion_fg"))
	selBG := lipgloss.Color(tm.UI("completion_selected"))
	normalStyle := lipgloss.NewStyle().Background(bg).Foreground(fg).Width(width)
	selectedStyle := lipgloss.NewStyle().Background(selBG).Foreground(fg).Width(width)

	start := 0
	if qs.selected >= quickfixMaxVisible {
		start = qs.selected - quickfixMaxVisible + 1
	}
	end := start + quickfixMaxVisible
	if end > len(qs.actions) {
		end = len(qs.actions)
	}
	var lines []string
	for i := start; i < end; i++ {
		title := ansi.Truncate(qs.actions[i].Title, width, "…")
		if i == qs.selected {
			lines = append(lines, selectedStyle.Render(title))
		} else {
			lines = append(lines, normalStyle.Render(title))
		}
	}
	if sel := qs.actions[qs.selected]; len(sel.Edits) > 0 {
		preview := strings.ReplaceAll(sel.Edits[0].NewText, "\n", "↵")
		lines = append(lines, normalStyle.Render(ansi.Truncate("→ "+preview, width, "…")))
	}
	return strings.Join(lines, "\n")
}

// applyQuickFix applies the action's text edits in one buffer Replace so a
// single undo restores the whole change. Edits outside the buffer or
// overlapping each other abort without touching the buffer.
func (m *Model) applyQuickFix(action messages.CodeAction) bool {
	if m.buf == nil || len(action.Edits) == 0 {
		return false
	}
	type span struct {
		start, end int
		text       string
	}
	lineCount := m.buf.LineCount()
	spans := make([]span, 0, len(action.Edits))
	for _, e := range action.Edits {
		if e.Line < 0 || e.EndLine < 0 || e.Line >= lineCount || e.EndLine >= lineCount || e.EndLine < e.Line {
			return false
		}
		start := m.buf.OffsetForLine(e.Line) + utf16ColToByte(m.lineContent(e.Line), e.Col)
		end := m.buf.OffsetForLine(e.EndLine) + utf16ColToByte(m.lineContent(e.EndLine), e.EndCol)
		if end < start || end > m.buf.Len() {
			return false
		}
		spans = append(spans, span{start: start, end: end, text: e.NewText})
	}
	sort.SliceStable(spans, func(i, j int) bool { return spans[i].start < spans[j].start })
	for i := 1; i < len(spans); i++ {
		if spans[i].start < spans[i-1].end {
			return false
		}
	}
	base := m.buf.String()
	start := spans[0].start
	end := spans[len(spans)-1].end
	var sb strings.Builder
	pos := start
	for _, s := range spans {
		sb.WriteString(base[pos:s.start])
		sb.WriteString(s.text)
		pos = s.end
	}
	m.buf.Replace(start, end, sb.String())
	m.clampCursor()
	m.clearSelection()
	m.recomputeGutterWidth()
	m.reparseSyntax()
	m.clampViewport()
	return true
}
