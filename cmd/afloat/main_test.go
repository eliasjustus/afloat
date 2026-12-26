package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The test's program is Afloat itself where this says so.
func TestMain(m *testing.M) {
	if os.Getenv("AFLOAT_IS_PROGRAM") != "" {
		main()
		return
	}
	if os.Getenv("AFLOAT_STANDS_IN") != "" && strings.HasPrefix(filepath.Base(os.Args[0]), "afloat-") {
		standsIn()
		return
	}
	os.Exit(m.Run())
}
