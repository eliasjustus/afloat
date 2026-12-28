package engine

import "testing"

func TestPrintFollowsGaplessOccurrence(t *testing.T) {
	// A repeated track can have the same location on both sides of the
	// switch. Only the new occurrence may see the new track's meter.
	b := &backend{out: newOutput(nil)}
	b.playing.Store(true)
	b.playGen.Store(42)
	const page = "same-song"
	for gen := uint64(43); gen <= 44; gen++ {
		b.next = &track{page: page, token: gen}
		b.next.pos.Store(sampleRate)
		for id := uint64(1); id <= 30; id++ {
			b.next.meter.bins[id].Store(id<<32 | 0x01112233)
		}
		b.swapped(gen)
		if b.printLevels(gen, page, 0).Count != 1 {
			t.Fatalf("no heard audio after gapless switch to %d", gen)
		}
		if b.printLevels(gen-1, page, 0).Count != 0 {
			t.Fatal("previous occurrence borrowed the new song's meter")
		}
		b.cur = nil // synthetic track has no decoder to close
	}
}
