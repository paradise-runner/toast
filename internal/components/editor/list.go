package editor

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
)

// ── Markdown list continuation ───────────────────────────────────────────────

// listMarker describes the list or blockquote prefix at the start of a line.
type listMarker struct {
	// end is the byte length of the prefix: indentation, quote markers, the
	// bullet or number, the whitespace after it and an optional task box.
	end int
	// cont is the prefix to start the next line with.
	cont string
}

// isListContinuationPath reports whether Enter should continue Markdown lists
// and blockquotes in path. Only prose files qualify; code keeps plain
// auto-indent.
func isListContinuationPath(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".md", ".markdown", ".mdx", ".txt":
		return true
	}
	return false
}

// hasMarkdownFences reports whether fenced code blocks apply to path.
func hasMarkdownFences(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".md", ".markdown", ".mdx":
		return true
	}
	return false
}

// parseListMarker parses the list or blockquote prefix of line, which must not
// contain the line terminator. It returns false when the line starts with
// neither.
func parseListMarker(line string) (listMarker, bool) {
	i := skipBlanks(line, 0)
	quoted := false
	for i < len(line) && line[i] == '>' {
		quoted = true
		i++
		if i < len(line) && (line[i] == ' ' || line[i] == '\t') {
			i++
		}
		if j := skipBlanks(line, i); j < len(line) && line[j] == '>' {
			i = j
		}
	}
	quoteEnd := i

	if m, ok := parseItemMarker(line, quoteEnd); ok {
		return m, true
	}
	if !quoted {
		return listMarker{}, false
	}
	return listMarker{end: quoteEnd, cont: line[:quoteEnd]}, true
}

// parseItemMarker parses a bullet or ordered list item starting at or after
// from (leading blanks allowed). line[:from] is copied verbatim into cont.
func parseItemMarker(line string, from int) (listMarker, bool) {
	start := skipBlanks(line, from)
	if isThematicBreak(line[start:]) {
		return listMarker{}, false
	}

	var marker string
	end := start
	switch {
	case end < len(line) && strings.IndexByte("-*+", line[end]) >= 0:
		marker = line[end : end+1]
		end++
	default:
		digits := end
		for digits < len(line) && digits-end < 9 && line[digits] >= '0' && line[digits] <= '9' {
			digits++
		}
		if digits == end || digits >= len(line) || (line[digits] != '.' && line[digits] != ')') {
			return listMarker{}, false
		}
		n, err := strconv.Atoi(line[end:digits])
		if err != nil {
			return listMarker{}, false
		}
		marker = fmt.Sprintf("%0*d%c", digits-end, n+1, line[digits])
		end = digits + 1
	}

	// The marker must be followed by whitespace: "-item" and "1.5" are text.
	gap := skipBlanks(line, end)
	if gap == end {
		return listMarker{}, false
	}
	cont := line[:start] + marker + line[end:gap]
	end = gap

	if box := taskBoxLen(line[end:]); box > 0 {
		after := skipBlanks(line, end+box)
		cont += "[ ]" + line[end+box:after]
		end = after
	}
	return listMarker{end: end, cont: cont}, true
}

// taskBoxLen returns the length of a "[ ]", "[x]" or "[X]" box at the start of
// s when it is followed by whitespace or the end of the line, otherwise 0.
func taskBoxLen(s string) int {
	if len(s) < 3 || s[0] != '[' || s[2] != ']' || strings.IndexByte(" xX", s[1]) < 0 {
		return 0
	}
	if len(s) > 3 && s[3] != ' ' && s[3] != '\t' {
		return 0
	}
	return 3
}

// isThematicBreak reports whether s is a Markdown horizontal rule such as
// "* * *" or "- - -", which looks like a bullet but is not one.
func isThematicBreak(s string) bool {
	var mark byte
	count := 0
	for i := 0; i < len(s); i++ {
		switch c := s[i]; c {
		case ' ', '\t':
		case '-', '*', '_':
			if mark != 0 && c != mark {
				return false
			}
			mark = c
			count++
		default:
			return false
		}
	}
	return count >= 3
}

func skipBlanks(s string, i int) int {
	for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
		i++
	}
	return i
}

// inMarkdownFence reports whether line sits inside a fenced code block. As in
// CommonMark, a fence closes only on a run of the opening character at least
// as long as the opener with nothing but blanks after it, so a "````" block
// can hold a "```" example.
func (m *Model) inMarkdownFence(line int) bool {
	var fenceChar byte
	fenceLen := 0
	for i := 0; i < line; i++ {
		trimmed := strings.TrimSpace(m.lineContent(i))
		if fenceLen > 0 {
			if n := fenceRunLen(trimmed, fenceChar); n >= fenceLen && n == len(trimmed) {
				fenceLen = 0
			}
			continue
		}
		if _, ok := markdownFence(trimmed); ok {
			fenceChar = trimmed[0]
			fenceLen = fenceRunLen(trimmed, fenceChar)
		}
	}
	return fenceLen > 0
}

// fenceRunLen returns how many times c repeats at the start of s.
func fenceRunLen(s string, c byte) int {
	n := 0
	for n < len(s) && s[n] == c {
		n++
	}
	return n
}

// insertListNewline handles Enter on a list item or blockquote line in a prose
// file. It continues the marker on the next line (splitting the item when the
// cursor is inside its text), or clears the line when the item is empty. It
// returns false, changing nothing, when plain auto-indent should run instead.
// Every outcome is a single buffer edit, so one undo reverts it.
func (m *Model) insertListNewline() bool {
	if !isListContinuationPath(m.path) {
		return false
	}
	if hasMarkdownFences(m.path) && m.inMarkdownFence(m.cursor.line) {
		return false
	}

	content := m.lineContent(m.cursor.line)
	body := strings.TrimSuffix(content, "\r")
	marker, ok := parseListMarker(body)
	if !ok || m.cursor.col < marker.end {
		return false
	}

	lineStart := m.buf.OffsetForLine(m.cursor.line)
	if strings.TrimSpace(body[marker.end:]) == "" {
		m.buf.Delete(lineStart, lineStart+len(body))
		m.cursor.col = 0
		m.preferredCol = 0
		return true
	}

	// Keep CRLF files consistent: break before the \r so both halves end in
	// "\r\n", wherever the cursor sat relative to the \r.
	col := min(m.cursor.col, len(body))
	lineBreak := "\n"
	if len(body) < len(content) {
		lineBreak = "\r\n"
	}
	m.buf.Insert(lineStart+col, lineBreak+marker.cont)
	m.cursor.line++
	m.cursor.col = len(marker.cont)
	m.preferredCol = m.cursor.col
	m.recomputeGutterWidth()
	return true
}
