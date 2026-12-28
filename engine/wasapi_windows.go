package engine

// The sound device: what Windows plays on by default, shared with everybody
// else (WASAPI). Windows turns 44.1 kHz into what the device runs at.

import (
	"errors"
	"fmt"
	"runtime"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"afloat/internal/com"
)

// audioError is a failure of the sound device, in words where there are some.
func audioError(err error) error {
	switch err {
	case com.Error(0x88890004):
		return errors.New("the sound device is gone")
	case com.Error(0x80070490):
		return errors.New("there is no sound device")
	case com.Error(0x8889000A):
		return errors.New("another program has the sound device to itself")
	case com.Error(0x88890010):
		return errors.New("Windows' sound service isn't running")
	}
	return err
}

var errMoved = errors.New("sound goes to another device now")

var (
	classEnumerator = com.GUID("{BCDE0395-E52F-467C-8E3D-C4579291692E}")
	isEnumerator    = com.GUID("{A95664D2-9614-4F35-A746-DE8DB63617E6}")
	isAudioClient   = com.GUID("{1CB9AD4C-DBFA-4C32-B178-C2F568A703B2}")
	isRenderClient  = com.GUID("{F294ACFC-3146-4483-A7BF-ADDCA7C260E2}")
)

type waveFormat struct {
	tag, channels         uint16
	rate, bytesEachSecond uint32
	frame, bits, more     uint16
}

type wasapiDevice struct {
	client, render *com.Object
	all            *com.Object    // the devices there are
	is             string         // which of them this is
	looked         time.Time      // whether it is still the one to play on
	asks           windows.Handle // for more, each time some was played
	holds          int            // frames, at most

	mu      sync.Mutex
	playing bool
}

func openDevice() (device, error) {
	d, err := openWASAPI()
	if err != nil {
		return nil, audioError(err)
	}
	return d, nil
}

func openWASAPI() (*wasapiDevice, error) {
	if err := com.Ready(); err != nil {
		return nil, err
	}
	all, err := com.Create(classEnumerator, isEnumerator)
	if err != nil {
		return nil, err
	}
	d := &wasapiDevice{all: all, looked: time.Now()}
	dev, is, err := chosen(all)
	if err != nil {
		d.Close()
		return nil, err
	}
	defer dev.Release()
	d.is = is
	if err := dev.Call(3, uintptr(unsafe.Pointer(isAudioClient)), windows.CLSCTX_INPROC_SERVER|windows.CLSCTX_LOCAL_SERVER, 0, uintptr(unsafe.Pointer(&d.client))); err != nil {
		d.Close()
		return nil, err
	}
	if err := d.begin(); err != nil {
		d.Close()
		return nil, err
	}
	return d, nil
}

// chosen is the device that the listener has Windows play on, and its name.
func chosen(all *com.Object) (*com.Object, string, error) {
	const render, multimedia = 0, 1
	var dev *com.Object
	if err := all.Call(4, render, multimedia, uintptr(unsafe.Pointer(&dev))); err != nil {
		return nil, "", err
	}
	var name *uint16
	if err := dev.Call(5, uintptr(unsafe.Pointer(&name))); err != nil {
		dev.Release()
		return nil, "", err
	}
	defer windows.CoTaskMemFree(unsafe.Pointer(name))
	return dev, windows.UTF16PtrToString(name), nil
}

// moved says that the listener chose another device since. Windows leaves the
// sound where it was until whoever plays asks again.
func (d *wasapiDevice) moved() bool {
	if time.Since(d.looked) < time.Second/2 {
		return false
	}
	d.looked = time.Now()
	dev, is, err := chosen(d.all)
	if err != nil {
		return false // with none left, this one says so itself
	}
	dev.Release()
	return is != d.is
}

