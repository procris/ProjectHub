//go:build !linux

package application

import (
	"github.com/google/uuid"
	"os"
	"os/exec"
)

var session = uuid.NewString()

func workerIdentity(pid int) string {
	if pid == os.Getpid() {
		return session
	}
	return ""
}
func detach(*exec.Cmd) {}
