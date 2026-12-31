//go:build !linux && !darwin

package server

// diskSpace says nothing here: releases are built for Linux and development is
// on macOS.
func diskSpace(string) (free, total uint64) { return 0, 0 }
