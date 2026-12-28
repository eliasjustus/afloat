package library

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
)

// Format is the form that library and queue are written in; see state.
const Format = 1

// saved is the library as it is written to disk.
type saved struct {
	Version int      `json:"version"`
	Places  []Place  `json:"places"`
	Songs   [][]Key  `json:"songs,omitempty"` // places joined to one song
	Apart   [][2]Key `json:"apart,omitempty"`
	Own     Part     `json:"own"`
	Parts   []Part   `json:"parts,omitempty"`
	History []Heard  `json:"history,omitempty"`
	Private []Key    `json:"private,omitempty"`
	Gone    []gone   `json:"gone,omitempty"` // an Afloat that doesn't know these lets them go
}

// Encode returns the library for saving. Places that nothing in it or in the
// queue points at are left out.
func (l *Library) Encode(queued []Key) ([]byte, error) {
	used, apart := l.used(queued)
	s := saved{Version: Format, Apart: apart, Own: l.own, Parts: l.parts, History: l.history, Gone: l.gone()}
	for k, mark := range l.private {
		if mark == privateNotice || !used[k] {
			s.Private = append(s.Private, k)
		}
	}
	slices.Sort(s.Private)
	for k := range used {
		if p, ok := l.places[k]; ok {
			s.Places = append(s.Places, p)
		}
		if song := l.songs[k]; len(song) > 0 && song[0] == k {
			s.Songs = append(s.Songs, song)
		}
	}
	slices.SortFunc(s.Places, byKey)
	slices.SortFunc(s.Songs, func(a, b []Key) int { return slices.Compare(a, b) })
	slices.SortFunc(s.Apart, func(a, b [2]Key) int { return slices.Compare(a[:], b[:]) })
	return json.Marshal(s)
}

// Decode reads what Encode wrote. It refuses anything else as a whole: what
// is only here must not be thinned out unseen.
func Decode(raw []byte) (*Library, error) {
	var s saved
	if err := json.Unmarshal(raw, &s); err != nil {
		return nil, err
	}
	if s.Version != Format {
		return nil, fmt.Errorf("version %d, want 1", s.Version)
	}
	l := New()
	for _, p := range s.Places {
		checked, ok := p.checked()
		if !ok || l.Has(p.Key) {
			return nil, errors.New("a place that can't be used")
		}
		l.places[p.Key] = checked
		if checked.Key.Source() == SoundCloud && !checked.Public && !checked.Unsure {
			l.private[p.Key] = privatePlace
		}
		l.near[seconds(checked)] = append(l.near[seconds(checked)], p.Key)
	}
	for _, two := range s.Apart {
		if !l.Has(two[0]) || !l.Has(two[1]) || two[0] == two[1] {
			return nil, errors.New("a split of places that aren't there")
		}
		l.apart[pair(two[0], two[1])] = true
	}
	for _, song := range s.Songs {
		song = slices.Clone(song)
		slices.Sort(song)
		if len(song) < 2 || len(slices.Compact(slices.Clone(song))) != len(song) {
			return nil, errors.New("a song without its places")
		}
		for _, k := range song {
			if !l.Has(k) || l.songs[k] != nil {
				return nil, errors.New("a song whose places aren't its own")
			}
			l.songs[k] = song
		}
	}
	l.own, l.parts, l.history = s.Own, s.Parts, s.History[:min(len(s.History), HistoryLimit)]
	for _, k := range s.Private {
		l.private[k] = privateNotice
		if p, ok := l.places[k]; ok {
			p.Public, p.Unsure = false, false
			l.places[k] = p
		}
	}
	for _, g := range s.Gone {
		li := g.List
		l.steps = append(l.steps, change{was: &li, at: g.At, when: g.When})
		l.numbered(li.ID)
	}
	for _, li := range l.own.Lists {
		l.numbered(li.ID)
	}
	used, _ := l.used(nil)
	for k := range used {
		if !l.Has(k) {
			return nil, errors.New("a song that isn't there")
		}
	}
	return l, nil
}
