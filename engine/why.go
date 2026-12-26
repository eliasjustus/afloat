package engine

import "errors"

// Why is why a song's sound didn't come, as far as it matters to what is done
// then.
type Why int

const (
	Unclear Why = iota // nothing more is known
	Passing            // no network, trouble at the server, or an address that ran out
	Limited            // the server asks for quiet
	Refused            // not given to us, which says nothing about whether it is there
	Gone               // it isn't at its page
	Locked             // it is offered only encrypted
)

// Fail is an error for that reason. The text names no address and no secret.
func Fail(why Why, text string) error { return &failed{why, text} }

type failed struct {
	why  Why
	text string
}

func (f *failed) Error() string { return f.text }
func (f *failed) reason() Why   { return f.why }

// WhyOf is the reason of the first of the engine's errors in err's tree. What a
// Commands.Lookup itself gave has none here.
func WhyOf(err error) Why {
	var r interface{ reason() Why }
	if errors.As(err, &r) {
		return r.reason()
	}
	return Unclear
}
