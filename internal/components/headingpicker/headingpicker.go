// Package headingpicker implements the "Go to Heading" overlay: the headings of
// the active Markdown file in document order, filtered as you type.
package headingpicker

import (
	"fmt"
	"image/color"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/paradise-runner/toast/internal/fuzzy"
	"github.com/paradise-runner/toast/internal/messages"
	"github.com/paradise-runner/toast/internal/theme"
)

const (
	overlayWidth = 64
	innerWidth   = overlayWidth - 4 // border (2) + padding (2)
	// maxVisibleRows caps the list, which scrolls when there are more headings.
	maxVisibleRows = 16
	indentWidth    = 2 // columns per heading level
)

// Model holds the state of the heading picker.
type Model struct {
	theme    *theme.Manager
	open     bool
	query    string
	headings []messages.Heading
	results  []messages.Heading // headings that match the query, in document order
	selected int
	offset   int // index of the first visible result
	minLevel int // highest level in the document, drawn without indentation
}

// New creates a heading picker (starts closed).
func New(tm *theme.Manager) Model {
	return Model{theme: tm}
}

// Open shows the headings with an empty query. The section that contains
// cursorLine is selected, so the picker opens where the user is.
func (m Model) Open(headings []messages.Heading, cursorLine int) Model {
	m.open = true
	m.query = ""
	m.headings = headings
	m.results = headings
	m.selected = 0
	m.offset = 0
	m.minLevel = 0
	for i, h := range headings {
		if m.minLevel == 0 || h.Level < m.minLevel {
			m.minLevel = h.Level
		}
		if h.Line <= cursorLine {
			m.selected = i
		}
	}
	m.clampOffset()
	return m
}

// Close hides the picker.
func (m Model) Close() Model {
	m.open = false
	return m
}

// IsOpen reports whether the picker is visible.
func (m Model) IsOpen() bool { return m.open }

// Update handles key presses and pasted text. The app handles Escape.
func (m Model) Update(msg tea.Msg) (Model, tea.Cmd) {
	if !m.open {
		return m, nil
	}
	switch msg := msg.(type) {
	case tea.PasteMsg:
		m.setQuery(m.query + strings.Join(strings.Fields(msg.Content), " "))

	case tea.KeyPressMsg:
		switch msg.String() {
		case "enter":
			if len(m.results) == 0 {
				return m, nil
			}
			line := m.results[m.selected].Line
			m.open = false
			return m, func() tea.Msg { return messages.HeadingSelectedMsg{Line: line} }
		case "up", "ctrl+k":
			m.move(-1)
		case "down", "ctrl+j", "ctrl+n":
			m.move(1)
		case "pgup":
			m.move(-maxVisibleRows)
		case "pgdown":
			m.move(maxVisibleRows)
		case "home":
			m.move(-len(m.results))
		case "end":
			m.move(len(m.results))
		case "backspace":
			if runes := []rune(m.query); len(runes) > 0 {
				m.setQuery(string(runes[:len(runes)-1]))
			}
		case "ctrl+u":
			m.setQuery("")
		default:
			if msg.Text != "" {
				m.setQuery(m.query + msg.Text)
			}
		}
	}
	return m, nil
}

// setQuery filters the list. Results stay in document order rather than being
// ranked, so the outline still reads as an outline.
func (m *Model) setQuery(query string) {
	if query == m.query {
		return
	}
	m.query = query
	m.selected = 0
	m.offset = 0
	if query == "" {
		m.results = m.headings
		return
	}
	m.results = nil
	for _, h := range m.headings {
		if ok, _ := fuzzy.MatchScore(h.Text, query); ok {
			m.results = append(m.results, h)
		}
	}
}

func (m *Model) move(delta int) {
	m.selected = max(min(m.selected+delta, len(m.results)-1), 0)
	m.clampOffset()
}

// clampOffset scrolls the window so that the selected heading is visible.
func (m *Model) clampOffset() {
	if m.selected < m.offset {
		m.offset = m.selected
	}
	if m.selected >= m.offset+maxVisibleRows {
		m.offset = m.selected - maxVisibleRows + 1
	}
}

func (m Model) themeColor(fallback string, keys ...string) color.Color {
	for _, key := range keys {
		if c := m.theme.UI(key); c != "" {
			return lipgloss.Color(c)
		}
	}
	return lipgloss.Color(fallback)
}

// Render draws the picker. Returns an empty string when it is closed.
func (m Model) Render() string {
	if !m.open {
		return ""
	}
	bg := m.themeColor("#313244", "completion_bg")
	fg := m.themeColor("#cdd6f4", "completion_fg")
	border := m.themeColor("#585b70", "find_replace_border", "hover_border")
	muted := m.themeColor("#a6adc8", "muted", "statusbar_fg")
	base := lipgloss.NewStyle().Background(bg).Foreground(fg)
	selected := lipgloss.NewStyle().
		Background(m.themeColor("#45475a", "sidebar_selected_bg")).
		Foreground(m.themeColor("#cdd6f4", "sidebar_selected_fg"))

	lines := []string{
		base.Bold(true).Render(pad("Go to Heading: " + m.query + "█")),
		base.Foreground(border).Render(strings.Repeat("─", innerWidth)),
	}
	end := min(m.offset+maxVisibleRows, len(m.results))
	for i := m.offset; i < end; i++ {
		h := m.results[i]
		text := h.Text
		if text == "" {
			text = "(empty heading)"
		}
		marker, style := " ", base
		if i == m.selected {
			marker, style = "▸", selected
		}
		lines = append(lines, style.Render(pad(marker+strings.Repeat(" ", indentWidth*(h.Level-m.minLevel))+text)))
	}
	lines = append(lines, base.Foreground(muted).Render(pad(m.summary())))

	return lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(border).
		BorderBackground(bg).
		Background(bg).
		Foreground(fg).
		Padding(0, 1).
		Width(overlayWidth).
		Render(strings.Join(lines, "\n"))
}

func (m Model) summary() string {
	switch {
	case len(m.headings) == 0:
		return "No Markdown headings in this file"
	case len(m.results) == 0:
		return "No matching headings"
	default:
		return fmt.Sprintf("%d of %d", m.selected+1, len(m.results))
	}
}

// pad fits s to the content width, counting display columns so that wide
// characters do not push the border out.
func pad(s string) string {
	s = ansi.Truncate(s, innerWidth, "…")
	return s + strings.Repeat(" ", max(innerWidth-ansi.StringWidth(s), 0))
}
