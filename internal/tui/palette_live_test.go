package tui

import (
	"os"
	"testing"
)

// TestChameleonOnRealArtwork runs the chameleon against a real Music.app
// artwork dump when one is present (drop it at /tmp/vibe_artwork_Music.dat);
// skips otherwise so CI stays hermetic.
func TestChameleonOnRealArtwork(t *testing.T) {
	art, err := os.ReadFile("/tmp/vibe_artwork_Music.dat")
	if err != nil {
		t.Skip("no live artwork sample")
	}
	tm, ok := themeFromArtwork(art)
	if !ok {
		t.Fatal("real artwork failed to produce a theme")
	}
	if len(tm.accents) != 6 {
		t.Fatalf("accents: %v", tm.accents)
	}
	t.Logf("theme: %s accents: %v pink=%s muted=%s border=%s", tm.name, tm.accents, tm.pink, tm.muted, tm.border)
}
