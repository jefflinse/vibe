package tui

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

var taglines = []string{
	"stay chill",
	"ship good vibes",
	"features first",
	"maximum flowstate",
	"yes, and…",
	"no thoughts just vibes",
	"listen to the music",
	"the terminal is glowing",
}

func (m *model) View() tea.View {
	if m.now.IsZero() {
		m.now = time.Now()
	}
	w := m.chatWidth()

	composerView := m.composerView(w)

	lines := m.chatLines(w)
	m.linesLen = len(lines)
	vh := m.viewportHeight()
	m.clampScroll()
	start := min(m.scroll, max(0, len(lines)-vh))
	end := min(len(lines), start+vh)
	visible := append(lines[start:end], make([]string, max(0, vh-(end-start)))...)

	rows := []string{m.titleView(w), m.nowPlayingView(w)}
	if t := m.toastView(w); t != "" {
		rows = append(rows, t)
	}
	rows = append(rows, visible...)
	rows = append(rows, composerView, m.statusView(w))

	content := strings.Join(rows, "\n")
	if m.width > w {
		content = lipgloss.PlaceHorizontal(m.width, lipgloss.Center, content)
	}
	return tea.View{
		Content:     content,
		AltScreen:   true,
		MouseMode:   tea.MouseModeCellMotion,
		WindowTitle: "vibe ✦",
	}
}

func (m *model) chatLines(w int) []string {
	var lines []string
	for _, b := range m.blocks {
		lines = append(lines, b.render(m, w)...)
	}
	return lines
}

func (m *model) titleView(w int) string {
	title := accentStyle(m.liveAccent()).Bold(true).Render("✦ vibe ✦")
	if m.dropping() {
		tag := stErr.Render("~ " + dropTaglines[(m.beat.frame/2)%len(dropTaglines)] + " ~")
		if line := joinSpaced(w, []string{title, tag}, m.modelNameLabel()); line != "" {
			return line
		}
		return truncateText(title+"  "+tag, w)
	}
	tag := stDim.Render("~ " + taglines[(m.beat.beat/8)%len(taglines)] + " ~")
	if line := joinSpaced(w, []string{title, tag}, m.modelNameLabel()); line != "" {
		return line
	}
	return truncateText(title+"  "+m.modelNameLabel(), w)
}

func (m *model) modelNameLabel() string {
	if m.modelName == "" {
		return stDim.Render("no model · set VIBE_MODEL")
	}
	return stDim.Render(m.modelName)
}

func (m *model) nowPlayingView(w int) string {
	if !m.music.Playing || m.music.Track == "" {
		left := stDim.Render("♪ silence — ambient mode")
		eq := m.beat.ambientEQ(m.now)
		right := stDim.Render("60bpm")
		if line := joinSpaced(w, []string{left, eq}, right); line != "" {
			return line
		}
		return truncateText(left+"  "+right, w)
	}
	left := accentStyle(m.liveAccent()).Render("♪") + " " +
		stText.Render(truncateText(sanitize(m.music.Track+" — "+m.music.Artist), max(10, w-20)))
	eq := m.beat.eq(m.now, 1)
	if m.dropping() {
		eq = m.beat.eqDrop(m.now)
	}
	right := stDim.Render(fmt.Sprintf("%dbpm", m.music.BPM))
	if line := joinSpaced(w, []string{left, eq}, right); line != "" {
		return line
	}
	return truncateText(left+"  "+right, w)
}

// composerView is the input box: rounded border whose color breathes
// with the beat (dim between beats, accent-hot on each pulse). During
// a drop it goes double-bordered and strobes at frame rate.
func (m *model) composerView(w int) string {
	border := lipgloss.RoundedBorder()
	color := blendHex(cBorder, accentHex(m.beat.beat), 0.2+0.7*m.beat.pulse(m.now))
	if m.dropping() {
		border = lipgloss.DoubleBorder()
		color = m.liveAccent()
	}
	style := lipgloss.NewStyle().
		Border(border).
		BorderForeground(lipgloss.Color(color)).
		Padding(0, 1).
		Width(w - 2)
	return style.Render(m.composer.View())
}

func (m *model) statusView(w int) string {
	var state string
	switch {
	case m.busy && m.dropping():
		state = accentStyle(m.liveAccent()).Render(m.beat.spinner()+" vibing…") + " " + stErr.Render("🔥")
	case m.busy:
		state = accentStyle(m.liveAccent()).Render(m.beat.spinner() + " vibing…")
	case m.dropping():
		state = stErr.Bold(true).Render("🔥 LIT")
	default:
		state = lipgloss.NewStyle().Foreground(cMint).Render("✦ chill")
	}
	hints := stDim.Render("enter send · shift+enter newline · /clear · pgup/pgdn scroll")
	right := stDim.Render("ctrl+c exit")
	if line := joinSpaced(w, []string{state, hints}, right); line != "" {
		return line
	}
	return truncateText(state+"  "+right, w)
}

func (m *model) toastView(w int) string {
	if len(m.toasts) == 0 {
		return ""
	}
	t := m.toasts[len(m.toasts)-1]
	return "  " + t.style.Render(truncateText(sanitize(t.text), max(1, w-2)))
}
