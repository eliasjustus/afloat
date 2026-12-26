package engine

import "golang.org/x/sys/windows"

// The names syscall has for these are invented on Windows: nothing gives them.
const errRefused, errReset, errNetAway, errHostAway = windows.WSAECONNREFUSED, windows.WSAECONNRESET, windows.WSAENETUNREACH, windows.WSAEHOSTUNREACH
