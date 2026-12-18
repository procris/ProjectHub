package portfolio

import (
	"golang.org/x/sys/unix"
	"testing"
)

func TestWarmSearchNoReads(t *testing.T) {
	c, dir := fixture(t)
	put(t, dir, "package.json", `{"dependencies":{"vue":"3.4.0"}}`)
	x := Refresh(t.Context(), c, Index{}, Defaults())
	fd, err := unix.InotifyInit1(unix.IN_NONBLOCK | unix.IN_CLOEXEC)
	if err != nil {
		t.Fatal(err)
	}
	defer unix.Close(fd)
	if _, err = unix.InotifyAddWatch(fd, dir, unix.IN_ACCESS|unix.IN_OPEN|unix.IN_MODIFY); err != nil {
		t.Fatal(err)
	}
	for range 100 {
		find(t, c, x, "framework:vue version:3.x", 1)
	}
	if n, e := unix.Read(fd, make([]byte, 4096)); n > 0 || e != unix.EAGAIN {
		t.Fatal("warm repository I/O", n, e)
	}
}
