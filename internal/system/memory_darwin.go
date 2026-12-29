package system

import (
	"fmt"
	"syscall"
	"unsafe"

	"golang.org/x/sys/unix"
)

// Memory is a named piece of memory that another program can read.
type Memory struct {
	Name string
	Data []byte
}

func shmOpen(name string, flags, mode int) (int, error) {
	p, err := unix.BytePtrFromString(name)
	if err != nil {
		return -1, err
	}
	fd, _, errno := syscall.Syscall(unix.SYS_SHM_OPEN, uintptr(unsafe.Pointer(p)), uintptr(flags), uintptr(mode))
	if errno != 0 {
		return -1, errno
	}
	return int(fd), nil
}

// Share makes memory of a size that starts out zeroed. What had the name
// before is let go. Only the user's own programs can open it.
func Share(name string, size int) (*Memory, error) {
	Unshare(name)
	fd, err := shmOpen(name, unix.O_CREAT|unix.O_EXCL|unix.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("share memory: %w", err)
	}
	defer unix.Close(fd)
	if err := unix.Ftruncate(fd, int64(size)); err != nil {
		Unshare(name)
		return nil, fmt.Errorf("share memory: %w", err)
	}
	data, err := unix.Mmap(fd, 0, size, unix.PROT_READ|unix.PROT_WRITE, unix.MAP_SHARED)
	if err != nil {
		Unshare(name)
		return nil, fmt.Errorf("share memory: %w", err)
	}
	return &Memory{name, data}, nil
}

// Close ends the use here. The memory lives on under its name until its reader
// or Unshare removes that.
func (m *Memory) Close() {
	if m.Data != nil {
		unix.Munmap(m.Data)
		m.Data = nil
	}
}

// Unshare removes a name. Nothing happens when there is none.
func Unshare(name string) {
	if p, err := unix.BytePtrFromString(name); err == nil {
		syscall.Syscall(unix.SYS_SHM_UNLINK, uintptr(unsafe.Pointer(p)), 0, 0)
	}
}
