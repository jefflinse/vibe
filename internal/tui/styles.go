package tui

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
	"charm.land/lipgloss/v2/compat"
)

// Vaporwave-ish palette on a Dracula base; static colors adapt to the
// terminal background. Dynamic beat-driven colors (blends, accent
// cycling) use the dark-palette hexes directly — vibe assumes a dark
// terminal, and they still read fine on light.
var (
	cPink   = compat.AdaptiveColor{Light: lipgloss.Color("#c93779"), Dark: lipgloss.Color("#ff79c6")}
	cPurple = compat.AdaptiveColor{Light: lipgloss.Color("#7c46c4"), Dark: lipgloss.Color("#bd93f9")}
	cCyan   = compat.AdaptiveColor{Light: lipgloss.Color("#0e8fa3"), Dark: lipgloss.Color("#8be9fd")}
	cMint   = compat.AdaptiveColor{Light: lipgloss.Color("#2c9f4b"), Dark: lipgloss.Color("#50fa7b")}
	cYellow = compat.AdaptiveColor{Light: lipgloss.Color("#a88f14"), Dark: lipgloss.Color("#f1fa8c")}
	cOrange = compat.AdaptiveColor{Light: lipgloss.Color("#c96f27"), Dark: lipgloss.Color("#ffb86c")}
	cText   = compat.AdaptiveColor{Light: lipgloss.Color("#33333d"), Dark: lipgloss.Color("#f2f2ef")}
	cMuted  = compat.AdaptiveColor{Light: lipgloss.Color("#78788c"), Dark: lipgloss.Color("#6272a4")}
	cUserBg = compat.AdaptiveColor{Light: lipgloss.Color("#f6e3ef"), Dark: lipgloss.Color("#3b2b45")}
	cErr    = compat.AdaptiveColor{Light: lipgloss.Color("#c73030"), Dark: lipgloss.Color("#ff5555")}
	cBorder = "#44475a"
)

var _ = cYellow // reserved for future flair
var _ = cOrange

// accentHexes cycles per beat across the palette.
var accentHexes = []string{"#ff79c6", "#bd93f9", "#8be9fd", "#50fa7b", "#f1fa8c", "#ffb86c"}

func accentHex(beat int) string {
	n := len(accentHexes)
	i := beat % n
	if i < 0 {
		i += n
	}
	return accentHexes[i]
}

var (
	stText      = lipgloss.NewStyle().Foreground(cText)
	stDim       = lipgloss.NewStyle().Foreground(cMuted)
	stErr       = lipgloss.NewStyle().Foreground(cErr)
	stYou       = lipgloss.NewStyle().Foreground(cPink).Bold(true)
	stTool      = lipgloss.NewStyle().Foreground(cCyan)
	stHeading   = lipgloss.NewStyle().Foreground(cPurple)
	stCode      = lipgloss.NewStyle().Foreground(cCyan)
	stUserBlock = lipgloss.NewStyle().
			Background(cUserBg).
			Foreground(cText).
			Border(lipgloss.Border{Left: "┃"}).
			BorderForeground(cPink).
			Padding(0, 1)
)

func accentStyle(beat int) lipgloss.Style {
	return lipgloss.NewStyle().Foreground(lipgloss.Color(accentHex(beat)))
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
