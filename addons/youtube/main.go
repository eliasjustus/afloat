// Command youtube is YouTube for Afloat, as a program of its own.
package main

import (
	"fmt"
	"os"

	"afloat/youtube/addon"
)

func main() {
	if err := addon.Run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
