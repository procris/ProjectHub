//go:build unix

package lease

import "syscall"

func ownerGone(pid int) bool {
	return syscall.Kill(pid, 0) == syscall.ESRCH
}
