package source

import (
	"context"
	"errors"
	"reflect"
	"sync"
	"testing"

	"afloat/library"
)

// Every function that asks somebody is behind the switch: a new one that isn't
// fails here.
func TestOffAsksNothing(t *testing.T) {
	asked := ""
	fill := func(v reflect.Value) {
		for i := range v.NumField() {
			f, name := v.Field(i), v.Type().Field(i).Name
			if f.Kind() != reflect.Func || f.Type().NumIn() == 0 || f.Type().In(0) != reflect.TypeFor[context.Context]() {
				continue
			}
			f.Set(reflect.MakeFunc(f.Type(), func([]reflect.Value) (out []reflect.Value) {
				asked = name
				for i := range f.Type().NumOut() {
					out = append(out, reflect.Zero(f.Type().Out(i)))
				}
				return out
			}))
		}
	}
	plain := Source{Account: &Account{}}
	fill(reflect.ValueOf(&plain).Elem())
	fill(reflect.ValueOf(plain.Account).Elem())
	o := Switched(plain)
	call := func(v reflect.Value, on bool) {
		for i := range v.NumField() {
			f, name := v.Field(i), v.Type().Field(i).Name
			if f.Kind() != reflect.Func || f.IsNil() || f.Type().NumIn() == 0 || f.Type().In(0) != reflect.TypeFor[context.Context]() {
				continue
			}
			in := []reflect.Value{reflect.ValueOf(t.Context())}
			for i := 1; i < f.Type().NumIn(); i++ {
				in = append(in, reflect.Zero(f.Type().In(i)))
			}
			asked = ""
			out := f.Call(in)
			err, _ := out[len(out)-1].Interface().(error)
			if on != (asked == name) || on != (err == nil) || !on && KindOf(err) != Off {
				t.Errorf("%s, on %v: asked %q, %v", name, on, asked, err)
			}
		}
	}
	for _, on := range []bool{true, false, true} {
		o.Switch.Set(on)
		call(reflect.ValueOf(o), on)
		call(reflect.ValueOf(*o.Account), on)
	}
	if plain.Switch != nil || !plain.On() || !(Source{}).On() {
		t.Error("a source without a switch is off")
	}
}

// What is under way ends, and what it says no longer counts, also where the
// source is on again by then.
func TestOffEndsWhatIsUnderWay(t *testing.T) {
	begun := make(chan bool)
	o := Switched(Source{Search: func(ctx context.Context, _ string) ([]library.Place, error) {
		begun <- true
		<-ctx.Done()
		return []library.Place{{}}, nil
	}})
	over := make(chan error)
	go func() {
		got, err := o.Search(context.Background(), "a")
		if len(got) != 0 {
			t.Error("a late answer counts")
		}
		over <- err
	}()
	<-begun
	if !o.Switch.Set(false) || o.Switch.Set(false) || !o.Switch.Set(true) {
		t.Error("Set doesn't tell what it changed")
	}
	if err := <-over; !Has(err, Off) || o.Switch.Trouble() != nil {
		t.Errorf("%v, trouble %v", err, o.Switch.Trouble())
	}
}

func TestTroubleIsOfTheLastQuestion(t *testing.T) {
	var says error
	o := Switched(Source{Search: func(ctx context.Context, _ string) ([]library.Place, error) { return nil, says }})
	for _, says = range []error{Fail(Passing, "no network"), nil, Fail(Limited, "wait")} {
		o.Search(t.Context(), "")
		if o.Switch.Trouble() != says {
			t.Errorf("%v, want %v", o.Switch.Trouble(), says)
		}
	}
	gone, stop := context.WithCancel(t.Context())
	stop()
	says = errors.New("called off")
	o.Search(gone, "")
	if Has(o.Switch.Trouble(), Unclear) || o.Switch.Trouble() == says {
		t.Error("what was called off counts")
	}
	o.Switch.Set(false)
	if o.Switch.Trouble() != nil {
		t.Error("one that is off has trouble")
	}
}

func TestSwitchFromManySides(t *testing.T) {
	o := Switched(Source{Search: func(ctx context.Context, _ string) ([]library.Place, error) { return nil, ctx.Err() }})
	var all sync.WaitGroup
	for i := range 8 {
		all.Go(func() {
			for n := range 500 {
				if i == 0 {
					o.Switch.Set(n%2 == 0)
				}
				o.Search(t.Context(), "")
				o.Switch.On()
				o.Switch.Trouble()
			}
		})
	}
	all.Wait()
}

func TestWithin(t *testing.T) {
	o := Switched(Source{})
	on := o.Switch.Within(t.Context())
	outer, stop := context.WithCancel(t.Context())
	its := o.Switch.Within(outer)
	if stop(); its.Err() == nil || on.Err() != nil {
		t.Errorf("its own end: %v, another's %v", its.Err(), on.Err())
	}
	o.Switch.Set(false)
	<-on.Done()
	if o.Switch.Within(t.Context()).Err() == nil {
		t.Error("something may be fetched from one that is off")
	}
	o.Switch.Set(true)
	if on.Err() == nil || o.Switch.Within(t.Context()).Err() != nil || (*Switch)(nil).Within(t.Context()) != t.Context() {
		t.Error("on again")
	}
}

// A place that is empty is told as that, however often it is given a switch.
func TestSwitchedKeepsItsPlace(t *testing.T) {
	slot, at := Place(Source{ID: "another", Name: "Another", Search: func(context.Context, string) ([]library.Place, error) { return nil, nil }})
	at = Switched(at)
	if !at.On() || at.Empty() {
		t.Error("it isn't there")
	}
	if slot.Put(nil); at.On() || !at.Empty() {
		t.Error("it is there though it is gone")
	}
}
