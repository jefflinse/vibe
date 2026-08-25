package tui

import (
	"bytes"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"math"
	"sort"
	"strconv"
	"strings"

	_ "golang.org/x/image/tiff"
)

// The Chameleon: decode the album art, pull its dominant hues, and
// re-theme the entire TUI to match the record. `/theme auto` rides it.

var artworkMagics = [][]byte{
	{0x89, 'P', 'N', 'G'},  // PNG
	{0xff, 0xd8, 0xff},     // JPEG
	{'I', 'I', 0x2a, 0x00}, // TIFF little-endian
	{'M', 'M', 0x00, 0x2a}, // TIFF big-endian
}

// decodeArtwork finds the image inside the AppleScript payload (a junk
// prefix can precede the magic bytes) and decodes it.
func decodeArtwork(b []byte) (image.Image, bool) {
	best := -1
	for _, magic := range artworkMagics {
		if i := bytes.Index(b, magic); i >= 0 && (best < 0 || i < best) {
			best = i
		}
	}
	if best < 0 {
		return nil, false
	}
	img, _, err := image.Decode(bytes.NewReader(b[best:]))
	if err != nil {
		return nil, false
	}
	return img, true
}

type hslColor struct{ h, s, l float64 }

// extractPalette samples the image on a grid, weights pixels by
// saturation (vibrant pixels speak for the record; grays don't), and
// returns up to three hue-distinct averages.
func extractPalette(img image.Image) []hslColor {
	b := img.Bounds()
	type bucket struct{ sumS, sumL, w float64 }
	buckets := make([]bucket, 12)
	for y := b.Min.Y; y < b.Max.Y; y += max(1, b.Dy()/24) {
		for x := b.Min.X; x < b.Max.X; x += max(1, b.Dx()/24) {
			r, g, bl, a := img.At(x, y).RGBA()
			if a < 0x2000 {
				continue // transparent
			}
			h, s, l := rgbToHSL(float64(r)/65535, float64(g)/65535, float64(bl)/65535)
			if l < 0.16 || l > 0.92 {
				continue // near-black / near-white: ink and paper, not palette
			}
			w := 0.25 + s
			if s < 0.18 {
				w *= 0.15 // grays barely count
			}
			bi := int(h/30) % 12
			buckets[bi].sumS += s * w
			buckets[bi].sumL += l * w
			buckets[bi].w += w
		}
	}
	type cand struct {
		c hslColor
		w float64
	}
	var cands []cand
	for i, bk := range buckets {
		if bk.w == 0 {
			continue
		}
		cands = append(cands, cand{hslColor{float64(i)*30 + 15, bk.sumS / bk.w, bk.sumL / bk.w}, bk.w})
	}
	sort.Slice(cands, func(i, j int) bool { return cands[i].w > cands[j].w })
	var picked []hslColor
	for _, c := range cands {
		distinct := true
		for _, p := range picked {
			if hueDist(p.h, c.c.h) < 40 {
				distinct = false
				break
			}
		}
		if distinct {
			picked = append(picked, c.c)
		}
		if len(picked) == 3 {
			break
		}
	}
	return picked
}

