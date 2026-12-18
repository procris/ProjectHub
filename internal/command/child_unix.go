//go:build !windows

package command

import (
	"os/exec"
	"syscall"
)

func setupChild(c *exec.Cmd) { c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} }
func stopChild(c *exec.Cmd, force bool) {
	sig := syscall.SIGTERM
	if force {
		sig = syscall.SIGKILL
	}
	_ = syscall.Kill(-c.Process.Pid, sig)
}
func childStopped(c *exec.Cmd) bool { return syscall.Kill(-c.Process.Pid, 0) == syscall.ESRCH }
