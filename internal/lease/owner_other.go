//go:build !unix && !windows

package lease

func ownerGone(int) bool { return false }