// themeFromArtwork builds a full vibe theme from cover art: accents
// boosted to terminal-readable saturation/lightness, structural colors
// derived from the primary hue.
func themeFromArtwork(art []byte) (theme, bool) {
	img, ok := decodeArtwork(art)
	if !ok {
		return theme{}, false
	}
	pal := extractPalette(img)
	if len(pal) == 0 {
		return theme{}, false
	}
	boost := func(c hslColor) hslColor {
		c.s = clampF(c.s, 0.55, 0.95)
		c.l = clampF(c.l, 0.58, 0.78)
		return c
	}
	c1 := boost(pal[0])
	c2 := boost(hslOr(pal, 1, hslColor{math.Mod(c1.h+40, 360), 0.6, 0.7}))
	c3 := boost(hslOr(pal, 2, hslColor{math.Mod(c1.h+80, 360), 0.6, 0.7}))
	comp := hslColor{math.Mod(c1.h+180, 360), 0.65, 0.68}
	comp2 := hslColor{math.Mod(c2.h+180, 360), 0.6, 0.7}
	shift := hslColor{math.Mod(c3.h+25, 360), 0.65, 0.72}
	return theme{
		name:    "auto",
		pink:    hslToHex(c1),
		purple:  hslToHex(c2),
		cyan:    hslToHex(c3),
		mint:    hslToHex(comp),
		yellow:  hslToHex(hslColor{math.Mod(c1.h+30, 360), 0.7, 0.75}),
		orange:  hslToHex(hslColor{math.Mod(c1.h+335, 360), 0.75, 0.7}),
		text:    "#f2f2ef",
		muted:   hslToHex(hslColor{c1.h, 0.30, 0.56}),
		userBg:  hslToHex(hslColor{c1.h, 0.35, 0.13}),
		err:     "#ff5555",
		border:  hslToHex(hslColor{c1.h, 0.28, 0.30}),
		diffAdd: hslToHex(hslColor{140, 0.6, 0.65}),
		diffDel: "#ff5555",
		accents: []string{hslToHex(c1), hslToHex(c2), hslToHex(c3), hslToHex(comp), hslToHex(comp2), hslToHex(shift)},
	}, true
}

func hslOr(pal []hslColor, i int, fallback hslColor) hslColor {
	if i < len(pal) {
		return pal[i]
	}
	return fallback
}

func hueDist(a, b float64) float64 {
	d := math.Abs(a - b)
	if d > 180 {
		d = 360 - d
	}
	return d
}

func clampF(v, lo, hi float64) float64 { return math.Max(lo, math.Min(hi, v)) }

func rgbToHSL(r, g, b float64) (float64, float64, float64) {
	maxC := math.Max(r, math.Max(g, b))
	minC := math.Min(r, math.Min(g, b))
	l := (maxC + minC) / 2
	if maxC == minC {
		return 0, 0, l
	}
	d := maxC - minC
	s := d / (1 - math.Abs(2*l-1))
	var h float64
	switch maxC {
	case r:
		h = math.Mod((g-b)/d, 6)
	case g:
		h = (b-r)/d + 2
	default:
		h = (r-g)/d + 4
	}
	return math.Mod(h*60+360, 360), s, l
}

func hslToHex(c hslColor) string {
	h, s, l := c.h, clampF(c.s, 0, 1), clampF(c.l, 0, 1)
	c1 := (1 - math.Abs(2*l-1)) * s
	x := c1 * (1 - math.Abs(math.Mod(h/60, 2)-1))
	m := l - c1/2
	var r, g, b float64
	switch {
	case h < 60:
		r, g, b = c1, x, 0
	case h < 120:
		r, g, b = x, c1, 0
	case h < 180:
		r, g, b = 0, c1, x
	case h < 240:
		r, g, b = 0, x, c1
	case h < 300:
		r, g, b = x, 0, c1
	default:
		r, g, b = c1, 0, x
	}
	f := func(v float64) string {
		s := strconv.FormatInt(int64(math.Round((v+m)*255)), 16)
		if len(s) == 1 {
			s = "0" + s
		}
		return s
	}
	return strings.ToUpper("#" + f(r) + f(g) + f(b))
}

func hexToHSL(hex string) hslColor {
	s := strings.TrimPrefix(hex, "#")
	r, _ := strconv.ParseUint(s[0:2], 16, 8)
	g, _ := strconv.ParseUint(s[2:4], 16, 8)
	b, _ := strconv.ParseUint(s[4:6], 16, 8)
	h, sat, l := rgbToHSL(float64(r)/255, float64(g)/255, float64(b)/255)
	return hslColor{h, sat, l}
}
