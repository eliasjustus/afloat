package engine

import "math"

// GuardedVolume is the highest gain (dB) the window uses without a
// deliberate override. Digital levels cannot predict loudness at the ear.
const GuardedVolume = -6.0

// A limiter belongs to the output chain, not a track. A single attenuation
// envelope follows both channels through a gapless switch or an EQ change.
// It can only turn samples down; it never raises a quiet recording.
type limiter struct {
	power     [2]float64
	reduction float64
}

// apply runs after EQ, including the requested gain in both measurements.
// Limit the first peak immediately. Also follow each channel's short-term
// mean square (50 ms) so a sustained loud passage is held below a brief
// transient. Ease the common gain back toward unity over about 180 ms.
// No look-ahead, extra buffered audio, or allocation on the audio thread.
func (l *limiter) apply(samples [][2]float64, db float64) {
	if math.IsNaN(db) || math.IsInf(db, 0) {
		clear(samples)
		return
	}
	gain := math.Pow(10, db/20)
	if db <= MinVolume { // the lowest place is silence, as the window's sign for it says
		gain = 0
	}
	// Peak and sustained ceilings at the guard are approximately -7 and
	// -12 dBFS. An explicit increase can raise them to -1 and -6 dBFS,
	// never beyond, including with the existing +6 dB maximum gain.
	scale := math.Pow(10, min(0, max(GuardedVolume, db))/20)
	peakLimit, rmsLimit := 0.891*scale, 0.5*scale
	const follow = 1.0 / (0.050 * sampleRate)
	const release = 1.0 - 1.0/(0.180*sampleRate)
	for i, s := range samples {
		left, right := s[0]*gain, s[1]*gain
		peak := max(math.Abs(left), math.Abs(right))
		if math.IsNaN(peak) || math.IsInf(peak*peak, 0) {
			samples[i] = [2]float64{}
			continue
		}
		l.power[0] += follow * (left*left - l.power[0])
		l.power[1] += follow * (right*right - l.power[1])
		g := 1 - l.reduction*release
		if peak > peakLimit {
			g = min(g, peakLimit/peak)
		}
		if power := max(l.power[0], l.power[1]); power > rmsLimit*rmsLimit {
			g = min(g, rmsLimit/math.Sqrt(power))
		}
		l.reduction = 1 - g
		samples[i] = [2]float64{left * g, right * g}
	}
}
