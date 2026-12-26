// Package recording tells whether two copies of a song are the same
// recording, from the waveform one source draws of its copy and the sound of
// the other. Names can't always tell: the same song is uploaded under many.
//
// It hears how loud a song is from moment to moment and no more. The
// instrumental of a song agrees as well as a copy of it does, so what calls
// itself another version has to be ruled out before, by its name.
package recording

import (
	"math"
	"slices"
	"time"
)

// Rate is how many peaks a second Same takes of the sound.
const Rate = 100

const (
	// Tried on 120 songs and their own pictures, and on 22 copies: 117 and 20
	// are known. Of 553 other songs none agrees by more than .31. The best
	// place has to stand out from any half a second beside it, or two songs
	// of one tempo would do.
	enough = .48
	stands = .16
	// And every stretch has to agree where there is something to hear, nearly
	// as well as the others do, so that no song with another end or middle
	// passes. Of 274 with 30 s put in from elsewhere 2 still did, over an end
	// that was all but silent before.
	stretch = 20 // seconds
	slide   = 5  // seconds
	agrees  = .25
	below   = .45 // the middle one
	quiet   = .5  // of the usual changes in loudness: nothing to compare
	silent  = .1  // of them: where only one is, the other has something else

	around = 20 * Rate                   // peaks: how far one copy may begin before or after the other
	step   = 3                           // peaks, between two tries
	least  = .7                          // of the drawing has to lie over the sound
	longer = 20                          // columns to each side whose mean is taken away: what's left is rhythm, not loudness
	most   = 15 * time.Minute            // longer ones are mixes, and much to read
	apart  = around * time.Second / Rate // how far the lengths may differ
)

// Comparable says that two copies of these lengths can be told apart by Same.
func Comparable(a, b time.Duration) bool {
	return a >= 30*time.Second && a <= most && b > 0 && (a-b).Abs() <= apart
}

// Same compares the columns drawn of a whole song of that length with the
// peaks of the other copy's whole sound.
func Same(drawn []float64, length time.Duration, peaks []float32) bool {
	best, beside, off := agreement(drawn, length, peaks)
	return best >= enough && best-beside >= stands && throughout(drawn, length, peaks, off)
}

// laid gives the columns that lie over the sound when it begins off peaks
// before them, and the sound in columns of the same kind.
func laid(columns []float64, length time.Duration, peaks []float32, off int) (drawn, heard []float64) {
	n := len(columns)
	wide := length.Seconds() * Rate / float64(n) // peaks to a column
	at := func(i int) int { return int(math.Round(float64(i)*wide)) + off }
	first, last := 0, n
	for first < n && at(first) < 0 {
		first++
	}
	for last > first && at(last) > len(peaks) {
		last--
	}
	if float64(last-first) < least*float64(n) {
		return nil, nil
	}
	heard = make([]float64, 0, last-first)
	for i := first; i < last; i++ {
		from := min(at(i), len(peaks)-1)
		heard = append(heard, float64(slices.Max(peaks[from:max(from+1, at(i+1))])))
	}
	return columns[first:last], flat(heard)
}

// throughout says that the two agree in every stretch of the song.
func throughout(drawn []float64, length time.Duration, peaks []float32, off int) bool {
	want, heard := laid(flat(drawn), length, peaks, off)
	second := float64(len(drawn)) / length.Seconds()
	size := min(len(want), max(20, int(stretch*second)))
	usual, usual2 := changes(want), changes(heard)
	var all []float64
	for i, last := 0, len(want)-size; i <= last; i++ {
		a, b := want[i:i+size], heard[i:i+size]
		some, some2 := changes(a)/usual, changes(b)/usual2
		if max(some, some2) >= quiet {
			if min(some, some2) < silent {
				return false
			}
			all = append(all, correlation(a, b))
		}
		if i < last {
			i = min(last, i+max(1, int(slide*second))) - 1
		}
	}
	slices.Sort(all)
	return len(all) > 0 && all[0] >= max(agrees, all[len(all)/2]-below)
}

// changes is how much the values differ among each other.
func changes(v []float64) float64 {
	mean, sum := 0.0, 0.0
	for _, x := range v {
		mean += x / float64(len(v))
	}
	for _, x := range v {
		sum += (x - mean) * (x - mean)
	}
	return math.Sqrt(sum / float64(len(v)))
}

// agreement is the best correlation of the two over the places where they may
// lie on each other, the best one more than half a second beside it, and where
// the best is.
func agreement(drawn []float64, length time.Duration, peaks []float32) (best, beside float64, off int) {
	if len(drawn) < 200 || length <= 0 || len(peaks) == 0 {
		return 0, 0, 0
	}
	want := flat(drawn)
	tries, top := make([]float64, 0, 2*around/step+1), 0
	for off := -around; off <= around; off += step {
		tries = append(tries, correlation(laid(want, length, peaks, off)))
		if tries[len(tries)-1] > tries[top] {
			top = len(tries) - 1
		}
	}
	for i, c := range tries {
		if max(i-top, top-i)*step > Rate/2 {
			beside = max(beside, c)
		}
	}
	return tries[top], beside, top*step - around
}

// flat is v without what changes slowly in it.
func flat(v []float64) []float64 {
	at := func(i int) float64 { return v[max(0, min(len(v)-1, i))] }
	sum := 0.0
	for i := -longer; i <= longer; i++ {
		sum += at(i)
	}
	out := make([]float64, len(v))
	for i := range v {
		out[i] = v[i] - sum/(2*longer+1)
		sum += at(i+longer+1) - at(i-longer)
	}
	return out
}

func correlation(a, b []float64) float64 {
	var ma, mb, ab, aa, bb float64
	for i := range a {
		ma, mb = ma+a[i]/float64(len(a)), mb+b[i]/float64(len(a))
	}
	for i := range a {
		x, y := a[i]-ma, b[i]-mb
		ab, aa, bb = ab+x*y, aa+x*x, bb+y*y
	}
	if aa <= 0 || bb <= 0 {
		return 0
	}
	return ab / math.Sqrt(aa*bb)
}
