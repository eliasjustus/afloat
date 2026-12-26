// Package mpris shows what plays where Windows shows it, by the volume and on
// the lock screen, and has the media keys drive Afloat.
package mpris

import (
	"errors"
	"fmt"
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"afloat/internal/com"
)

var (
	isInterop  = com.GUID("{DDB0472D-C911-4A1F-86D9-DC3D71A95F5A}")
	isControls = com.GUID("{99FA3FF4-1742-42A6-902E-087D41F965EC}")
	isTimed    = com.GUID("{EA98D2F6-7F3C-4AF2-A586-72889808EFB1}")
	isTimeline = com.GUID("{5125316A-C3A2-475B-8507-93534DC88F15}")
	isAny      = com.GUID("{00000000-0000-0000-C000-000000000046}")
	isAgile    = com.GUID("{94EA2B94-E9CC-49E0-C0FF-EE64CA8F5B90}") // it may be called from every thread
	onButton   = com.GUID("{0557E996-7B23-5BAE-AA81-EA0D671143A4}")
	onPlace    = com.GUID("{44E34F15-BDC0-50A7-ACE4-39E91FB753F1}")

	user32   = windows.NewLazySystemDLL("user32.dll")
	register = user32.NewProc("RegisterClassExW")
	create   = user32.NewProc("CreateWindowExW")
	destroy  = user32.NewProc("DestroyWindow")
	usual    = user32.NewProc("DefWindowProcW")
	message  = user32.NewProc("GetMessageW")
	dispatch = user32.NewProc("DispatchMessageW")
	post     = user32.NewProc("PostThreadMessageW")
)

// There says that Windows can show it.
func There() bool { return true }

// Service is what Windows shows of Afloat.
type Service struct {
	controls, timed, shown, music *com.Object
	thread                        uint32
	track                         atomic.Uint64 // that is shown
	over                          chan struct{}

	mu     sync.Mutex
	last   State
	told   time.Time // of the place in the song
	closed bool
}

// handler is an object that Windows calls.
type handler struct {
	calls *[4]uintptr
	is    *windows.GUID
	do    func(args *com.Object)
}

var (
	handlers sync.Map // *handler: Windows holds them, so they have to stay
	calls    = [4]uintptr{
		syscall.NewCallback(func(h *handler, what *windows.GUID, it **handler) uintptr {
			if *what != *isAny && *what != *isAgile && *what != *h.is {
				*it = nil
				const none = 0x80004002
				return none
			}
			*it = h
			return 0
		}),
		syscall.NewCallback(func(*handler) uintptr { return 2 }), // it is never let go
		syscall.NewCallback(func(*handler) uintptr { return 1 }),
		syscall.NewCallback(func(h *handler, _, args *com.Object) uintptr { h.do(args); return 0 }),
	}
)

func handle(is *windows.GUID, do func(args *com.Object)) uintptr {
	h := &handler{&calls, is, do}
	handlers.Store(h, true)
	return uintptr(unsafe.Pointer(h))
}

type windowClass struct {
	size, style           uint32
	proc                  uintptr
	classMore, windowMore int32
	instance, icon        uintptr
	cursor, brush, menu   uintptr
	name                  *uint16
	small                 uintptr
}

type windowMessage struct {
	window        uintptr
	what          uint32
	a, b          uintptr
	at            uint32
	x, y, private int32
}

var class = sync.OnceValue(func() *uint16 {
	name := windows.StringToUTF16Ptr("AfloatMedia")
	c := windowClass{proc: usual.Addr(), name: name}
	c.size = uint32(unsafe.Sizeof(c))
	register.Call(uintptr(unsafe.Pointer(&c)))
	return name
})

// New has Windows show Afloat. send receives every command, from a thread of
// Windows'; it must not block.
func New(send func(Command)) (*Service, error) {
	if err := com.Ready(); err != nil {
		return nil, fmt.Errorf("media keys: %w", err)
	}
	s := &Service{over: make(chan struct{})}
	ready := make(chan error, 1)
	go s.live(send, ready)
	if err := <-ready; err != nil {
		return nil, fmt.Errorf("media keys: %w", err)
	}
	return s, nil
}

