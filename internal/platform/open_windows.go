package platform

import (
	"context"
	"golang.org/x/sys/windows"
)

func launch(_ context.Context, address string) error {
	p, e := windows.UTF16PtrFromString(address)
	if e != nil {
		return e
	}
	return windows.ShellExecute(0, nil, p, nil, nil, 1)
}
