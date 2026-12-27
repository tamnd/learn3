//go:build linux || darwin

package main

import "syscall"

// disk returns the bytes that a program can still write to the disk of a folder, and how full the disk is in percent.
func disk(folder string) (free uint64, full int, ok bool) {
	var d syscall.Statfs_t
	if err := syscall.Statfs(folder, &d); err != nil {
		return 0, 0, false
	}
	used := d.Blocks - d.Bfree
	if used+d.Bavail == 0 {
		return 0, 0, false
	}
	return d.Bavail * uint64(d.Bsize), int(used * 100 / (used + d.Bavail)), true
}
