// Package system asks macOS about processes directly. Starting ps and lsof for
// the same answers costs a hundred times as much.
package system

import (
	"encoding/binary"
	"fmt"
	"os"
	"slices"
	"syscall"
	"unsafe"

	"golang.org/x/sys/unix"
)

// Proc is a running process. Its arguments are never read: they can hold
// secrets.
type Proc struct {
	PID, PPID int
	UID       uint32
	Name      string // at most 16 characters
	TTY       int32  // device number, NoTTY without a terminal
	Start     int64  // microseconds
}

const NoTTY int32 = -1

// Processes returns every process by its id.
func Processes() (map[int]Proc, error) {
	ks, err := unix.SysctlKinfoProcSlice("kern.proc.all")
	if err != nil {
		return nil, fmt.Errorf("list processes: %w", err)
	}
	out := make(map[int]Proc, len(ks))
	for i := range ks {
		k := &ks[i]
		out[int(k.Proc.P_pid)] = Proc{
			PID: int(k.Proc.P_pid), PPID: int(k.Eproc.Ppid), UID: k.Eproc.Ucred.Uid, TTY: k.Eproc.Tdev,
			Name:  unix.ByteSliceToString(k.Proc.P_comm[:]),
			Start: k.Proc.P_starttime.Sec*1e6 + int64(k.Proc.P_starttime.Usec),
		}
	}
	return out, nil
}

// From sys/proc_info.h.
const (
	sysProcInfo = 336

	callPIDInfo   = 2
	callPIDFDInfo = 3

	flavorFDs    = 1 // PROC_PIDLISTFDS
	flavorVnodes = 9 // PROC_PIDVNODEPATHINFO
	flavorSocket = 3 // PROC_PIDFDSOCKETINFO

	vnodesSize = 2352 // struct proc_vnodepathinfo
	cwdOffset  = 152

	fdSize     = 8 // struct proc_fdinfo
	fdIsSocket = 2

	socketSize  = 792 // struct socket_fdinfo
	kindOffset  = 256
	portOffset  = 268
	stateOffset = 344
	kindTCP     = 2
	stateListen = 1
)

func procInfo(call, pid, flavor, arg int, buf []byte) (int, error) {
	n, _, errno := syscall.Syscall6(sysProcInfo, uintptr(call), uintptr(pid), uintptr(flavor), uintptr(arg),
		uintptr(unsafe.Pointer(unsafe.SliceData(buf))), uintptr(len(buf)))
	if errno != 0 {
		return 0, errno
	}
	return int(n), nil
}

// Cwd returns the working folder of a process, or "" when it is not known.
func Cwd(pid int) string {
	buf := make([]byte, vnodesSize)
	if n, err := procInfo(callPIDInfo, pid, flavorVnodes, 0, buf); err != nil || n != vnodesSize {
		return ""
	}
	return unix.ByteSliceToString(buf[cwdOffset : cwdOffset+1024])
}

// Listening returns the TCP ports on which a process waits for connections.
func Listening(pid int) []int {
	fds := make([]byte, 256*fdSize)
	n := 0
	for {
		var err error
		if n, err = procInfo(callPIDInfo, pid, flavorFDs, 0, fds); err != nil {
			return nil
		}
		if n < len(fds) || len(fds) > 1<<20 {
			break
		}
		fds = make([]byte, 4*len(fds))
	}
	var ports []int
	info := make([]byte, socketSize)
	ne := binary.NativeEndian
	for ; n >= fdSize; n, fds = n-fdSize, fds[fdSize:] {
		if ne.Uint32(fds[4:]) != fdIsSocket {
			continue
		}
		if got, err := procInfo(callPIDFDInfo, pid, flavorSocket, int(ne.Uint32(fds)), info); err != nil || got != socketSize {
			continue
		}
		if ne.Uint32(info[kindOffset:]) != kindTCP || ne.Uint32(info[stateOffset:]) != stateListen {
			continue
		}
		// The port is in network order.
		if p := int(binary.BigEndian.Uint16(info[portOffset:])); p > 0 && !slices.Contains(ports, p) {
			ports = append(ports, p)
		}
	}
	return ports
}

// ShellCwd returns the working folder of the first program that a terminal
// started, which is its shell, or "" when that is not known.
func ShellCwd(tty string) string {
	st, err := os.Stat(tty)
	if err != nil {
		return ""
	}
	dev, ok := st.Sys().(*syscall.Stat_t)
	if !ok {
		return ""
	}
	ks, err := unix.SysctlKinfoProcSlice("kern.proc.tty", int(dev.Rdev))
	if err != nil {
		return ""
	}
	pid, first := 0, int64(0)
	for i := range ks {
		at := ks[i].Proc.P_starttime.Sec*1e6 + int64(ks[i].Proc.P_starttime.Usec)
		// login belongs to root and only starts the shell.
		if int(ks[i].Eproc.Ucred.Uid) != os.Getuid() || unix.ByteSliceToString(ks[i].Proc.P_comm[:]) == "login" {
			continue
		}
		if pid == 0 || at < first {
			pid, first = int(ks[i].Proc.P_pid), at
		}
	}
	if pid == 0 {
		return ""
	}
	return Cwd(pid)
}
