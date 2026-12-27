//go:build !linux && !darwin

package main

// disk does not know the disk of this system.
func disk(string) (free uint64, full int, ok bool) { return 0, 0, false }
