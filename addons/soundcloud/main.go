// Command soundcloud is SoundCloud for Afloat, as a program of its own.
package main

import (
	"fmt"
	"os"

	"afloat/soundcloud/addon"
)

func main() {
	if err := addon.Run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
