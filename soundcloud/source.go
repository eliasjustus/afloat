package soundcloud

import (
	"context"
	"errors"

	"afloat/library"
	"afloat/source"
)

// Answers is what the source is made of: a Client.
type Answers interface {
	Search(ctx context.Context, words string) ([]library.Place, error)
	Station(ctx context.Context, seed library.Key, skip func(library.Key) bool) ([]library.Place, error)
	Open(ctx context.Context, address string) (library.List, []library.Place, error)
	People(ctx context.Context, text string) ([]Person, error)
	Profile(ctx context.Context, page string) (id int64, name string, err error)
	Drawn(ctx context.Context, p library.Place) ([]float64, error)
	Songs(ctx context.Context, numbers []string) ([]library.Place, error)
	SearchLists(ctx context.Context, words string) ([]FoundList, error)
	Me(ctx context.Context, access string) (id int64, name string, err error)
	ClientID(ctx context.Context) (string, error)
	Library(ctx context.Context, profile int64, signed bool, first func(library.Part, []library.Place), step func(what string, at, of int)) (parts []library.Part, places []library.Place, err error)
	Stream(ctx context.Context, page, access string, containsToken func(string) bool) (Stream, error)
}

// Pictures are the sites that its covers are on.
var Pictures = []string{"sndcdn.com"}

// Source is SoundCloud as the player knows it.
func Source(c Answers) source.Source {
	return source.Source{ID: library.SoundCloud, Name: "SoundCloud", Pictures: Pictures, Takes: Link, Search: c.Search, Open: c.Open,
		After: func(ctx context.Context, p library.Place) ([]library.Place, error) { return c.Station(ctx, p.Key, nil) },
		Ask: func(ctx context.Context, p library.Place) ([]library.Place, error) {
			_, places, err := c.Open(ctx, p.Address)
			if errors.Is(err, ErrNotFound) && shareSecret(p.Address) == "" { // the artist's name is in it, and can change
				places, err = c.Songs(ctx, []string{p.Key.ID()})
			}
			if err != nil {
				return nil, err
			}
			for _, o := range places {
				if o.Key == p.Key {
					return []library.Place{o}, nil
				}
			}
			return nil, ErrNotFound
		},
		Stream: func(ctx context.Context, w source.Want) (source.Stream, error) {
			s, err := c.Stream(ctx, w.Address, "", nil) // as a guest
			return source.Stream{URL: s.URL, HLS: s.HLS, Length: s.Length, Excerpt: s.Excerpt}, err
		},
		Drawn: c.Drawn, Songs: c.Songs, Lists: c.SearchLists, Artist: Artist, ArtistList: ArtistList,
		Account: &source.Account{Page: ProfilePage, People: c.People, Profile: c.Profile, Library: c.Library}}
}
