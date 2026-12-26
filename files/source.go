package files

import (
	"context"

	"afloat/library"
	"afloat/source"
)

// Source is what is on this computer, as the listener knows it. How it is read
// is Local's: nobody looks for songs there, or asks it for a stream.
func Source() source.Source { return source.Source{ID: library.File, Name: "file"} }

// Local reads what is on this computer. known are the stamps of files as they
// were read before.
type Local struct {
	Read func(ctx context.Context, path string, known map[string]string) ([]library.Place, error) // the songs at a path
	// Music gives those in a folder, the newest first. nil: there is no music
	// folder.
	Music func(ctx context.Context, folder string, known map[string]string) ([]library.Place, error)
	Usual func() string // the desktop's music folder, "" where there is none
}

// Here is this computer.
func Here() Local { return Local{Read, Newest, Music} }
