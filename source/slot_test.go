package source

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"afloat/library"
)

var words = []string{"search", "open", "after", "further", "ask", "stream", "again", "played", "drawn", "songs", "lists", "library"}

func fillQuestions(asked *string, target any) {
	v := reflect.ValueOf(target).Elem()
	for i := range v.NumField() {
		f, name := v.Field(i), v.Type().Field(i).Name
		if f.Kind() != reflect.Func || f.Type().NumIn() == 0 || f.Type().In(0) != reflect.TypeFor[context.Context]() {
			continue
		}
		f.Set(reflect.MakeFunc(f.Type(), func([]reflect.Value) (out []reflect.Value) {
			*asked = name
			for i := range f.Type().NumOut() {
				out = append(out, reflect.Zero(f.Type().Out(i)))
			}
			return out
		}))
	}
}
func callQuestions(t *testing.T, asked *string, there bool, targets ...any) int {
	t.Helper()
	n := 0
	for _, target := range targets {
		v := reflect.ValueOf(target)
		for i := range v.NumField() {
			f, name := v.Field(i), v.Type().Field(i).Name
			if f.Kind() != reflect.Func || f.IsNil() || f.Type().NumIn() == 0 || f.Type().In(0) != reflect.TypeFor[context.Context]() {
				continue
			}
			in := []reflect.Value{reflect.ValueOf(t.Context())}
			for i := 1; i < f.Type().NumIn(); i++ {
				in = append(in, reflect.Zero(f.Type().In(i)))
			}
			*asked = ""
			out := f.Call(in)
			err, _ := out[len(out)-1].Interface().(error)
			n++
			if there && (*asked != name || err != nil) || !there && (*asked != "" || KindOf(err) != Off) {
				t.Errorf("%s, there %v: asked %q, %v", name, there, *asked, err)
			}
		}
	}
	return n
}

// full is a source that can do all that a place is asked for. It notes what.
func full(asked *string) Source {
	o := Source{ID: library.SoundCloud, Account: &Account{SignIn: &SigningIn{State: func() Signed { return Signed{ID: 7} }, Settle: func() {}}}}
	fillQuestions(asked, &o)
	fillQuestions(asked, o.Account)
	fillQuestions(asked, o.Account.SignIn)
	return o
}

func emptySlot() (*Slot, Source) {
	s := &Slot{}
	return s, s.Source(Source{ID: library.SoundCloud, Name: "Known", Pictures: []string{"pictures.example"}, Account: &Account{SignIn: &SigningIn{}}}, words...)
}

// Each question goes to whoever is there now. Where nobody is, that is said,
// and nothing breaks.
func TestSlotIsWhoeverIsThere(t *testing.T) {
	slot, o := emptySlot()
	asked := ""
	every := func(there bool) {
		t.Helper()
		n := callQuestions(t, &asked, there, o, *o.Account, *o.Account.SignIn)
		if n != 17 { // eleven of the source, three of its accounts, three of the sign-in
			t.Error("asked for", n)
		}
		if o.On() != there || o.Empty() == there || o.Asks() != there || o.Off() || (o.Account.SignIn.State().ID == 7) != there {
			t.Errorf("there %v: on %v, empty %v, asks %v, off %v", there, o.On(), o.Empty(), o.Asks(), o.Off())
		}
		o.Account.SignIn.Settle()
	}
	every(false)
	if _, err := o.Search(t.Context(), "a"); !errors.Is(err, ErrEmpty) || o.Away() != "Known isn't added to Afloat." {
		t.Error(err, o.Away())
	}
	is := full(&asked)
	slot.Put(&is)
	every(true)
	slot.Put(nil)
	every(false)
	o.Switch.Set(false) // the listener's choice outlives who is there
	slot.Put(&is)
	if o.On() || o.Empty() || o.Away() != "Known is turned off." {
		t.Error("on again by itself")
	}
	o.Switch.Set(true)
	every(true)
	less := Source{ID: library.SoundCloud} // can do less than was thought
	slot.Put(&less)
	if _, err := o.Search(t.Context(), "a"); KindOf(err) != Unclear {
		t.Error(err)
	}
	if _, _, err := o.Account.Profile(t.Context(), ""); KindOf(err) != Unclear {
		t.Error(err)
	}
	if _, _, err := o.Account.SignIn.Who(t.Context(), nil); KindOf(err) != Unclear {
		t.Error(err)
	}
}

// Whoever is asked just then is left at once.
func TestSlotEndsWhatIsUnderWay(t *testing.T) {
	slot, o := emptySlot()
	begun := make(chan bool)
	is := Source{ID: library.SoundCloud, Search: func(ctx context.Context, _ string) ([]library.Place, error) {
		close(begun)
		<-ctx.Done()
		return nil, ctx.Err()
	}}
	slot.Put(&is)
	over := make(chan error)
	go func() { _, err := o.Search(t.Context(), "a"); over <- err }()
	<-begun
	slot.Put(nil)
	if err := <-over; err == nil {
		t.Fatal("no error")
	}
	if !errors.Is(o.Switch.Within(t.Context()).Err(), context.Canceled) {
		t.Error("what belongs to nobody goes on")
	}
}

// One that doesn't run is what it said it is, and is started when it is asked.
func TestProgramAsItWas(t *testing.T) {
	before, _, _ := served(t)
	said := before.Said()
	before.Close()
	p := &Program{Wait: before.Wait, Grace: before.Grace, Known: before.Known, Command: before.Command}
	defer p.Close()
	s, err := p.As(said)
	if err != nil || s.Name != "Known" || s.Search == nil {
		t.Fatal(s, err)
	}
	if p.mu.Lock(); p.last != nil {
		t.Error("it was started")
	}
	p.mu.Unlock()
	if _, err := s.Search(t.Context(), "songs 3"); err != nil {
		t.Fatal(err)
	}
	var h hello
	json.Unmarshal(said, &h)
	h.ID = "soundcloud"
	other, _ := json.Marshal(h)
	for _, no := range []string{"", "null", "{}", "[", string(other)} {
		if _, err := (&Program{Known: p.Known}).As([]byte(no)); err == nil {
			t.Errorf("%q was taken", no)
		}
	}
}
