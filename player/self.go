package player

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"afloat/internal/version"
)

// toldSelf is what a window says of Afloat itself.
type toldSelf struct {
	Version string `json:"version"`         // a short one
	Line    string `json:"line"`            // the same, with what is known of newer ones
	Keeps   string `json:"keeps,omitempty"` // itself and added sources up to date: on or off; "" where it can't
	From    string `json:"from,omitempty"`  // whom it asks for itself
	Ready   string `json:"ready,omitempty"` // the version that comes with the next start
	Goes    bool   `json:"goes,omitempty"`  // the starter beside it can take it off this computer
	Also    string `json:"also,omitempty"`  // who else is asked, for sources that were added; a space between two
}

func (c *Control) toldSelf() toldSelf {
	t := toldSelf{Version: version.Number, Line: version.String(), Goes: c.Goes}
	var also []string
	u := version.Updates{}
	if c.Newer != nil {
		if u = c.Newer.State(); u.Can {
			t.Keeps, t.From = word(u.On), u.From
		}
	}
	for _, a := range c.shelf.all() {
		if o, ok := c.from.Source(a.ID); ok && o.Asks() && a.From != "" && a.From != t.From && !slices.Contains(also, a.From) {
			also = append(also, a.From)
		}
	}
	if len(also) != 0 {
		t.Keeps, t.Also = word(!c.set.LeaveSelf), strings.Join(also, " ")
	}
	switch {
	case !u.Can:
	case u.Ready:
		t.Ready = u.Seen
	case u.Back:
		t.Line += ", you went back from " + u.Seen
	case u.Left:
		t.Line += ", as " + u.Seen + " doesn't start here"
	case u.Seen != "":
		t.Line += ", " + u.Seen + " couldn't be fetched yet"
	case !u.Heard.IsZero():
		t.Line += ", the newest on " + u.Heard.Local().Format("2 Jan 2006")
	}
	return t
}

// updates says which Afloat this is and what is known of newer ones, or
// whether it may ask for them.
func (c *Control) updates(_ context.Context, _, what string) (string, error) {
	return c.on(func() (string, error) {
		t := c.toldSelf()
		if t.Keeps == "" && what != "" && c.AddOns == nil {
			return "", problem("This Afloat doesn't update itself. " + kept(t))
		}
		what = strings.ToLower(what)
		switch what {
		case "":
		case "on", "off":
			c.keepUpToDate(what == "on")
			if t = c.toldSelf(); t.Keeps == "" { // for those that are still to come
				if what == "on" {
					return "Sources that you add are kept up to date from now on.", nil
				}
				return "Sources that you add aren't kept up to date.", nil
			}
		default:
			return "", problem("On or off?")
		}
		return "Afloat " + t.Line + ".\n" + kept(t), nil
	})
}

func kept(t toldSelf) string {
	switch {
	case t.Ready != "":
		return fmt.Sprintf("Afloat %s is ready and comes with the next start.", t.Ready)
	case t.Keeps == "on" && t.From == "":
		return "For its sources it asks " + strings.ReplaceAll(t.Also, " ", " and ") + " every day for newer versions."
	case t.Keeps == "on":
		return "It asks " + strings.ReplaceAll(strings.TrimSpace(t.From+" "+t.Also), " ", " and ") + " every day for newer versions."
	case t.Keeps == "off":
		return "It doesn't look for newer versions."
	}
	return "A newer one comes the way this one came."
}

// keepUpToDate is called on the loop.
func (c *Control) keepUpToDate(on bool) {
	c.set.LeaveSelf = !on
	c.keep()
	if c.Newer != nil {
		c.Newer.Let(on)
	}
	if c.AddOns != nil {
		c.AddOns.Renew(on)
	}
}

// LeaveSelf is for a start whose settings couldn't be read: the listener may
// have turned it off. It is called before the loop runs.
func (c *Control) LeaveSelf() {
	c.keepUpToDate(false)
	c.store()
}
