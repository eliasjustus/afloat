package mpris

import "time"

// Kind of a Command.
type Kind int

const (
	PlayPause Kind = iota
	Play
	Pause
	Stop
	Next
	Previous
	Seek        // by Offset
	SetPosition // to Position
)

// Command is a method call from the bus.
type Command struct {
	Kind     Kind
	Offset   time.Duration // Seek
	Position time.Duration // SetPosition
	Track    uint64        // SetPosition: the track it is meant for (State.Track)
}

// Status values of PlaybackStatus.
const (
	Playing = "Playing"
	Paused  = "Paused"
	Stopped = "Stopped"
)

// State is what the bus shows.
type State struct {
	Status   string
	Track    uint64 // changes whenever the current track does; 0 for none
	Title    string
	Artist   string
	Length   time.Duration
	ArtPath  string // a local file; "" for none
	Position time.Duration
}
