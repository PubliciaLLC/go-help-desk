//go:build darwin

package main

import "golang.org/x/sys/unix"

const (
	getTermiosReq      = unix.TIOCGETA
	setTermiosFlushReq = unix.TIOCSETAF // set the state after discarding queued input
)
