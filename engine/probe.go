package engine

import (
	"context"
	"errors"
	"io"
	"strings"
	"time"
)

func (b *backend) probeStream(ctx context.Context, page string, at time.Duration) error {
	ctx, cancel := context.WithTimeout(b.with(ctx), 8*time.Second)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return err
	}
	src, err := b.resolve(ctx, page)
	if err != nil {
		return err
	}
	address, off := src.address, int64(0)
	if src.hls {
		// Check the piece at the saved position, not just the playlist.
		i := 0
		for i+1 < len(src.pieces) && src.pieces[i+1].start <= at {
			i++
		}
		p := &src.pieces[i]
		address, off = p.address, p.off
	}
	resp, err := b.get(ctx, src, address, off, off)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	// A gateway's error page or an empty 200 isn't a working media host.
	kind := strings.ToLower(resp.Header.Get("Content-Type"))
	if strings.HasPrefix(kind, "text/") || strings.Contains(kind, "json") || strings.Contains(kind, "xml") {
		return errors.New("stream: expected media")
	}
	var sample [1]byte
	if _, err := io.ReadFull(resp.Body, sample[:]); err != nil {
		return netError(ctx, err)
	}
	return ctx.Err()
}
