package tui

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/jefflinse/vibe/internal/agent"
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
		// Left-aligned: diffs and markdown need a stable left edge to
		// read against. The 80s hellscape is retired.
		content = lipgloss.PlaceHorizontal(m.width, lipgloss.Left, content)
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
		tag := stErr().Render("~ " + dropTaglines[(m.beat.frame/2)%len(dropTaglines)] + " ~")
		if line := joinSpaced(w, []string{title, tag}, m.titleRight()); line != "" {
			return line
		}
		return truncateText(title+"  "+tag, w)
	}
	tag := stDim().Render("~ " + taglines[(m.beat.beat/8)%len(taglines)] + " ~")
	if m.batt.stage > 0 {
		tag = accentStyle(batteryStageColor(max(m.batt.stage, 1))).Bold(true).
			Render("~ " + m.batt.tagline() + " ~")
	}
	if line := joinSpaced(w, []string{title, tag}, m.titleRight()); line != "" {
		return line
	}
	return truncateText(title+"  "+m.titleRight(), w)
}

// titleRight is the title bar's right side: model + vibe battery.
func (m *model) titleRight() string {
	right := m.modelNameLabel()
	if batt := m.batteryLabel(); batt != "" {
		right = right + "  " + batt
	}
	return right
}

// batteryLabel renders the context-window meter: a ten-cell bar that
// shifts mint → yellow → orange → red, flashing past critical.
func (m *model) batteryLabel() string {
	if m.batt.used <= 0 || m.batt.window <= 0 {
		return ""
	}
	frac := m.batt.frac()
	cells := 10
	fill := int(frac*float64(cells) + 0.5)
	if fill > cells {
		fill = cells
	}
	color := th.mint
	switch {
	case frac >= 0.80:
		color = th.err
	case frac >= 0.65:
		color = th.orange
	case frac >= 0.50:
		color = th.yellow
	}
	glyph := "█"
	if frac >= 0.80 && m.beat.frame%2 == 0 {
		glyph = "▓" // critical: the bar itself panics
	}
	bar := strings.Repeat(glyph, fill) + strings.Repeat("░", cells-fill)
	st := lipgloss.NewStyle().Foreground(lipgloss.Color(color))
	return st.Render("🔋"+bar) + st.Render(fmt.Sprintf("%d%%", int(frac*100+0.5)))
}

func (m *model) modelNameLabel() string {
	if m.modelName == "" {
		return stDim().Render("no model · set VIBE_MODEL")
	}
	return stDim().Render(m.modelName)
}

func (m *model) nowPlayingView(w int) string {
	if !m.music.Playing || m.music.Track == "" {
		var left string
		if m.bpmOverride > 0 {
			left = accentStyle(m.liveAccent()).Render("♪") + " " + stText().Render("manual groove — no track needed")
		} else {
			left = stDim().Render("♪ silence — ambient mode")
		}
		eq := m.beat.ambientEQ(m.now)
		if m.bpmOverride > 0 {
			eq = m.beat.eq(m.now, 1)
		}
		bpmLabel := fmt.Sprintf("%dbpm", m.effectiveBPM())
		if m.bpmOverride > 0 {
			bpmLabel += " · manual"
		}
		right := stDim().Render(bpmLabel)
		if line := joinSpaced(w, []string{left, eq}, right); line != "" {
			return line
		}
		return truncateText(left+"  "+right, w)
	}
	left := accentStyle(m.liveAccent()).Render("♪") + " " +
		stText().Render(truncateText(sanitize(m.music.Track+" — "+m.music.Artist), max(10, w-20)))
	eq := m.beat.eq(m.now, 1)
	if m.dropping() {
		eq = m.beat.eqDrop(m.now)
	}
	bpmLabel := fmt.Sprintf("%dbpm", m.effectiveBPM())
	if m.bpmOverride > 0 {
		bpmLabel += " · manual"
	}
	right := stDim().Render(bpmLabel)
	if line := joinSpaced(w, []string{left, eq}, right); line != "" {
		return line
	}
	return truncateText(left+"  "+right, w)
}

