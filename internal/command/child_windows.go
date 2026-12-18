package command

import (
	"os/exec"
	"strconv"
	"syscall"
)

func setupChild(c *exec.Cmd) {
	c.SysProcAttr = &syscall.SysProcAttr{CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP}
}
func stopChild(c *exec.Cmd, force bool) {
	args := []string{"/PID", strconv.Itoa(c.Process.Pid), "/T"}
	if force {
		args = append(args, "/F")
	}
	if err := exec.Command("taskkill.exe", args...).Run(); err != nil && force {
		_ = c.Process.Kill()
	}
}
func childStopped(c *exec.Cmd) bool { return c.ProcessState != nil }