// live has the window that Windows wants for it. It is never seen.
func (s *Service) live(send func(Command), ready chan<- error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	defer close(s.over)
	s.thread = windows.GetCurrentThreadId()
	w, _, err := create.Call(0, uintptr(unsafe.Pointer(class())), uintptr(unsafe.Pointer(windows.StringToUTF16Ptr("Afloat"))), 0, 0, 0, 0, 0, 0, 0, 0, 0)
	if w == 0 {
		ready <- err
		return
	}
	defer destroy.Call(w)
	defer func() {
		for _, o := range []*com.Object{s.music, s.shown, s.timed, s.controls} {
			o.Release()
		}
	}()
	if err := s.begin(w, send); err != nil {
		ready <- err
		return
	}
	ready <- nil
	for {
		var m windowMessage
		if r, _, _ := message.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0); int32(r) <= 0 {
			break
		}
		dispatch.Call(uintptr(unsafe.Pointer(&m)))
	}
	s.mu.Lock()
	s.closed = true
	s.controls.Call(11, 0) // it is shown no longer
	s.mu.Unlock()
}

func (s *Service) begin(w uintptr, send func(Command)) error {
	made, err := com.Factory("Windows.Media.SystemMediaTransportControls", isInterop)
	if err != nil {
		return err
	}
	defer made.Release()
	if err := made.Call(6, w, uintptr(unsafe.Pointer(isControls)), uintptr(unsafe.Pointer(&s.controls))); err != nil {
		return err
	}
	c := s.controls
	if s.timed, err = c.As(isTimed); err != nil {
		return err
	}
	const music = 1
	var button, place int64
	return errors.Join(c.Call(8, uintptr(unsafe.Pointer(&s.shown))),
		s.shown.Call(7, music), s.shown.Call(12, uintptr(unsafe.Pointer(&s.music))),
		c.Call(13, 1), c.Call(15, 1), c.Call(17, 1), c.Call(25, 1), c.Call(27, 1), // play, stop, pause, previous, next
		c.Call(32, handle(onButton, func(args *com.Object) {
			var which int32
			if args.Call(6, uintptr(unsafe.Pointer(&which))) != nil {
				return
			}
			if kind, ok := map[int32]Kind{0: Play, 1: Pause, 2: Stop, 6: Next, 7: Previous}[which]; ok {
				send(Command{Kind: kind})
			}
		}), uintptr(unsafe.Pointer(&button))),
		s.timed.Call(13, handle(onPlace, func(args *com.Object) {
			var at int64
			if args.Call(6, uintptr(unsafe.Pointer(&at))) == nil && at >= 0 {
				send(Command{Kind: SetPosition, Track: s.track.Load(), Position: time.Duration(at) * 100})
			}
		}), uintptr(unsafe.Pointer(&place))))
}

// Update shows st.
func (s *Service) Update(st State) error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return errors.New("media keys: they are gone")
	}
	was, c := s.last, s.controls
	var errs []error
	if st.Status != was.Status {
		how := map[string]uintptr{Stopped: 2, Playing: 3, Paused: 4}[st.Status]
		on := uintptr(1)
		if st.Status == Stopped { // nothing is there to be shown
			on = 0
		}
		errs = append(errs, c.Call(11, on), c.Call(7, how))
	}
	if st.Track != was.Track || st.Title != was.Title || st.Artist != was.Artist {
		s.track.Store(st.Track)
		title, gone := com.String(st.Title)
		artist, away := com.String(st.Artist)
		errs = append(errs, s.music.Call(7, title), s.music.Call(11, artist), s.shown.Call(17))
		gone()
		away()
	}
	// Windows counts on by itself, and wants to be told again now and then.
	if st.Track != was.Track || st.Status != was.Status || st.Length != was.Length || time.Since(s.told) > 5*time.Second {
		errs = append(errs, s.tell(st.Position, st.Length))
	}
	s.last = st
	return errors.Join(errs...)
}

func (s *Service) tell(at, length time.Duration) error {
	s.told = time.Now()
	made, err := com.Activate("Windows.Media.SystemMediaTransportControlsTimelineProperties")
	if err != nil {
		return err
	}
	defer made.Release()
	t, err := made.As(isTimeline)
	if err != nil {
		return err
	}
	defer t.Release()
	end := uintptr(max(length, 0) / 100)
	return errors.Join(t.Call(7, 0), t.Call(9, end), t.Call(11, 0), t.Call(13, end), t.Call(15, uintptr(min(max(at, 0), max(length, 0))/100)),
		s.timed.Call(12, uintptr(unsafe.Pointer(t))))
}

// Seeked says that the position jumped.
func (s *Service) Seeked(pos time.Duration) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.closed {
		s.tell(pos, s.last.Length)
	}
}

// Close has Windows show Afloat no longer.
func (s *Service) Close() {
	if s == nil {
		return
	}
	const quit = 0x12
	for {
		post.Call(uintptr(s.thread), quit, 0, 0)
		select {
		case <-s.over:
			return
		case <-time.After(50 * time.Millisecond):
		}
	}
}
