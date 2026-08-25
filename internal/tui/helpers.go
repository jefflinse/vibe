package tui

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// sanitize strips terminal-hostile bytes from model/user text before it
// is rendered or measured.
func sanitize(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	s = strings.ReplaceAll(s, "\t", "    ")
	return strings.Map(func(r rune) rune {
		if r == '\n' {
			return r
		}
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, s)
}

func truncateText(s string, w int) string {
	if w < 1 {
		return ""
	}
	if lipgloss.Width(s) <= w {
		return s
	}
	return ansi.Truncate(s, w, "…")
}

// wrapText word-wraps ANSI-styled text, hard-breaking words wider than
// the limit.
func wrapText(s string, width int) []string {
	width = max(1, width)
	var out []string
	for _, line := range strings.Split(s, "\n") {
		if lipgloss.Width(line) <= width {
			out = append(out, line)
			continue
		}
		for _, l := range strings.Split(ansi.Wrap(line, width, ""), "\n") {
			if lipgloss.Width(l) <= width {
				out = append(out, l)
				continue
			}
			out = append(out, strings.Split(ansi.Hardwrap(l, width, true), "\n")...)
		}
	}
	return out
}
