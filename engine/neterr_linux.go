package engine

import "syscall"

const errRefused, errReset, errNetAway, errHostAway = syscall.ECONNREFUSED, syscall.ECONNRESET, syscall.ENETUNREACH, syscall.EHOSTUNREACH
