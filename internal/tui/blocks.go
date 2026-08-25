package tui

import (
	"strings"

	"charm.land/lipgloss/v2"
)

type blockKind int

const (
	blkWelcome blockKind = iota
	blkUser
	blkAgent
	blkTool
	blkError
	blkInfo
	blkSubagent
)

// block is one chat transcript unit. Finished blocks are immutable and
// render-cached by width; live blocks (streaming agent text, running
// tools) re-render every frame because they depend on beat state.
type block struct {
	kind     blockKind
	text     string
	toolName string
	detail   string // tool: args summary
	result   string // tool: result preview
	diff     []string
	running  bool
	failed   bool
	done     bool // agent block finished streaming → markdown render
	accent   int  // beat index at creation, for the byline color
	vibeSeed int  // tool: deterministic phrase pick
	cachedW  int
	cached   []string

	subID     string // subagent: session-unique worker id
	role      string // subagent: display role
	toolLine  string // subagent: current worker tool, while running
	errorText string // subagent: failure message
}

func (b *block) live(m *model) bool {
	if b.kind == blkAgent && !b.done {
		return true
	}
	return b.running
}

func (b *block) render(m *model, width int) []string {
	if !b.live(m) && b.cachedW == width && b.cached != nil {
		return b.cached
	}
	lines := b.renderLines(m, width)
	if !b.live(m) {
		b.cachedW, b.cached = width, lines
	}
	return lines
}

