package youtube

import (
	"context"

	"afloat/library"
	"afloat/source"
)

// Answers is what the source is made of: a Client.
type Answers interface {
	Search(ctx context.Context, words string) ([]library.Place, error)
	Radio(ctx context.Context, id string) ([]library.Place, error)
	Further(ctx context.Context, id string) ([]library.Place, error)
	Open(ctx context.Context, list string) (library.List, []library.Place, error)
}

// Pictures are the sites that its covers are on, and Needs what its songs
// don't play without.
var (
	Pictures = []string{"ytimg.com", "googleusercontent.com"}
	Needs    = []string{"yt-dlp"}
)

// Source is YouTube as the player knows it. Its streams are left to yt-dlp.
func Source(c Answers) source.Source {
	return source.Source{ID: library.YouTube, Name: "YouTube", Needs: Needs, Pictures: Pictures, Takes: Link, Search: c.Search,
		Open: func(ctx context.Context, address string) (library.List, []library.Place, error) {
			if id := Playlist(address); id != "" {
				return c.Open(ctx, id)
			}
			places, err := c.Search(ctx, address)
			return library.List{}, places, err
		},
		After:   func(ctx context.Context, p library.Place) ([]library.Place, error) { return c.Radio(ctx, p.Key.ID()) },
		Further: func(ctx context.Context, p library.Place) ([]library.Place, error) { return c.Further(ctx, p.Key.ID()) }}
}
