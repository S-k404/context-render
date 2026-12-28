package shell

import "golang.org/x/sys/unix"

// canonicalMode reads, without changing anything, whether a terminal is in
// line-buffered input mode.
func canonicalMode(tty string) (bool, error) {
	fd, err := unix.Open(tty, unix.O_RDONLY|unix.O_NOCTTY|unix.O_NONBLOCK, 0)
	if err != nil {
		return false, err
	}
	defer unix.Close(fd)
	t, err := unix.IoctlGetTermios(fd, getTermios)
	if err != nil {
		return false, err
	}
	return t.Lflag&unix.ICANON != 0, nil
}
