package player

import (
	"afloat/library"
)

// What has to go when a sign-in, a profile, a source or a server does: out of
// the library, off the disk, and out of the copies for older versions.

const errUnsaved = problem("You aren't signed out: nothing can be saved right now, so your private likes would come back. The disk may be full or read-only. Try again once there is room.")

// saved waits until what the listener is told to be gone is off the disk: what
// only the sign-in at from showed, also where an older version would find it.
func (c *Control) saved(from library.Source, stays bool) (err error) {
	if c.Saved != nil {
		// The turn that changed it may not be over.
		if _, err = c.on(func() (string, error) { c.store(); return "", nil }); err == nil {
			err = c.Saved()
		}
	}
	if err == nil {
		err = c.copies(func(l *library.Library) { l.SignedOut(from, stays) })
	}
	if err != nil {
		c.log.Error("signing out couldn't be saved", "err", err)
		return errUnsaved
	}
	return nil
}

// leaves has what an account showed go. The way back to a list goes with it.
func (c *Control) leaves(change func(*library.Library)) {
	was := len(c.Library.Parts())
	if c.Hide(change); len(c.Library.Parts()) < was {
		c.Forget()
	}
}

// theirs has nothing stay of that source's account but that one's.
func (c *Control) theirs(id int64) func(*library.Library) {
	return func(l *library.Library) {
		l.Leave(c.from.account().ID, func(p library.Part) bool { return p.Account != id })
	}
}

// inCopies is copies for what goes on all the same: it gives what the listener
// is told then.
func (c *Control) inCopies(change func(*library.Library)) string {
	if c.copies(change) != nil {
		return " What was here before can't be taken out of the copy for an older Afloat just now."
	}
	return ""
}

// copies has the copies for older versions changed as the library was.
func (c *Control) copies(change func(*library.Library)) error {
	if c.Copies == nil {
		return nil
	}
	err := c.Copies(change)
	if err != nil {
		c.log.Error("the copies for older versions couldn't be changed", "err", err)
	}
	return err
}
