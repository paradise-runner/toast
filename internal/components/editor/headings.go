package editor

import (
	"strings"

	"github.com/paradise-runner/toast/internal/messages"
)

// headingLevels returns the ATX heading level of every line, or 0 for lines
// that are not a heading. Lines in fenced code blocks are skipped so
// `# comment` inside a fence is not treated as a heading. Folding and the
// heading picker both use it, so they always agree on what a heading is.
func headingLevels(lines []string) []int {
	levels := make([]int, len(lines))
	fenced := false
	fence := ""

	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if fenced {
			if strings.HasPrefix(trimmed, fence) {
				fenced = false
			}
			continue
		}
		if mark, ok := markdownFence(trimmed); ok {
			fenced = true
			fence = mark
			continue
		}
		levels[i] = markdownHeadingLevel(line)
	}
	return levels
}

// headingText returns the text of an ATX heading line without its opening
// hashes and the optional closing ones.
func headingText(line string) string {
	text := strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(line), "#"))
	// A closing sequence must follow a space: "# C#" keeps its hash.
	if body := strings.TrimRight(text, "#"); body == "" || strings.TrimRight(body, " \t") != body {
		text = strings.TrimSpace(body)
	}
	return text
}

// Headings returns the headings of a Markdown buffer in document order, or nil
// for any other file.
func (m Model) Headings() []messages.Heading {
	if m.buf == nil || !isMarkdownPath(m.path) {
		return nil
	}
	lines := splitLines(m.buf.String())
	var headings []messages.Heading
	for i, level := range headingLevels(lines) {
		if level > 0 {
			headings = append(headings, messages.Heading{Line: i, Level: level, Text: headingText(lines[i])})
		}
	}
	return headings
}
