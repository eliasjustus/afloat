package engine

// The sound device: ALSA's "default", which is the desktop's sound service
// (PipeWire or PulseAudio) where one runs. Only that one: with the service
// away, any other device ALSA lists could be the wrong loudspeakers, taken
// from the service just as it comes back.

/*
#cgo pkg-config: alsa
#include <alsa/asoundlib.h>

static void silent(const char *file, int line, const char *function, int err, const char *fmt, ...) {}

// The error comes back; ALSA's own lines on standard error say no more.
static void quiet_alsa(void) { snd_lib_error_set_handler(silent); }

// open_default opens the device for float stereo at rate, holding buffer
// frames, asking for more each time period frames were played.
static int open_default(snd_pcm_t **pcm, unsigned rate, snd_pcm_uframes_t period, snd_pcm_uframes_t buffer) {
	snd_pcm_hw_params_t *hw;
	snd_pcm_sw_params_t *sw;
	int err = snd_pcm_open(pcm, "default", SND_PCM_STREAM_PLAYBACK, SND_PCM_NONBLOCK);
	if (err < 0) return err;
	snd_pcm_hw_params_alloca(&hw);
	snd_pcm_sw_params_alloca(&sw);
	if ((err = snd_pcm_hw_params_any(*pcm, hw)) >= 0 &&
	    (err = snd_pcm_hw_params_set_access(*pcm, hw, SND_PCM_ACCESS_RW_INTERLEAVED)) >= 0 &&
	    (err = snd_pcm_hw_params_set_format(*pcm, hw, SND_PCM_FORMAT_FLOAT)) >= 0 &&
	    (err = snd_pcm_hw_params_set_channels(*pcm, hw, 2)) >= 0 &&
	    (err = snd_pcm_hw_params_set_rate_resample(*pcm, hw, 1)) >= 0 &&
	    (err = snd_pcm_hw_params_set_rate(*pcm, hw, rate, 0)) >= 0 &&
	    (err = snd_pcm_hw_params_set_period_size_near(*pcm, hw, &period, NULL)) >= 0 &&
	    (err = snd_pcm_hw_params_set_buffer_size_near(*pcm, hw, &buffer)) >= 0 &&
	    (err = snd_pcm_hw_params(*pcm, hw)) >= 0 &&
	    (err = snd_pcm_sw_params_current(*pcm, sw)) >= 0 &&
	    // Not from the first frame on: it would run dry before the second write.
	    (err = snd_pcm_sw_params_set_start_threshold(*pcm, sw, buffer / 2)) >= 0 &&
	    (err = snd_pcm_sw_params_set_avail_min(*pcm, sw, period)) >= 0 &&
	    (err = snd_pcm_sw_params(*pcm, sw)) >= 0)
		return 0;
	snd_pcm_close(*pcm);
	return err;
}
*/
import "C"

import (
	"errors"
	"sync"
	"time"
	"unsafe"
)

type alsaDevice struct {
	pcm    *C.snd_pcm_t
	behind C.snd_pcm_sframes_t // here, so that asking allocates nothing
}

var quietALSA = sync.OnceFunc(func() { C.quiet_alsa() })

func alsaError(code C.int) error { return errors.New(C.GoString(C.snd_strerror(code))) }

func openDevice() (device, error) {
	quietALSA()
	d := &alsaDevice{}
	if err := C.open_default(&d.pcm, sampleRate, passFrames, deviceFrames); err < 0 {
		return nil, alsaError(err)
	}
	return d, nil
}

// recovered makes the device ready again after it ran dry or the computer
// slept; any other failure stands.
func (d *alsaDevice) recovered(code C.int) error {
	if code = C.snd_pcm_recover(d.pcm, code, 1); code < 0 {
		return alsaError(code)
	}
	return nil
}

func (d *alsaDevice) Room(wait time.Duration) (bool, error) {
	n := C.snd_pcm_wait(d.pcm, C.int(wait.Milliseconds()))
	if n < 0 {
		return true, d.recovered(n)
	}
	return n > 0, nil
}

func (d *alsaDevice) Write(frames [][2]float32) (int, error) {
	if len(frames) == 0 {
		return 0, nil
	}
	n := C.snd_pcm_writei(d.pcm, unsafe.Pointer(&frames[0]), C.snd_pcm_uframes_t(len(frames)))
	switch {
	case n == -C.EAGAIN:
		return 0, nil
	case n < 0:
		return 0, d.recovered(C.int(n))
	}
	return int(n), nil
}

func (d *alsaDevice) Behind() int {
	if C.snd_pcm_delay(d.pcm, &d.behind) < 0 {
		return -1
	}
	return int(d.behind)
}

func (d *alsaDevice) Drop() {
	C.snd_pcm_drop(d.pcm)
	C.snd_pcm_prepare(d.pcm)
}

func (d *alsaDevice) Close() { C.snd_pcm_close(d.pcm) }

// ahead: sound gets its turn on a busy Linux as it is.
func ahead() func() { return func() {} }
