package control

import (
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

const (
	HelperCommand = "__input-helper"
	ServeCommand  = "__input-serve"
)

var endOfBatch = []byte{'\n'}

func peerUID(conn *net.UnixConn) (int, error) {
	raw, err := conn.SyscallConn()
	if err != nil {
		return -1, err
	}
	var peer *unix.Ucred
	var failure error
	if err := raw.Control(func(fd uintptr) {
		peer, failure = unix.GetsockoptUcred(int(fd), unix.SOL_SOCKET, unix.SO_PEERCRED)
	}); err != nil {
		return -1, err
	}
	if failure != nil {
		return -1, failure
	}
	return int(peer.Uid), nil
}

func Helper(path string) error {
	conn, err := net.DialUnix("unixpacket", nil, &net.UnixAddr{Name: path, Net: "unixpacket"})
	if err != nil {
		return err
	}
	defer conn.Close()
	user, err := strconv.Atoi(os.Getenv("SUDO_UID"))
	if err != nil {
		return errors.New("the input helper must run through sudo")
	}
	if peer, err := peerUID(conn); err != nil || peer != user {
		return errors.New("unexpected peer")
	}
	socket, err := conn.File()
	if err != nil {
		return err
	}
	background := exec.Command("/proc/self/exe", ServeCommand)
	background.ExtraFiles = []*os.File{socket}
	background.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	return background.Start()
}

func Serve() error {
	conn, err := net.FileConn(os.NewFile(3, "socket"))
	if err != nil {
		return err
	}
	socket, ok := conn.(*net.UnixConn)
	if !ok {
		return errors.New("unexpected socket")
	}
	serve(socket, findInputs)
	return nil
}

func serve(socket *net.UnixConn, find func() map[string]string) {
	type identity struct {
		name          string
		inode, number uint64
	}
	gone := make(chan struct{})
	go func() {
		socket.Read(make([]byte, 1))
		close(gone)
	}()

	known, first := map[string]identity{}, true
	for {
		now := map[string]identity{}
		for node, name := range find() {
			var stat unix.Stat_t
			if unix.Stat(node, &stat) != nil {
				continue
			}
			id := identity{name, stat.Ino, stat.Rdev}
			if known[node] != id {
				fd, err := unix.Open(node, unix.O_RDONLY|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
				if err != nil {
					continue
				}
				_, _, err = socket.WriteMsgUnix([]byte(name), unix.UnixRights(fd), nil)
				unix.Close(fd)
				if err != nil {
					return
				}
			}
			now[node] = id
		}
		if first {
			if _, err := socket.Write(endOfBatch); err != nil {
				return
			}
			first = false
		}
		known = now
		select {
		case <-gone:
			return
		case <-time.After(2 * time.Second):
		}
	}
}

func receiveInput(socket *net.UnixConn) (*inputDevice, error) {
	name, control := make([]byte, 256), make([]byte, unix.CmsgSpace(4))
	n, controlSize, _, _, err := socket.ReadMsgUnix(name, control)
	if err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, errors.New("closed")
	}
	messages, err := unix.ParseSocketControlMessage(control[:controlSize])
	if err != nil {
		return nil, err
	}
	for _, message := range messages {
		fds, err := unix.ParseUnixRights(&message)
		if err == nil && len(fds) == 1 {
			return &inputDevice{file: os.NewFile(uintptr(fds[0]), string(name[:n])), name: string(name[:n])}, nil
		}
	}
	return nil, nil
}

func startHelper() (*net.UnixConn, error) {
	directory, err := os.MkdirTemp(os.Getenv("XDG_RUNTIME_DIR"), "yada-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(directory)
	path := filepath.Join(directory, "s")
	listener, err := net.ListenUnix("unixpacket", &net.UnixAddr{Name: path, Net: "unixpacket"})
	if err != nil {
		return nil, err
	}
	defer listener.Close()

	self, err := os.Executable()
	if err != nil {
		return nil, err
	}
	sudo := exec.Command("sudo", "-p", "Password, to read the keyboard and mouse: ", self, HelperCommand, path)
	sudo.Stdin, sudo.Stdout, sudo.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := sudo.Run(); err != nil {
		return nil, errors.New("no access to the keyboard and mouse")
	}

	listener.SetDeadline(time.Now().Add(2 * time.Second))
	conn, err := listener.AcceptUnix()
	if err != nil {
		return nil, fmt.Errorf("the input helper didn't start: %w", err)
	}
	if peer, err := peerUID(conn); err != nil || peer != 0 {
		conn.Close()
		return nil, errors.New("unexpected input helper")
	}
	return conn, nil
}
