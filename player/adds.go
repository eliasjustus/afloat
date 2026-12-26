package player

import (
	"context"
	"errors"
	"net/url"
	"path/filepath"
	"slices"
	"strings"

	"afloat/internal/paths"
	"afloat/library"
)

// What a window shows of sources that come and go, and has done with them. What
// was begun there belongs to no window: it goes on when that is closed.

// toldAddOn is what there is to know of a source that isn't Afloat's own.
type toldAddOn struct {
	Can     bool   `json:"can,omitempty"`     // one press adds it, also anew where it is damaged
	Here    bool   `json:"here,omitempty"`    // it was added, and can be taken off
	Damaged bool   `json:"damaged,omitempty"` // its program isn't whole any more
	Later   bool   `json:"later,omitempty"`   // it is used from Afloat's next start on
	Busy    string `json:"busy,omitempty"`    // adding or removing
	Note    string `json:"note,omitempty"`    // why the last try was in vain
	From    string `json:"from,omitempty"`    // the site that it is fetched from
}

// toldMore is what there is to know of adding any other one.
type toldMore struct {
	Can  bool   `json:"can,omitempty"` // it can be done here
	Busy bool   `json:"busy,omitempty"`
	Asks string `json:"asks,omitempty"` // the name of somebody else's, which waits for a yes
	Note string `json:"note,omitempty"` // why the last try was in vain
}

const (
	comes = "adding"
	goes  = "removing"
)

// shelf has the sources that come and go.
type shelf struct {
	*Control
	known bool // added was read
	added []Added
	doing map[library.Source]toldAddOn // what is done with them now, or came of it
	more  toldMore                     // adding any other one
	asked string                       // where the one is that is asked about
}

// all is what was added, as it was when that last changed: nothing on the
// loop waits for a disk.
func (s *shelf) all() []Added {
	if s.AddOns != nil && !s.known {
		s.known, s.added = true, s.AddOns.Added()
	}
	return s.added
}

// lookAgain has all read the disk again.
func (s *shelf) lookAgain() { s.known = false }

// again is said, off the loop, when one came or went or may have.
func (s *shelf) again() {
	if s.AddOns == nil {
		return
	}
	now := s.AddOns.Added()
	s.on(func() (string, error) { s.known, s.added = true, now; return "", nil })
}

// tell adds what is known of the sources that come and go, and has those
// among them that have no place yet.
func (s *shelf) tell(all []toldSource) []toldSource {
	if s.AddOns == nil {
		return all
	}
	here := map[library.Source]Added{}
	for _, a := range s.all() {
		here[a.ID] = a
	}
	told := func(id library.Source) toldAddOn {
		t := s.doing[id]
		if from, known := s.AddOns.From(id); known {
			at, _ := url.Parse(from)
			t.Can, t.From = true, at.Hostname()
		}
		a, ok := here[id]
		t.Here, t.Damaged, t.Later = ok, ok && a.Version == "" && a.Next == "", ok && a.Version == "" && a.Next != ""
		return t
	}
	all = slices.DeleteFunc(all, func(t toldSource) bool { // somebody else's that was taken off since the start
		return t.Missing && !told(t.ID).Can
	})
	for i, t := range all {
		if t.ID == library.File || t.ID == library.Server {
			continue
		}
		all[i].AddOn = told(t.ID)
		all[i].Asked = t.Asked && !all[i].AddOn.Damaged
		delete(here, t.ID)
	}
	for _, a := range s.all() { // somebody else's has no place before Afloat's next start
		if _, ok := here[a.ID]; ok {
			t := toldSource{ID: a.ID, Name: a.Name, AddOn: told(a.ID)}
			t.AddOn.Later = !t.AddOn.Damaged
			all = append(all, t)
		}
	}
	return all
}

// note notes what is done with one of them now, or what came of it.
func (s *shelf) note(id library.Source, busy, note string) {
	if s.doing == nil {
		s.doing = map[library.Source]toldAddOn{}
	}
	s.doing[id] = toldAddOn{Busy: busy, Note: note}
}

