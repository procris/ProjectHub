//go:build linux || darwin || freebsd || netbsd || openbsd || dragonfly

package backlog

import (
	"os"
	"syscall"
)

// The native lock name excludes normal writers. The kernel lock separates
// a live importer from a marker left behind by a killed process.
func ownership(root *os.Root) (func(), bool, error) {
	dir, err := root.Open(".")
	if err != nil {
		return nil, false, err
	}
	if err := syscall.Flock(int(dir.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		dir.Close()
		return nil, false, err
	}
	return func() { dir.Close() }, true, nil
}
