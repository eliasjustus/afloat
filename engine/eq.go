package engine

import "strings"

// Preset is a named 10-band EQ curve (70 Hz, 180 Hz, 320 Hz, 600 Hz, 1 kHz,
// 3 kHz, 6 kHz, 12 kHz, 14 kHz, 16 kHz), in dB.
type Preset struct {
	Name  string
	Bands [10]float64
}

// presets are cliamp v2.3.0's built-in presets, in its order, copied from
// ui/model/eq_presets.go at commit d0501a3709200efdd7b130596187665459897591
// (MIT; cliamp's notice in NOTICE covers them). cliamp keeps them in its ui package,
// which Afloat must not import, and unexported, so they are copied here:
// this list is the one place Afloat names them.
var presets = []Preset{
	{"Flat", [10]float64{0, 0, 0, 0, 0, 0, 0, 0, 0, 0}},
	{"Rock", [10]float64{5, 4, 2, -1, -2, 2, 4, 5, 5, 5}},
	{"Pop", [10]float64{-1, 2, 4, 5, 4, 1, -1, -1, 1, 2}},
	{"Jazz", [10]float64{3, 4, 2, 1, -1, -1, 1, 2, 3, 4}},
	{"Classical", [10]float64{3, 2, 1, 0, -1, -1, 0, 2, 3, 4}},
	{"Bass Boost", [10]float64{8, 6, 4, 2, 0, 0, 0, 0, 0, 0}},
	{"Treble Boost", [10]float64{0, 0, 0, 0, 0, 1, 3, 5, 6, 7}},
	{"Vocal", [10]float64{-2, -1, 1, 4, 5, 4, 2, 0, -1, -2}},
	{"Electronic", [10]float64{6, 4, 1, -1, -2, 1, 3, 4, 5, 6}},
	{"Acoustic", [10]float64{3, 3, 2, 0, 1, 2, 3, 3, 2, 1}},
	{"Hip-Hop", [10]float64{7, 5, 3, 1, -1, -1, 1, 3, 3, 3}},
	{"R&B", [10]float64{4, 6, 3, 1, -1, 1, 2, 2, 1, 0}},
	{"Loudness", [10]float64{6, 4, 1, 0, -2, -1, 1, 4, 5, 5}},
	{"Late Night", [10]float64{5, 3, 1, 0, -2, -1, 0, 2, 3, 3}},
	{"Podcast", [10]float64{-3, -1, 2, 4, 4, 3, 1, -1, -2, -3}},
	{"Small Speakers", [10]float64{7, 5, 4, 2, 1, 0, -1, 0, 1, 2}},
}

// Presets returns the engine's EQ presets in order.
func Presets() []Preset { return append([]Preset(nil), presets...) }

// PresetByName finds a preset by name, ignoring case.
func PresetByName(name string) (Preset, bool) {
	for _, p := range presets {
		if strings.EqualFold(p.Name, name) {
			return p, true
		}
	}
	return Preset{}, false
}

// SetEQ applies the preset named name, ignoring case, and reports whether
// it exists. The engine keeps each band in an atomic, so this never waits.
func (p *Player) SetEQ(name string) bool {
	pr, ok := PresetByName(name)
	if !ok {
		return false
	}
	for i, db := range pr.Bands {
		p.b.SetEQBand(i, db)
	}
	return true
}
