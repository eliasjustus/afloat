// Command youtube is YouTube for Afloat, as a program of its own.
package main

import (
	"fmt"
	"os"

	"afloat/internal/alive"
	"afloat/youtube/addon"
)

func main() {
	alive.Always()
	if err := addon.Run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
