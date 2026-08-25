package main

import (
	"fmt"
	"os"

	"github.com/jefflinse/vibe/internal/tui"
)

func main() {
	if err := tui.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "vibe:", err)
		os.Exit(1)
	}
}
