//go:build !linux && !darwin && !freebsd && !netbsd && !openbsd && !dragonfly

package backlog

import "os"

// Without a kernel lock we cannot prove a previous writer has exited.
func ownership(*os.Root) (func(), bool, error) { return func() {}, false, nil }