// startAdding has one come that Afloat knows by name.
func (s *shelf) startAdding(id library.Source) {
	s.on(func() (string, error) {
		if s.AddOns == nil || s.doing[id].Busy != "" {
			return "", nil
		}
		from, known := s.AddOns.From(id)
		o, _ := s.from.Source(id)
		if !known || !o.Empty() && !slices.ContainsFunc(s.all(), func(a Added) bool { return a.ID == id && a.Version == "" }) {
			return "", nil
		}
		if from == "" {
			s.note(id, "", "This Afloat doesn't know where "+o.Name+" can be fetched. If you have its file, add it from that, under Another source.")
			return "", nil
		}
		s.note(id, comes, "")
		s.last.Go(func() {
			_, err := s.taken(s.AddOns.Fetch(s.ctx, id))
			s.on(func() (string, error) {
				switch s.note(id, "", ""); {
				case errors.Is(err, context.Canceled):
				case err != nil:
					s.note(id, "", o.Name+" isn't added: "+inFull(err))
				default:
					s.windows.sayAll(message{Said: o.Name + " is added"})
				}
				return "", nil
			})
		})
		return "", nil
	})
}

// startRemoving has one go. The window has asked whether that is meant.
func (s *shelf) startRemoving(id library.Source) {
	s.on(func() (string, error) {
		i := slices.IndexFunc(s.all(), func(a Added) bool { return a.ID == id })
		if i < 0 || s.doing[id].Busy != "" {
			return "", nil
		}
		name := s.all()[i].Name
		s.note(id, goes, "")
		s.last.Go(func() {
			_, err := s.remove(s.ctx, string(id))
			s.on(func() (string, error) {
				if s.note(id, "", ""); err != nil {
					s.note(id, "", err.Error())
				} else {
					s.windows.sayAll(message{Said: name + goneFromHere})
				}
				return "", nil
			})
		})
		return "", nil
	})
}

// windowAdd has any other one come, from an address or a file; none: the
// listener chooses a file.
func (s *shelf) windowAdd(ctx context.Context, from string) {
	if s.AddOns == nil {
		return
	}
	note := ""
	switch from = strings.TrimSpace(from); {
	case from == "":
		err := errors.New("nothing to choose with")
		if s.from.AddOn != nil {
			from, err = s.from.AddOn(ctx)
		}
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			s.log.Info("no file was chosen", "err", err)
			note = "The desktop shows no files to choose from. Type the file's path instead."
		} else if from == "" {
			return
		}
	case strings.HasPrefix(from, "file://"):
		if at, err := url.Parse(from); err == nil {
			from = paths.FromAddress(at.Path)
		}
	case paths.Whole(from) != from:
		from = paths.Whole(from)
	case strings.Contains(from, "://") && !strings.HasPrefix(strings.ToLower(from), "https://"):
		note = "Only from an address with https."
	case !filepath.IsAbs(from) && !strings.HasPrefix(strings.ToLower(from), "https://"):
		from = "https://" + from
	}
	s.on(func() (string, error) {
		if s.more.Busy {
			return "", nil
		}
		if s.more = (toldMore{Note: note}); note == "" {
			s.addMore(from, false)
		}
		return "", nil
	})
}

// windowAnswer is what the listener says of somebody else's.
func (s *shelf) windowAnswer(yes bool) {
	s.on(func() (string, error) {
		from := s.asked
		if s.more.Busy {
			return "", nil
		}
		asked := s.more.Asks != ""
		if s.more, s.asked = (toldMore{}), ""; asked && yes {
			s.addMore(from, true)
		}
		return "", nil
	})
}

func (s *shelf) addMore(from string, sure bool) {
	s.more = toldMore{Busy: true}
	s.last.Go(func() {
		a, err := s.takeIn(s.ctx, from, sure)
		s.on(func() (string, error) {
			s.more, s.asked = toldMore{}, ""
			switch {
			case errors.Is(err, ErrStranger):
				s.more.Asks, s.asked = a.Name, from
			case errors.Is(err, context.Canceled):
			case err != nil:
				s.more.Note = "Not added: " + inFull(err)
			case a.Next != "":
				s.note(a.ID, "", "")
				s.windows.sayAll(message{Said: a.Name + " is used once Afloat is started again"})
			default:
				s.note(a.ID, "", "")
				s.windows.sayAll(message{Said: a.Name + " is added"})
			}
			return "", nil
		})
	})
}

func (s *shelf) told() toldMore {
	t := s.more
	t.Can = s.AddOns != nil
	return t
}