func (b *block) renderLines(m *model, width int) []string {
	switch b.kind {
	case blkWelcome:
		head := accentStyle(accentHex(b.accent)).Bold(true).Render("✦ welcome to vibe ✦")
		body := wrapText(stText().Render("the music's playing and the terminal's glowing — what are we building today?"), width)
		out := []string{head, ""}
		out = append(out, body...)
		return append(out, "")

	case blkUser:
		byline := stYou().Render("you")
		body := stUserBlock().Width(max(1, width-1)).Render(sanitize(b.text))
		out := []string{byline}
		out = append(out, strings.Split(body, "\n")...)
		return append(out, "")

	case blkAgent:
		byline := lipgloss.NewStyle().Foreground(lipgloss.Color(accentHex(b.accent))).Bold(true).Render("vibe ✦")
		out := []string{byline}
		inner := max(1, width-4)
		if !b.done {
			lines := wrapText(sanitize(b.text), inner)
			if len(lines) == 0 {
				lines = []string{""}
			}
			for i, l := range lines {
				styled := stText().Render(l)
				if i == len(lines)-1 {
					styled += accentStyle(m.liveAccent()).Render(" ▌")
				}
				out = append(out, "  "+styled)
			}
		} else {
			for _, l := range renderMarkdownLines(b.text, inner) {
				out = append(out, "  "+l)
			}
		}
		return append(out, "")

	case blkTool:
		// While running, the phrase rotates through its pool every few
		// spinner frames; finished calls settle on their seeded pick.
		spin := 0
		var status string
		switch {
		case b.running:
			status = accentStyle(m.liveAccent()).Render(m.beat.spinner())
			spin = max(0, m.beat.frame/8)
		case b.failed:
			status = stErr().Render("✗")
		default:
			status = lipgloss.NewStyle().Foreground(lipgloss.Color(th.mint)).Render("✓")
		}
		phraseStyle := lipgloss.NewStyle().Foreground(lipgloss.Color(accentHex(b.accent))).Italic(true)
		line := status + " " + phraseStyle.Render(toolVibe(b.toolName, b.vibeSeed, spin))
		line += " " + stDim().Render("· "+b.toolName)
		if b.detail != "" {
			detailW := width - lipgloss.Width(line) - 2
			if detailW > 4 {
				line += " " + stDim().Render(truncateText(sanitize(b.detail), detailW))
			}
		}
		out := []string{truncateText(line, width)}
		if !b.running && len(b.diff) > 0 {
			maxLines := 12
			for _, dl := range b.diff {
				if len(out)-1 >= maxLines+1 {
					break
				}
				var styled string
				switch {
				case len(dl) > 0 && dl[0] == '+':
					styled = stAdd().Render(truncateText("  + "+sanitize(dl[1:]), max(1, width-2)))
				case len(dl) > 0 && dl[0] == '-':
					styled = stDel().Render(truncateText("  - "+sanitize(dl[1:]), max(1, width-2)))
				default:
					styled = stDim().Render(truncateText("  "+sanitize(dl), max(1, width-2)))
				}
				out = append(out, styled)
			}
		} else if !b.running && b.result != "" {
			maxLines := 2
			style := stDim()
			if b.failed {
				maxLines = 8
				style = stErr()
			}
			lines := wrapText(sanitize(b.result), max(1, width-4))
			if len(lines) > maxLines {
				lines = lines[:maxLines]
				lines = append(lines, "…")
			}
			for _, l := range lines {
				out = append(out, "  "+style.Render(truncateText(l, max(1, width-2))))
			}
		}
		return append(out, "")

	case blkError:
		out := []string{stErr().Bold(true).Render("✗ oops — all good though")}
		out = append(out, wrapText(stErr().Render(sanitize(b.text)), max(1, width))...)
		return append(out, "")

	case blkInfo:
		out := wrapText(stDim().Italic(true).Render(sanitize(b.text)), max(1, width))
		return append(out, "")

	case blkSubagent:
		// The worker's box: hand-composed side borders on one common
		// width — lipgloss box borders on two-sided structs render
		// phantom blank top/bottom rows, and per-line renders wander.
		inner := max(1, width-6)
		bylineStyle := accentStyle(accentHex(b.accent)).Bold(true)
		var byline string
		switch {
		case b.running:
			byline = m.beat.spinner() + " " + bylineStyle.Render("vibe "+b.role+" ✦")
		case b.failed:
			byline = stErr().Render("✗ vibe " + b.role + " hit a snag")
		default:
			byline = lipgloss.NewStyle().Foreground(lipgloss.Color(th.mint)).Bold(true).Render("✓ vibe " + b.role)
		}
		out := []string{byline}

		borderColor := accentHex(b.accent)
		if b.running {
			borderColor = blendHex(th.border, accentHex(b.accent), 0.3+0.7*m.beat.pulse(m.now))
		}
		side := lipgloss.NewStyle().Foreground(lipgloss.Color(borderColor)).Render("┃")
		row := func(content string, cursor bool) string {
			if cursor {
				content += " ▌"
			}
			if pad := inner - lipgloss.Width(content); pad > 0 {
				content += strings.Repeat(" ", pad)
			}
			return side + " " + content + " " + side
		}

		if b.running {
			// Tail window: show the worker's last few lines, not its
			// whole stream — the transcript stays readable.
			const liveRows = 6
			var lines []string
			if b.text != "" {
				lines = wrapText(sanitize(b.text), inner-2)
			}
			if b.toolLine != "" {
				lines = append(lines, stDim().Italic(true).Render(truncateText(sanitize(b.toolLine), inner-2)))
			}
			if len(lines) == 0 {
				lines = []string{stDim().Italic(true).Render("working it…")}
			}
			if len(lines) > liveRows {
				lines = append([]string{stDim().Render("…")}, lines[len(lines)-liveRows:]...)
			}
			for i, l := range lines {
				out = append(out, row(l, i == len(lines)-1 && b.text != ""))
			}
		} else {
			if b.failed && b.errorText != "" {
				out = append(out, wrapText(stErr().Render(sanitize(b.errorText)), max(1, width-2))...)
			}
			if b.text != "" {
				for _, l := range renderMarkdownLines(b.text, inner) {
					out = append(out, row(truncateText(l, inner), false))
				}
			}
		}
		return append(out, "")
	}
	return nil
}

// joinSpaced lays out parts left-aligned except the last, which is
// right-aligned; returns "" if everything doesn't fit.
func joinSpaced(w int, leftParts []string, right string) string {
	leftWidth := len(leftParts) - 1 // the join spaces
	for _, p := range leftParts {
		leftWidth += lipgloss.Width(p)
	}
	rightWidth := lipgloss.Width(right)
	gap := w - leftWidth - rightWidth
	if gap < 1 {
		return ""
	}
	return strings.Join(leftParts, " ") + strings.Repeat(" ", gap) + right
}
