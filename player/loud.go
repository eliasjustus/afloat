package player

import (
	"fmt"
	"strconv"
	"strings"

	"afloat/engine"
)

// loudness is how loud and how it sounds.
type loudness struct {
	*Control
	level  Level
	louder bool // the listener has allowed more than what is safe for ears, till it is turned down again
	over   int  // how much more it is now
}

// Level is the part of the engine that sets how loud it is (engine.Player).
type Level interface {
	SetVolume(db float64)
	SetEven(bool)
	SetEQ(name string) bool // false: there is none of that name
}

// decibels turns 0 to 100 into silence to the loudest that is safe for ears.
func decibels(volume int) float64 {
	return engine.MinVolume + float64(volume)/100*(engine.GuardedVolume-engine.MinVolume)
}

// mostOver is how far beyond 100 it goes for whoever allows it.
const mostOver = 27

// begin has it sound as the settings say.
func (l *loudness) begin(c *Control, level Level) {
	l.Control, l.level = c, level
	l.set.Volume = min(100, max(0, l.set.Volume))
	level.SetVolume(decibels(l.set.Volume))
	level.SetEven(l.set.Even)
	if p, ok := engine.PresetByName(l.set.Sound); !ok || !level.SetEQ(p.Name) {
		l.set.Sound = "Flat"
		level.SetEQ("Flat")
	}
}

// now is how loud it is, over 100 where the listener has allowed that.
func (l *loudness) now() (volume int, louder bool) { return l.set.Volume + l.over, l.louder }

// allow is for more than what is safe for ears.
func (l *loudness) allow() { l.louder = l.louder || l.set.Volume == 100 }

// setVolume sets how loud it is. More than 100 is never saved, and has to be
// allowed anew once it was turned down.
func (l *loudness) setVolume(n int) {
	l.set.Volume = min(100, max(0, n))
	l.over = 0
	if n > 100 && l.louder {
		l.over = min(mostOver, n-100)
	} else if n < 100 {
		l.louder = false
	}
	l.level.SetVolume(decibels(l.set.Volume + l.over))
	l.keep()
}

func (l *loudness) volume(what string) (string, error) {
	if what != "" {
		n, err := strconv.Atoi(what)
		if err != nil {
			return "", problem("0 to 100, +5 or -5?")
		}
		if what[0] == '+' || what[0] == '-' {
			n = l.set.Volume + l.over + min(100, max(-100, n))
		}
		if l.setVolume(n); n > 100 && !l.louder {
			return "Volume 100. More can hurt your ears, and has to be allowed in the window.", nil
		}
	}
	return fmt.Sprintf("Volume %d.", l.set.Volume+l.over), nil
}

func (l *loudness) setEven(on bool) {
	l.set.Even = on
	l.level.SetEven(on)
	l.keep()
}

func (l *loudness) even(what string) (string, error) {
	on, err := on2(what, l.set.Even)
	if err != nil {
		return "", err
	}
	l.setEven(on)
	return "Even loudness is " + word(on) + ".", nil
}

// sound picks one of the engine's ways to sound.
func (l *loudness) sound(what string) (string, error) {
	if what == "" {
		rows := []string{"Sound"}
		for _, p := range engine.Presets() {
			mark := "  "
			if p.Name == l.set.Sound {
				mark = "▸ "
			}
			rows = append(rows, mark+p.Name)
		}
		return strings.Join(rows, "\n"), nil
	}
	p, ok := engine.PresetByName(what)
	if !ok || !l.level.SetEQ(p.Name) {
		return "", problem("There is no sound of that name.")
	}
	l.set.Sound = p.Name
	l.keep()
	return "Sound: " + p.Name + ".", nil
}
