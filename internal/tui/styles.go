package tui

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
)

// Themes are dark-first (vibe assumes a dark terminal) and swap at
// runtime via /theme. All colors are plain hex strings so they can feed
// both lipgloss styles and the beat-blend math.
type theme struct {
	name    string
	pink    string
	purple  string
	cyan    string
	mint    string
	yellow  string
	orange  string
	text    string
	muted   string
	userBg  string
	err     string
	border  string
	diffAdd string
	diffDel string
	accents []string
}

var themeOrder = []string{"synthwave", "citypop", "nightdrive", "candy", "matrix"}

var themes = map[string]theme{
	"synthwave": {
		name: "synthwave", pink: "#ff79c6", purple: "#bd93f9", cyan: "#8be9fd", mint: "#50fa7b",
		yellow: "#f1fa8c", orange: "#ffb86c", text: "#f2f2ef", muted: "#6272a4", userBg: "#3b2b45",
		err: "#ff5555", border: "#44475a", diffAdd: "#50fa7b", diffDel: "#ff5555",
		accents: []string{"#ff79c6", "#bd93f9", "#8be9fd", "#50fa7b", "#f1fa8c", "#ffb86c"},
	},
	"citypop": {
		name: "citypop", pink: "#ff9ecb", purple: "#c4a7ff", cyan: "#93e5ff", mint: "#8affc1",
		yellow: "#ffe3a3", orange: "#ffb08a", text: "#f5f0ff", muted: "#8d84a8", userBg: "#46325a",
		err: "#ff6b81", border: "#57497a", diffAdd: "#8affc1", diffDel: "#ff6b81",
		accents: []string{"#ff9ecb", "#c4a7ff", "#93e5ff", "#8affc1", "#ffe3a3", "#ffb08a"},
	},
	"nightdrive": {
		name: "nightdrive", pink: "#ff5555", purple: "#bd93f9", cyan: "#8be9fd", mint: "#50fa7b",
		yellow: "#f1fa8c", orange: "#ffb86c", text: "#e8e8e8", muted: "#565975", userBg: "#2a2138",
		err: "#ff4757", border: "#3a3d5c", diffAdd: "#50fa7b", diffDel: "#ff4757",
		accents: []string{"#ff5555", "#bd93f9", "#8be9fd"},
	},
	"candy": {
		name: "candy", pink: "#ff8fab", purple: "#cdb4ff", cyan: "#a0f0ed", mint: "#b8f28b",
		yellow: "#ffe07d", orange: "#ffb07c", text: "#fff5f7", muted: "#a08ca8", userBg: "#52315f",
		err: "#ff5d8f", border: "#7a5c8a", diffAdd: "#b8f28b", diffDel: "#ff5d8f",
		accents: []string{"#ff8fab", "#cdb4ff", "#a0f0ed", "#b8f28b", "#ffe07d", "#ffb07c"},
	},
	"matrix": {
		name: "matrix", pink: "#3fff9c", purple: "#7dffb0", cyan: "#2ee87a", mint: "#50fa7b",
		yellow: "#b8ffd0", orange: "#7dffb0", text: "#c9ffd8", muted: "#3f7a58", userBg: "#123524",
		err: "#ff5555", border: "#1f4d33", diffAdd: "#50fa7b", diffDel: "#ff8888",
		accents: []string{"#50fa7b", "#3fff9c", "#7dffb0", "#2ee87a"},
	},
}

var th = themes["synthwave"]

func setTheme(name string) bool {
	if t, ok := themes[name]; ok {
		th = t
		return true
	}
	return false
}

// setThemeDirect installs a generated theme (the chameleon).
func setThemeDirect(t theme) { th = t }

// Style constructors read the live theme, so a /theme switch
// re-colors everything on the next render.

func stText() lipgloss.Style { return lipgloss.NewStyle().Foreground(lipgloss.Color(th.text)) }
func stDim() lipgloss.Style  { return lipgloss.NewStyle().Foreground(lipgloss.Color(th.muted)) }
func stErr() lipgloss.Style  { return lipgloss.NewStyle().Foreground(lipgloss.Color(th.err)) }

func stYou() lipgloss.Style {
	return lipgloss.NewStyle().Foreground(lipgloss.Color(th.pink)).Bold(true)
}
func stTool() lipgloss.Style { return lipgloss.NewStyle().Foreground(lipgloss.Color(th.cyan)) }
func stHeading() lipgloss.Style {
	return lipgloss.NewStyle().Foreground(lipgloss.Color(th.purple))
}
func stCode() lipgloss.Style { return lipgloss.NewStyle().Foreground(lipgloss.Color(th.cyan)) }
func stAdd() lipgloss.Style {
	return lipgloss.NewStyle().Foreground(lipgloss.Color(th.diffAdd))
}
func stDel() lipgloss.Style {
	return lipgloss.NewStyle().Foreground(lipgloss.Color(th.diffDel))
}

func stSubagentText() lipgloss.Style {
	return lipgloss.NewStyle().Foreground(lipgloss.Color(th.purple))
}

func stUserBlock() lipgloss.Style {
	return lipgloss.NewStyle().
		Background(lipgloss.Color(th.userBg)).
		Foreground(lipgloss.Color(th.text)).
		Border(lipgloss.Border{Left: "┃"}).
		BorderForeground(lipgloss.Color(th.pink)).
		Padding(0, 1)
}

func accentStyle(hex string) lipgloss.Style {
	return lipgloss.NewStyle().Foreground(lipgloss.Color(hex))
}

// accentHex cycles across the theme's accent list, one step per beat.
func accentHex(beat int) string {
	acc := th.accents
	n := len(acc)
	i := beat % n
	if i < 0 {
		i += n
	}
	return acc[i]
}

// blendHex linearly interpolates two #rrggbb colors.
func blendHex(a, b string, t float64) string {
	t = math.Max(0, math.Min(1, t))
	ar, ag, ab := hexRGB(a)
	br, bg, bb := hexRGB(b)
	return fmt.Sprintf("#%02x%02x%02x",
		byte(math.Round(ar+(br-ar)*t)),
		byte(math.Round(ag+(bg-ag)*t)),
		byte(math.Round(ab+(bb-ab)*t)),
	)
}

func hexRGB(s string) (float64, float64, float64) {
	s = strings.TrimPrefix(s, "#")
	if len(s) == 3 {
		s = string([]byte{s[0], s[0], s[1], s[1], s[2], s[2]})
	}
	r, _ := strconv.ParseUint(s[0:2], 16, 8)
	g, _ := strconv.ParseUint(s[2:4], 16, 8)
	b, _ := strconv.ParseUint(s[4:6], 16, 8)
	return float64(r), float64(g), float64(b)
}
