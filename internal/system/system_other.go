//go:build !darwin

// Package system asks macOS about processes directly. Other systems get no
// answers: the sidebar then shows no agents or servers, and sends pictures the
// usual way.
package system

import "errors"

var errNotHere = errors.New("only on macOS")

type Proc struct {
	PID, PPID int
	UID       uint32
	Name      string
	TTY       int32
	Start     int64
}

const NoTTY int32 = -1

func Processes() (map[int]Proc, error) { return nil, errNotHere }
func Cwd(int) string                   { return "" }
func Listening(int) []int              { return nil }
func ShellCwd(string) string           { return "" }

type Memory struct {
	Name string
	Data []byte
}

func Share(string, int) (*Memory, error) { return nil, errNotHere }
func (m *Memory) Close()                 {}
func Unshare(string)                     {}
