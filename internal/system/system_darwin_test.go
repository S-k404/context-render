package system

import (
	"fmt"
	"net"
	"os"
	"os/exec"
	"slices"
	"testing"

	"golang.org/x/sys/unix"
)

func TestSeesItself(t *testing.T) {
	ps, err := Processes()
	if err != nil {
		t.Fatal(err)
	}
	me, ok := ps[os.Getpid()]
	if !ok || me.PPID != os.Getppid() || me.UID != uint32(os.Getuid()) || me.Name == "" || me.Start == 0 {
		t.Errorf("own process: %+v", me)
	}
	if ps[1].Name != "launchd" || ps[1].TTY != NoTTY {
		t.Errorf("process 1: %+v", ps[1])
	}
	dir, _ := os.Getwd()
	if got := Cwd(os.Getpid()); got != dir {
		t.Errorf("Cwd = %q, want %q", got, dir)
	}
	if got := Cwd(-5); got != "" {
		t.Errorf("Cwd of no process = %q", got)
	}
}

func TestListening(t *testing.T) {
	a, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	port := a.Addr().(*net.TCPAddr).Port
	c, err := net.Dial("tcp4", a.Addr().String()) // connected sockets do not count
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if got := Listening(os.Getpid()); !slices.Equal(got, []int{port}) {
		t.Errorf("Listening = %v, want [%d]", got, port)
	}
	a.Close()
	if got := Listening(os.Getpid()); len(got) != 0 {
		t.Errorf("after closing: %v", got)
	}
}

func TestCwdOfAnother(t *testing.T) {
	cmd := exec.Command("/bin/sleep", "20")
	cmd.Dir = "/usr/lib"
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer cmd.Wait()
	defer cmd.Process.Kill()
	if got := Cwd(cmd.Process.Pid); got != "/usr/lib" {
		t.Errorf("Cwd = %q", got)
	}
}

func TestShare(t *testing.T) {
	name := fmt.Sprintf("/ctx-test-%d", os.Getpid())
	m, err := Share(name, 5000)
	if err != nil {
		t.Fatal(err)
	}
	defer Unshare(name)
	if len(m.Data) != 5000 || m.Data[4999] != 0 {
		t.Fatalf("%d bytes", len(m.Data))
	}
	m.Data[4999] = 7
	m.Close()
	m.Close() // harmless

	fd, err := shmOpen(name, unix.O_RDONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer unix.Close(fd)
	got, err := unix.Mmap(fd, 0, 5000, unix.PROT_READ, unix.MAP_SHARED)
	if err != nil || got[4999] != 7 {
		t.Fatalf("a reader sees something else (%v)", err)
	}
	defer unix.Munmap(got)

	// The same name again gives new memory; the old reader keeps its own.
	n, err := Share(name, 5000)
	if err != nil || n.Data[4999] != 0 || got[4999] != 7 {
		t.Fatalf("second use: %v", err)
	}
	n.Close()
	Unshare(name)
	if _, err := shmOpen(name, unix.O_RDONLY, 0); err == nil {
		t.Error("the name is still there")
	}
}
