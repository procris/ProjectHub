//go:build !windows

package terminal

import (
	"fmt"
	"os"
	"os/exec"
	"syscall"
)

func fileID(_ *os.File, info os.FileInfo) (string, error) {
	st := info.Sys().(*syscall.Stat_t)
	return fmt.Sprintf("%d:%d", st.Dev, st.Ino), nil
}

func newConsole(*exec.Cmd) {}
func attachConsole() error { return nil }
