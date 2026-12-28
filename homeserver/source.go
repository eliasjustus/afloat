package homeserver

import (
	"context"

	"afloat/library"
	"afloat/source"
)

// Source is the home server as the player knows it, whether or not one is
// connected. Its songs are lent by r.
func Source(c *Client, r *Relay) source.Source {
	return source.Source{ID: ID, Name: "Home server", Ready: c.Connected, Late: true,
		Takes:  func(text string) bool { _, _, err := c.own(keyAt(text)); return err == nil },
		Search: c.Search, After: c.After, Ask: c.Ask,
		Stream: func(_ context.Context, w source.Want) (source.Stream, error) {
			address := w.Address
			if _, _, err := c.own(keyAt(address)); err != nil {
				return source.Stream{}, err
			}
			return source.Stream{Lend: func(ctx context.Context) (string, func() error, error) { return r.Lend(ctx, address) }}, nil
		}}
}

// keyAt is the song at an address made here.
func keyAt(address string) library.Key {
	if n, _, id, ok := takes(address); ok {
		return key(n, id)
	}
	return ""
}
