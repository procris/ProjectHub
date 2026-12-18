//go:build !windows

package platform

import (
	"context"
	"os/exec"
	"runtime"
)

func launch(ctx context.Context, address string) error {
	name := "xdg-open"
	if runtime.GOOS == "darwin" {
		name = "open"
	}
	return exec.CommandContext(ctx, name, address).Run()
}
