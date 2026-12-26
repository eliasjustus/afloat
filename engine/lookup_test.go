package engine

import (
	"context"
	"time"
)

// parts are what most tests need of a lookup: the page, and an address of a
// stream, whether it is HLS and how long it is.
type parts = func(ctx context.Context, page string) (string, bool, time.Duration, error)

func lookedUp(f parts) func(context.Context, Want) (Found, error) {
	return func(ctx context.Context, w Want) (Found, error) {
		address, hls, length, err := f(ctx, w.Page)
		return Found{URL: address, HLS: hls, Length: length}, err
	}
}

func inParts(f func(context.Context, Want) (Found, error)) parts {
	return func(ctx context.Context, page string) (string, bool, time.Duration, error) {
		got, err := f(ctx, Want{Page: page})
		return got.URL, got.HLS, got.Length, err
	}
}
