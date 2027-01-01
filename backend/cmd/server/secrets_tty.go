//go:build darwin || linux

package main

import (
	"fmt"

	"golang.org/x/sys/unix"
	"golang.org/x/term"
)

// rawTerminal makes the terminal fd raw for the hidden prompt and returns the
// restore for it. The restore sets the saved state with the flush that discards
// input queued and not read (TIOCSETAF on darwin, TCSETSF on linux): a paste's
// later lines, or what was typed after an interrupt, never reach the shell.
func rawTerminal(fd int) (func() error, error) {
	saved, err := unix.IoctlGetTermios(fd, getTermiosReq)
	if err != nil {
		return nil, fmt.Errorf("reading the terminal state: %w", err)
	}
	if _, err := term.MakeRaw(fd); err != nil {
		return nil, fmt.Errorf("switching the terminal off echo: %w", err)
	}
	return func() error {
		if err := unix.IoctlSetTermios(fd, setTermiosFlushReq, saved); err != nil {
			return fmt.Errorf("restoring the terminal: %w", err)
		}
		return nil
	}, nil
}
