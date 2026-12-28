// Command soundcloud is SoundCloud for Afloat, as a program of its own.
package main

import (
	"fmt"
	"os"

	"afloat/internal/alive"
	"afloat/soundcloud/addon"
)

func main() {
	alive.Always()
	if err := addon.Run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