func (d *wasapiDevice) begin() error {
	const float, frame = 3, 8
	const says, converts, well = 0x00040000, 0x80000000, 0x08000000
	f := waveFormat{float, 2, sampleRate, sampleRate * frame, frame, 32, 0}
	long := uintptr(deviceFrames * int64(time.Second/100) / sampleRate) // in 100 ns
	if err := d.client.Call(3, 0, says|converts|well, long, 0, uintptr(unsafe.Pointer(&f)), 0); err != nil {
		return err
	}
	var frames uint32
	if err := d.client.Call(4, uintptr(unsafe.Pointer(&frames))); err != nil {
		return err
	}
	if d.holds = min(int(frames), deviceFrames); d.holds < 2*passFrames {
		return fmt.Errorf("the sound device holds only %d frames", frames)
	}
	var err error
	if d.asks, err = windows.CreateEvent(nil, 0, 0, nil); err != nil {
		return err
	}
	if err := d.client.Call(13, uintptr(d.asks)); err != nil {
		return err
	}
	return d.client.Call(14, uintptr(unsafe.Pointer(isRenderClient)), uintptr(unsafe.Pointer(&d.render)))
}

func (d *wasapiDevice) room() (int, error) {
	var held uint32
	err := d.client.Call(6, uintptr(unsafe.Pointer(&held)))
	return max(0, d.holds-int(held)), err
}

func (d *wasapiDevice) Room(wait time.Duration) (bool, error) {
	if d.moved() {
		return false, errMoved
	}
	for until := time.Now().Add(wait); ; {
		if n, err := d.room(); err != nil || n >= passFrames {
			return err == nil, err
		}
		left := time.Until(until)
		if left <= 0 {
			return false, nil
		}
		windows.WaitForSingleObject(d.asks, uint32(min(left, 100*time.Millisecond)/time.Millisecond)+1)
	}
}

func (d *wasapiDevice) Write(frames [][2]float32) (int, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	n, err := d.room()
	if n = min(n, len(frames)); err != nil || n == 0 {
		return 0, err
	}
	var to *[2]float32
	if err := d.render.Call(3, uintptr(n), uintptr(unsafe.Pointer(&to))); err != nil {
		return 0, err
	}
	copy(unsafe.Slice(to, n), frames)
	if err := d.render.Call(4, uintptr(n), 0); err != nil {
		return 0, err
	}
	if !d.playing { // not from the first frame on: it would run dry before the second write
		if left, err := d.room(); err != nil || left > d.holds/2 {
			return n, err
		}
		if err := d.client.Call(10); err != nil {
			return n, err
		}
		d.playing = true
	}
	return n, nil
}

func (d *wasapiDevice) Behind() int {
	var held uint32
	var later int64 // in 100 ns
	if d.client.Call(6, uintptr(unsafe.Pointer(&held))) != nil || d.client.Call(5, uintptr(unsafe.Pointer(&later))) != nil {
		return -1
	}
	return int(held) + int(later*sampleRate/int64(time.Second/100))
}

func (d *wasapiDevice) Drop() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.client.Call(11)
	d.client.Call(12)
	d.playing = false
}

func (d *wasapiDevice) Close() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.playing {
		d.client.Call(11)
	}
	d.render.Release()
	d.client.Release()
	d.all.Release()
	if d.asks != 0 {
		windows.CloseHandle(d.asks)
	}
	d.render, d.client, d.all, d.asks = nil, nil, nil, 0
}

var (
	avrt       = windows.NewLazySystemDLL("avrt.dll")
	ahead1     = avrt.NewProc("AvSetMmThreadCharacteristicsW")
	aheadNever = avrt.NewProc("AvRevertMmThreadCharacteristics")
)

// ahead has Windows give the goroutine that calls it its turn before other
// programs, as it does for sound. It is over with what comes back.
func ahead() func() {
	runtime.LockOSThread()
	if avrt.Load() != nil {
		return runtime.UnlockOSThread
	}
	name, _ := windows.UTF16PtrFromString("Pro Audio")
	var n uint32
	h, _, _ := ahead1.Call(uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(&n)))
	return func() {
		if h != 0 {
			aheadNever.Call(h)
		}
		runtime.UnlockOSThread()
	}
}
