//go:build linux

package main

import "golang.org/x/sys/unix"

const (
	getTermiosReq      = unix.TCGETS
	setTermiosFlushReq = unix.TCSETSF // set the state after discarding queued input
)
