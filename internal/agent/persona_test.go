package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPersonaDirective(t *testing.T) {
	cases := []struct {
		genre string
		bpm   int
		want  string
	}{
		{"Death Metal", 140, "HIGH VOLTAGE"},
		{"Hip-Hop", 92, "IN THE POCKET"},
		{"Electronic", 128, "DANCE FLOOR"},
		{"Pop", 114, "TOP OF THE CHARTS"},
		{"Lo-Fi Beats", 78, "LO-FI"},
		{"Ambient", 60, "LO-FI"},
		{"Country", 90, "FRONT PORCH"},
		{"Alt Rock", 130, "GARAGE"},
		{"", 130, "UPTEMPO"},
		{"", 80, "SLOW JAM"},
		{"", 105, "STEADY GROOVE"},
		{"", 0, ""},
	}
	for _, c := range cases {
		got := personaDirective(c.genre, c.bpm)
		if c.want == "" {
			if got != "" {
				t.Errorf("personaDirective(%q,%d) = %q, want empty", c.genre, c.bpm, got)
			}
			continue
		}
		if !strings.Contains(got, c.want) {
			t.Errorf("personaDirective(%q,%d) = %q, want it to mention %q", c.genre, c.bpm, got, c.want)
		}
	}
}

func TestSystemPromptIncludesPersona(t *testing.T) {
	p := systemPrompt(VibeContext{Track: "T", Artist: "A", Genre: "Synthwave", BPM: 118, Playing: true})
	if !strings.Contains(p, "NOW PLAYING: T — A (Synthwave, 118 bpm") {
		t.Errorf("now-playing line malformed:\n%s", p)
	}
	if !strings.Contains(p, "DANCE FLOOR") {
		t.Errorf("persona directive missing from prompt:\n%s", p)
	}
}

func TestLineDiff(t *testing.T) {
	old := "alpha\nbeta\ngamma\ndelta"
	new := "alpha\nBETA\ngamma\ndelta"
	d := lineDiff(old, new, 20)
	want := []string{"-beta", "+BETA"}
	if strings.Join(d, "|") != strings.Join(want, "|") {
		t.Fatalf("diff = %v, want %v", d, want)
	}
}

func TestLineDiffCap(t *testing.T) {
	old := strings.Repeat("x\n", 50)
	new := strings.Repeat("y\n", 50)
	d := lineDiff(old, new, 10)
	if len(d) != 11 || !strings.HasPrefix(d[len(d)-1], "… ") {
		t.Fatalf("cap failed: %d lines, last=%q", len(d), d[len(d)-1])
	}
}

func TestEditFileToolDiff(t *testing.T) {
	dir := t.TempDir()
	oldWd, _ := os.Getwd()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(oldWd)

	if err := os.WriteFile("f.txt", []byte("keep\nchange me\nkeep"), 0o644); err != nil {
		t.Fatal(err)
	}
	args := []byte(`{"path":"f.txt","old_string":"change me","new_string":"changed, brah"}`)
	result, diff, err := editFileTool(nil, args)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(result, "edited f.txt") {
		t.Fatalf("result = %q", result)
	}
	joined := strings.Join(diff, "|")
	if joined != "-change me|+changed, brah" {
		t.Fatalf("diff = %q", joined)
	}
	data, _ := os.ReadFile(filepath.Join(dir, "f.txt"))
	if string(data) != "keep\nchanged, brah\nkeep" {
		t.Fatalf("file = %q", data)
	}
}
