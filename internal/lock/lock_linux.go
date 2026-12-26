package lock

import (
	"os"

	"golang.org/x/sys/unix"
)

func hold(path string, alone, make bool) (*Held, error) {
	how := unix.O_RDONLY | unix.O_CLOEXEC
	if make {
		how = unix.O_CREAT | unix.O_RDWR | unix.O_CLOEXEC | unix.O_NOFOLLOW
	}
	fd, err := unix.Open(path, how, 0o600)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: path, Err: err}
	}
	kind := unix.LOCK_SH
	if alone {
		kind = unix.LOCK_EX
	}
	for {
		switch err = unix.Flock(fd, kind|unix.LOCK_NB); err {
		case nil:
			return &Held{os.NewFile(uintptr(fd), path), path}, nil
		case unix.EINTR:
			continue
		case unix.EWOULDBLOCK:
			err = ErrHeld
		}
		unix.Close(fd)
		return nil, err
	}
}
