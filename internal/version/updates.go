package version

import "time"

// Updates is what there is to know of newer versions.
type Updates struct {
	Can   bool      // it can keep itself up to date
	On    bool      // and does
	From  string    // whom it asks
	Heard time.Time // when an answer came last
	Seen  string    // the newest it was told of, "" if none is newer than this
	Ready bool      // that one comes with the next start
	Left  bool      // it doesn't start here
	Back  bool      // or the listener went back from it
}
