package application

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
)

func detach(c *exec.Cmd) { c.SysProcAttr = &syscall.SysProcAttr{Setsid: true} }
func workerIdentity(pid int) string {
	if pid <= 0 {
		return ""
	}
	boot, e := os.ReadFile("/proc/sys/kernel/random/boot_id")
	if e != nil {
		return ""
	}
	data, e := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if e != nil {
		return ""
	}
	f := strings.Fields(string(data[strings.LastIndexByte(string(data), ')')+1:]))
	if len(f) < 20 || f[0] == "Z" {
		return ""
	}
	return fmt.Sprintf("%s:%d:%s", strings.TrimSpace(string(boot)), pid, f[19])
}
