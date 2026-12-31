package daemon

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unsafe"

	"golang.org/x/sys/unix"
)

const (
	loopbackControl = "/dev/v4l2loopback"
	loopbackAdd     = 0x40487e01
	loopbackRemove  = 0x40047e02
)

type loopbackConfig struct {
	Number, Unused                         int32
	Label                                  [32]byte
	MinWidth, MaxWidth                     uint32
	MinHeight, MaxHeight                   uint32
	Buffers, Openers, Debug, AnnounceAllIO int32
}

type loopback struct{}

func (loopback) add(label string) error {
	config := loopbackConfig{Number: -1, Unused: -1}
	copy(config.Label[:len(config.Label)-1], label)
	return withControl(func(fd uintptr) unix.Errno {
		_, _, errno := unix.Syscall(unix.SYS_IOCTL, fd, loopbackAdd, uintptr(unsafe.Pointer(&config)))
		return errno
	})
}

func (loopback) remove(number int) error {
	return withControl(func(fd uintptr) unix.Errno {
		_, _, errno := unix.Syscall(unix.SYS_IOCTL, fd, loopbackRemove, uintptr(number))
		return errno
	})
}

func withControl(call func(fd uintptr) unix.Errno) error {
	control, err := os.OpenFile(loopbackControl, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	defer control.Close()
	if errno := call(control.Fd()); errno != 0 {
		return errno
	}
	return nil
}

func (loopback) list() map[string]int {
	devices := map[string]int{}
	files, _ := filepath.Glob("/sys/devices/virtual/video4linux/video*/name")
	for _, file := range files {
		label, err := os.ReadFile(file)
		number, invalid := strconv.Atoi(strings.TrimPrefix(filepath.Base(filepath.Dir(file)), "video"))
		if err == nil && invalid == nil {
			devices[strings.TrimSpace(string(label))] = number
		}
	}
	return devices
}
