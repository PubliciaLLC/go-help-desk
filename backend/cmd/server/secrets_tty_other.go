//go:build !darwin && !linux

package main

import "golang.org/x/term"

// rawTerminal on a system without the flushing ioctls makes the terminal raw and
// restores it as term.Restore does; queued input is not discarded there.
func rawTerminal(fd int) (func() error, error) {
	st, err := term.MakeRaw(fd)
	if err != nil {
		return nil, err
	}
	return func() error { return term.Restore(fd, st) }, nil
}
