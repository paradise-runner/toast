package headingpicker

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/paradise-runner/toast/internal/messages"
	"github.com/paradise-runner/toast/internal/theme"
)

func newPicker(t *testing.T) Model {
	t.Helper()
	tm, err := theme.NewManager("toast-dark", t.TempDir())
	if err != nil {
		t.Fatalf("theme: %v", err)
	}
	return New(tm)
}

var outline = []messages.Heading{
	{Line: 0, Level: 2, Text: "Intro"},
	{Line: 10, Level: 3, Text: "Install on Linux"},
	{Line: 20, Level: 2, Text: "Usage"},
}

func press(m Model, keys ...string) (Model, tea.Cmd) {
	codes := map[string]rune{"enter": tea.KeyEnter, "down": tea.KeyDown, "up": tea.KeyUp, "end": tea.KeyEnd, "home": tea.KeyHome, "backspace": tea.KeyBackspace}
	var cmd tea.Cmd
	for _, k := range keys {
		msg := tea.KeyPressMsg{Text: k}
		if code, ok := codes[k]; ok {
			msg = tea.KeyPressMsg{Code: code}
		}
		m, cmd = m.Update(msg)
	}
	return m, cmd
}

func selectedLine(t *testing.T, cmd tea.Cmd) int {
	t.Helper()
	if cmd == nil {
		t.Fatal("expected a selection")
	}
	return cmd().(messages.HeadingSelectedMsg).Line
}

func TestSelectsSectionAtCursor(t *testing.T) {
	m, cmd := press(newPicker(t).Open(outline, 15), "enter")
	if got := selectedLine(t, cmd); got != 10 {
		t.Fatalf("line = %d, want 10", got)
	}
	if m.IsOpen() {
		t.Fatal("picker should close after a selection")
	}
}

func TestFilterKeepsDocumentOrder(t *testing.T) {
	m, _ := press(newPicker(t).Open(outline, 0), "i", "n")
	if len(m.results) != 2 || m.results[0].Text != "Intro" || m.results[1].Text != "Install on Linux" {
		t.Fatalf("results = %+v", m.results)
	}
	_, cmd := press(m, "down", "down", "enter")
	if got := selectedLine(t, cmd); got != 10 {
		t.Fatalf("line = %d, want 10", got)
	}
	m, _ = press(m, "backspace", "backspace")
	if len(m.results) != len(outline) {
		t.Fatalf("clearing the query left %d results", len(m.results))
	}
}

func TestEnterWithoutResultsDoesNothing(t *testing.T) {
	m, cmd := press(newPicker(t).Open(nil, 0), "down", "up", "enter")
	if cmd != nil || !m.IsOpen() {
		t.Fatal("enter should do nothing without headings")
	}
	if !strings.Contains(ansi.Strip(m.Render()), "No Markdown headings in this file") {
		t.Fatal("expected the empty message")
	}
}

func TestRenderScrollsAndKeepsItsWidth(t *testing.T) {
	var many []messages.Heading
	for i := range 40 {
		many = append(many, messages.Heading{Line: i, Level: 1 + i%6, Text: fmt.Sprintf("見出し %02d %s", i, strings.Repeat("長", i))})
	}
	m, _ := press(newPicker(t).Open(many, 0), "end")
	out := ansi.Strip(m.Render())
	if !strings.Contains(out, "見出し 39") || strings.Contains(out, "見出し 00") {
		t.Fatalf("the list did not scroll to the end:\n%s", out)
	}
	lines := strings.Split(out, "\n")
	if want := maxVisibleRows + 5; len(lines) != want { // border, query, separator, summary, border
		t.Fatalf("%d lines, want %d", len(lines), want)
	}
	for _, line := range lines {
		if w := ansi.StringWidth(line); w != overlayWidth {
			t.Fatalf("line is %d columns wide, want %d: %q", w, overlayWidth, line)
		}
	}
	// Heading 1 has the highest level in the outline and is not indented.
	out = ansi.Strip(newPicker(t).Open(outline, 0).Render())
	if !strings.Contains(out, "│ ▸Intro") || !strings.Contains(out, "│    Install on Linux") {
		t.Fatalf("unexpected indentation:\n%s", out)
	}
}
