package tui

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"

	"github.com/jefflinse/vibe/internal/music"
)

func solidArtwork(t *testing.T, pct float64) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 40, 40))
	split := int(float64(40) * pct)
	for y := 0; y < 40; y++ {
		for x := 0; x < 40; x++ {
			if x < split {
				img.Set(x, y, color.RGBA{R: 255, A: 255}) // hot red
			} else {
				img.Set(x, y, color.RGBA{G: 128, B: 255, A: 255}) // periwinkle blue
			}
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestThemeFromArtwork(t *testing.T) {
	defer setTheme("synthwave")
	art := solidArtwork(t, 0.7)
	tm, ok := themeFromArtwork(art)
	if !ok {
		t.Fatal("themeFromArtwork failed on valid PNG")
	}
	if tm.name != "auto" || len(tm.accents) != 6 {
		t.Fatalf("theme malformed: %+v", tm)
	}
	primary := hexToHSL(tm.accents[0])
	if hueDist(primary.h, 0) > 25 { // dominant region was red (hue 0)
		t.Fatalf("primary accent hue = %.0f, want ~0 (red)", primary.h)
	}
	if primary.s < 0.5 || primary.l < 0.55 {
		t.Fatalf("accent not readable: s=%.2f l=%.2f", primary.s, primary.l)
	}
	for _, hex := range tm.accents {
		if len(hex) != 7 || hex[0] != '#' {
			t.Fatalf("bad hex %q", hex)
		}
	}
	// second distinct hue (the periwinkle region) should be present
	foundBlue := false
	for _, hex := range tm.accents {
		if hueDist(hexToHSL(hex).h, 230) < 40 {
			foundBlue = true
		}
	}
	if !foundBlue {
		t.Fatalf("secondary album hue missing from accents: %v", tm.accents)
	}
}

func TestDecodeArtworkJunkPrefix(t *testing.T) {
	art := solidArtwork(t, 0.5)
	junk := append([]byte("garbage-from-osascript\x00\x01"), art...)
	img, ok := decodeArtwork(junk)
	if !ok || img == nil {
		t.Fatal("junk-prefixed artwork failed to decode")
	}
}

func TestDecodeArtworkGarbage(t *testing.T) {
	if _, ok := decodeArtwork([]byte("not an image at all")); ok {
		t.Fatal("garbage decoded")
	}
	if _, ok := themeFromArtwork(nil); ok {
		t.Fatal("nil artwork produced a theme")
	}
}

func TestChameleonAutoTheme(t *testing.T) {
	defer setTheme("synthwave")
	m := newTestModel()

	// music arrives with artwork but chameleon is off
	m.applyMusic(musicWithArtwork("Red Album", solidArtwork(t, 1.0)))
	if th.name != "synthwave" {
		t.Fatalf("chameleon applied while disabled: %s", th.name)
	}

	// enable via /theme auto — applies immediately from stored artwork
	if _, handled := m.themeCommand("/theme auto"); !handled {
		t.Fatal("/theme auto not handled")
	}
	if !m.autoTheme || th.name != "auto" {
		t.Fatalf("chameleon not on: auto=%v theme=%s", m.autoTheme, th.name)
	}

	// same track again: no re-theme needed, stays put
	before := th
	m.applyMusic(musicWithArtwork("Red Album", solidArtwork(t, 0.0)))
	if th.pink != before.pink {
		t.Fatal("re-themed same track")
	}

	// new track with different art: re-theme
	m.applyMusic(musicWithArtwork("Blue Album", blueArtwork(t)))
	if th.pink == before.pink {
		t.Fatal("new track did not re-theme")
	}

	// manual theme takes the wheel back
	m.themeCommand("/theme matrix")
	if m.autoTheme || th.name != "matrix" {
		t.Fatalf("manual theme did not disable chameleon: auto=%v theme=%s", m.autoTheme, th.name)
	}
}

func musicWithArtwork(track string, art []byte) music.State {
	return music.State{App: "Music", Track: track, Artist: "A", BPM: 120, Playing: true, Artwork: art}
}

func blueArtwork(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 40, 40))
	for y := 0; y < 40; y++ {
		for x := 0; x < 40; x++ {
			img.Set(x, y, color.RGBA{B: 255, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}