// The dock: the plan renders INSIDE the input box, above the composer
// line — always in view, arrow-reachable from the cursor's home.
const maxDockItems = 5

func (m *model) dockHeight() int {
	n := len(m.todos)
	if n == 0 {
		return 0
	}
	if n > maxDockItems {
		return maxDockItems + 1 // 5 items + "… +N more"
	}
	return n
}

func (m *model) dockLines(inner int) []string {
	if len(m.todos) == 0 {
		return nil
	}
	var out []string
	for i, item := range m.todos {
		if len(out) == maxDockItems {
			out = append(out, stDim().Render(fmt.Sprintf("  … +%d more", len(m.todos)-maxDockItems)))
			break
		}
		out = append(out, m.dockLine(i, item, inner))
	}
	return out
}

func (m *model) dockLine(i int, item agent.TodoItem, width int) string {
	var status, body string
	switch item.Status {
	case agent.TodoActive:
		status = accentStyle(m.liveAccent()).Render("◐")
		body = accentStyle(m.liveAccent()).Render(truncateText(sanitize(item.Content), width))
	case agent.TodoDone:
		status = stDim().Render("✓")
		body = stDim().Strikethrough(true).Render(truncateText(sanitize(item.Content), width))
	case agent.TodoBlocked:
		status = accentStyle(th.orange).Render("⚠")
		body = accentStyle(th.orange).Render(truncateText(sanitize(item.Content), width))
	default:
		status = stDim().Render("○")
		body = stText().Render(truncateText(sanitize(item.Content), width))
	}
	if i == m.dockFocus {
		return accentStyle(m.liveAccent()).Bold(true).Render("▸ ") + status + " " + body
	}
	return "  " + status + " " + body
}

// composerView is the input box: the attention dock (when the agent
// keeps a plan) stacked above the composer, inside a rounded border
// whose color breathes with the beat (dim between beats, accent-hot on
// each pulse). During a drop it goes double-bordered and strobes.
func (m *model) composerView(w int) string {
	border := lipgloss.RoundedBorder()
	color := blendHex(th.border, accentHex(m.beat.beat), 0.2+0.7*m.beat.pulse(m.now))
	if m.dropping() {
		border = lipgloss.DoubleBorder()
		color = m.liveAccent()
	}
	style := lipgloss.NewStyle().
		Border(border).
		BorderForeground(lipgloss.Color(color)).
		Padding(0, 1).
		Width(w - 2)
	var lines []string
	if m.paletteOpen() {
		lines = m.paletteLines(w - 6)
	} else {
		lines = m.dockLines(w - 6)
	}
	lines = append(lines, strings.Split(m.composer.View(), "\n")...)
	return style.Render(strings.Join(lines, "\n"))
}

func (m *model) statusView(w int) string {
	var state string
	switch {
	case m.busy && m.dropping():
		state = accentStyle(m.liveAccent()).Render(m.beat.spinner()+" vibing…") + " " + stErr().Render("🔥")
	case m.busy:
		state = accentStyle(m.liveAccent()).Render(m.beat.spinner() + " vibing…")
	case m.dropping():
		state = stErr().Bold(true).Render("🔥 LIT")
	default:
		state = lipgloss.NewStyle().Foreground(lipgloss.Color(th.mint)).Render("✦ chill")
	}
	var hintParts []string
	switch {
	case m.paletteOpen():
		hintParts = []string{"↑↓ choose", "tab complete", "enter run"}
	case m.dockFocus >= 0:
		hintParts = []string{"enter toggle", "esc back", "↑↓ plan"}
	default:
		hintParts = []string{"enter send", "shift+enter newline", "/ commands", "pgup/pgdn scroll"}
		if len(m.todos) > 0 {
			hintParts = append([]string{"↓ plan"}, hintParts...)
		}
	}
	if m.busy {
		hintParts = append([]string{"esc interrupt"}, hintParts...)
	}
	hints := stDim().Render(strings.Join(hintParts, " · "))
	right := m.mascot() + "  " + stDim().Render("ctrl+c exit")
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
