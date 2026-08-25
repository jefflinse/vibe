// Package music discovers what's playing via AppleScript: Music.app
// exposes track BPM natively; Spotify gives track info only (BPM is then
// inferred from the track identity — a vibe, not a measurement).
package music

import (
	"context"
	"fmt"
	"hash/fnv"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// State is the current now-playing snapshot. The zero value means
// "nothing playing" — the TUI falls back to ambient mode. Artwork is
// fetched once per track change (not every poll) for the chameleon.
type State struct {
	App     string
	Track   string
	Artist  string
	Genre   string
	BPM     int
	Playing bool
	Artwork []byte
}

const musicScript = `if application "Music" is not running then return ""
tell application "Music"
	if player state is not playing then return ""
	set t to current track
	set n to name of t
	set a to artist of t
	set b to 0
	set g to ""
	try
		set b to BPM of t as integer
	end try
	try
		set g to genre of t as text
	end try
	return n & "|" & a & "|" & (b as text) & "|" & g
end tell`

const spotifyScript = `if application "Spotify" is not running then return ""
tell application "Spotify"
	if player state is not playing then return ""
	set n to name of current track
	set a to artist of current track
	return n & "|" & a & "|0"
end tell`

// changed compares the identity fields of two snapshots (Artwork
// excluded — it's derived, and slices aren't comparable anyway).
func changed(a, b State) bool {
	return a.App != b.App || a.Track != b.Track || a.Artist != b.Artist ||
		a.Genre != b.Genre || a.BPM != b.BPM || a.Playing != b.Playing
}

// Poll probes both players every couple of seconds and sends a State
// whenever the snapshot changes. Sends never block the poller.
func Poll(ctx context.Context, updates chan<- State) {
	send := func(s State) {
		select {
		case updates <- s:
		default:
		}
	}
	last := probe()
	if last.Playing {
		last.Artwork = fetchArtwork(last.App)
	}
	send(last)
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if s := probe(); changed(last, s) {
				if s.Playing {
					s.Artwork = fetchArtwork(s.App)
				}
				last = s
				send(s)
			}
		}
	}
}

const artworkScriptFmt = `set artData to ""
tell application "%s"
	if player state is not playing then return "none"
	try
		set artData to raw data of artwork 1 of current track
	on error
		return "none"
	end try
end tell
if artData is "" then return "none"
set fileRef to open for access (POSIX file "%s") with write permission
set eof of fileRef to 0
write artData to fileRef
close access fileRef
return "ok"`

// fetchArtwork pulls the current track's cover art bytes via a temp
// file (osascript mangles binary on stdout). Best effort: any failure
// just means no chameleon update this track.
func fetchArtwork(app string) []byte {
	if app != "Music" && app != "Spotify" {
		return nil
	}
	path := filepath.Join(os.TempDir(), fmt.Sprintf("vibe_artwork_%s.dat", app))
	os.Remove(path)
	script := fmt.Sprintf(artworkScriptFmt, app, path)
	actx, acancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer acancel()
	out, err := exec.CommandContext(actx, "osascript", "-e", script).Output()
	if err != nil || strings.TrimSpace(string(out)) != "ok" {
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	return data
}

func probe() State {
	if out, err := runScript(musicScript); err == nil {
		if s, ok := parseTrack(out, "Music"); ok {
			return s
		}
	}
	if out, err := runScript(spotifyScript); err == nil {
		if s, ok := parseTrack(out, "Spotify"); ok {
			return s
		}
	}
	return State{}
}

func runScript(script string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "osascript", "-e", script).Output()
	if err != nil {
		return "", err
	}
	return string(out), nil
}

func parseTrack(out, app string) (State, bool) {
	parts := strings.SplitN(strings.TrimSpace(out), "|", 4)
	if len(parts) < 3 || parts[0] == "" {
		return State{}, false
	}
	bpm, _ := strconv.Atoi(strings.TrimSpace(parts[2]))
	genre := ""
	if len(parts) == 4 {
		genre = strings.TrimSpace(parts[3])
	}
	if bpm <= 0 {
		bpm = inferredBPM(parts[0], parts[1])
	}
	return State{App: app, Track: parts[0], Artist: parts[1], Genre: genre, BPM: bpm, Playing: true}, true
}

// inferredBPM deterministically maps a track to a tempo in 72–138 bpm so
// Spotify (no AppleScript BPM) still drives the beat engine.
func inferredBPM(track, artist string) int {
	h := fnv.New32a()
	h.Write([]byte(track + "—" + artist))
	return 72 + int(h.Sum32()%67)
}
