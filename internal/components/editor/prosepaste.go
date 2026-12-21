package editor

import (
	"path/filepath"
	"strings"
)

// Prose paste cleanup (issue #126). Text copied from web pages, PDFs, Google
// Docs or email arrives hard-wrapped every ~80 columns and full of invisible
// characters. cleanProsePaste turns it back into Markdown-friendly prose
// without touching structure: lists, headings, blockquotes, indented lines,
// tables and fenced code keep their line breaks.

// proseInvisibles maps characters that look like nothing (or like a space) to
// their replacement. U+200C (ZWNJ) and U+200D (ZWJ) are deliberately absent:
// ZWJ glues emoji sequences together and ZWNJ is part of Persian and Indic
// spelling, so dropping them would change the text.
var proseInvisibles = strings.NewReplacer(
	"\u00a0", " ", // no-break space
	"\u200b", "", // zero-width space
	"\u2060", "", // word joiner
	"\ufeff", "", // byte order mark / zero-width no-break space
	"\u00ad", "", // soft hyphen
)

// maxBlankRun is the most consecutive blank lines a cleaned paste keeps
// outside fenced code.
const maxBlankRun = 1

// cleanProsePaste normalizes pasted prose. It converts line endings to LF,
// replaces no-break spaces, drops zero-width characters and soft hyphens,
// trims trailing whitespace, collapses runs of blank lines to one and rejoins
// hard-wrapped paragraph lines with a single space. Lines inside fenced code
// keep their blank lines and are never joined. Quote characters are left as
// they are.
func cleanProsePaste(s string) string {
	s = proseInvisibles.Replace(normalizePasteText(s))
	lines := strings.Split(s, "\n")

	out := make([]string, 0, len(lines))
	inFence := false
	fenceMarker := ""
	blankRun := 0
	prevJoinable := false

	for _, raw := range lines {
		line := strings.TrimRight(raw, " \t")

		if inFence {
			out = append(out, line)
			if isFenceClose(line, fenceMarker) {
				inFence = false
			}
			continue
		}

		if marker, ok := fenceOpen(line); ok {
			inFence, fenceMarker = true, marker
			out = append(out, line)
			blankRun, prevJoinable = 0, false
			continue
		}

		if line == "" {
			blankRun++
			if blankRun <= maxBlankRun {
				out = append(out, line)
			}
			prevJoinable = false
			continue
		}
		blankRun = 0

		joinable := isParagraphLine(line)
		if joinable && prevJoinable {
			out[len(out)-1] += " " + line
		} else {
			out = append(out, line)
		}
		// A trailing backslash is a Markdown hard break: the next line
		// must stay on its own line.
		prevJoinable = joinable && !strings.HasSuffix(line, "\\")
	}
	return strings.Join(out, "\n")
}

// isParagraphLine reports whether a non-blank, right-trimmed line is plain
// paragraph text that may be joined to its neighbours. Anything that starts a
// Markdown block of its own is a boundary.
func isParagraphLine(line string) bool {
	switch {
	case line[0] == ' ' || line[0] == '\t': // indented code, list continuation
		return false
	case line[0] == '>': // blockquote
		return false
	case strings.Contains(line, "|"): // table row
		return false
	case isATXHeading(line), isListItem(line), isRuleOrUnderline(line):
		return false
	}
	return true
}

// isATXHeading reports whether line is a "# Heading" (1-6 hashes followed by a
// space or the end of the line). "#tag" is ordinary prose.
func isATXHeading(line string) bool {
	n := 0
	for n < len(line) && line[n] == '#' {
		n++
	}
	if n == 0 || n > 6 {
		return false
	}
	return n == len(line) || line[n] == ' ' || line[n] == '\t'
}

// isListItem reports whether line starts a bullet ("- ", "* ", "+ ") or
// ordered ("1. ", "1) ") list item.
func isListItem(line string) bool {
	if len(line) >= 2 && strings.IndexByte("-*+", line[0]) >= 0 && line[1] == ' ' {
		return true
	}
	n := 0
	for n < len(line) && n < 9 && line[n] >= '0' && line[n] <= '9' {
		n++
	}
	if n == 0 || n+1 >= len(line) {
		return false
	}
	return (line[n] == '.' || line[n] == ')') && line[n+1] == ' '
}

// isRuleOrUnderline reports whether line is a thematic break ("---", "***",
// "___", optionally spaced) or a setext heading underline ("===", "---").
func isRuleOrUnderline(line string) bool {
	compact := strings.ReplaceAll(line, " ", "")
	for _, c := range []string{"-", "=", "*", "_"} {
		if strings.Trim(compact, c) != "" {
			continue
		}
		// "=" underlines may be any length; the others need three.
		return c == "=" || len(compact) >= 3
	}
	return false
}

// fenceOpen reports whether line opens a fenced code block (``` or ~~~ with
// at most three spaces of indent) and returns the fence marker.
func fenceOpen(line string) (string, bool) {
	rest := strings.TrimLeft(line, " ")
	if len(line)-len(rest) > 3 {
		return "", false
	}
	for _, c := range []byte{'`', '~'} {
		n := 0
		for n < len(rest) && rest[n] == c {
			n++
		}
		if n >= 3 {
			return rest[:n], true
		}
	}
	return "", false
}

// isFenceClose reports whether line closes the fence opened with marker: the
// same character, at least as many of them, and nothing else on the line.
func isFenceClose(line, marker string) bool {
	rest := strings.TrimLeft(line, " ")
	if len(line)-len(rest) > 3 || !strings.HasPrefix(rest, marker) {
		return false
	}
	return strings.Trim(rest, marker[:1]) == ""
}

// isProsePath reports whether path is a Markdown or plain-text file whose
// pastes may be cleaned. Code files, logs and other formats always get the
// raw paste.
func isProsePath(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".md", ".markdown", ".mdown", ".mdx", ".txt", ".text":
		return true
	}
	return false
}
