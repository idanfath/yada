package daemon

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unsafe"

	"golang.org/x/sys/unix"

	"yada/internal/protocol"
)

const (
	grabRequest = 0x40044590
	keysRequest = 0x80604518
	eventSize   = 24
)

const (
	eventSync     = 0
	eventKey      = 1
	eventRelative = 2
	syncDropped   = 3
)

const (
	keyA            = 30
	keyZ            = 44
	keyRightControl = 97
	keyVolumeUp     = 115
	buttonLeft      = 0x110
	buttonFirst     = 0x100
	buttonLast      = 0x15f
)

var digits = map[uint16]int{11: 0, 2: 1, 3: 2, 4: 3, 5: 4, 6: 5, 7: 6, 8: 7, 9: 8, 10: 9}

type inputDevice struct {
	file *os.File
	name string
}

func (d *inputDevice) ioctl(request uintptr, argument uintptr) error {
	raw, err := d.file.SyscallConn()
	if err != nil {
		return err
	}
	var failure unix.Errno
	if err := raw.Control(func(fd uintptr) { _, _, failure = unix.Syscall(unix.SYS_IOCTL, fd, request, argument) }); err != nil {
		return err
	}
	if failure != 0 {
		return failure
	}
	return nil
}

func (d *inputDevice) close() { d.file.Close() }

func (d *inputDevice) grab(on bool) error {
	var value uintptr
	if on {
		value = 1
	}
	return d.ioctl(grabRequest, value)
}

func (d *inputDevice) held() (bool, error) {
	raw, err := d.file.SyscallConn()
	if err != nil {
		return false, err
	}
	var keys [96]byte
	var failure unix.Errno
	if err := raw.Control(func(fd uintptr) {
		_, _, failure = unix.Syscall(unix.SYS_IOCTL, fd, keysRequest, uintptr(unsafe.Pointer(&keys)))
	}); err != nil {
		return false, err
	}
	if failure != 0 {
		return false, failure
	}
	return keys != [96]byte{}, nil
}

func (d *inputDevice) read(buffer []byte) ([]protocol.Event, error) {
	n, err := d.file.Read(buffer)
	if err != nil {
		return nil, err
	}
	events := make([]protocol.Event, 0, n/eventSize)
	for data := buffer[:n]; len(data) >= eventSize; data = data[eventSize:] {
		events = append(events, protocol.Event{
			Kind:  binary.NativeEndian.Uint16(data[16:]),
			Code:  binary.NativeEndian.Uint16(data[18:]),
			Value: int32(binary.NativeEndian.Uint32(data[20:])),
		})
	}
	return events, nil
}

func openInput(node, name string) (*inputDevice, error) {
	fd, err := unix.Open(node, unix.O_RDONLY|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	return &inputDevice{file: os.NewFile(uintptr(fd), node), name: name}, nil
}

type bitmap []uint64

func readBitmap(file string) (bitmap, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	words := strings.Fields(string(data))
	bits := make(bitmap, len(words))
	for i, word := range words {
		if bits[len(words)-1-i], err = strconv.ParseUint(word, 16, 64); err != nil {
			return nil, err
		}
	}
	return bits, nil
}

func (b bitmap) has(positions ...int) bool {
	for _, p := range positions {
		if p/64 >= len(b) || b[p/64]>>(p%64)&1 == 0 {
			return false
		}
	}
	return true
}

func findInputs() map[string]string {
	type mediaDevice struct{ node, name, port string }
	found, ports := map[string]string{}, map[string]bool{}
	var media []mediaDevice

	entries, _ := filepath.Glob("/sys/class/input/event*")
	for _, entry := range entries {
		target, err := filepath.EvalSymlinks(entry)
		if err != nil || strings.Contains(target, "/devices/virtual/input/") {
			continue
		}
		keys, errKeys := readBitmap(entry + "/device/capabilities/key")
		relative, errRelative := readBitmap(entry + "/device/capabilities/rel")
		name, errName := os.ReadFile(entry + "/device/name")
		physical, errPhysical := os.ReadFile(entry + "/device/phys")
		if errKeys != nil || errRelative != nil || errName != nil || errPhysical != nil {
			continue
		}
		node, label := "/dev/input/"+filepath.Base(entry), strings.TrimSpace(string(name))
		port, _, _ := strings.Cut(strings.TrimSpace(string(physical)), "/")
		keyboard := keys.has(keyA, keyZ)
		mouse := relative.has(0, 1) && keys.has(buttonLeft)
		switch {
		case keyboard || mouse:
			found[node], ports[port] = label, true
		case keys.has(keyVolumeUp):
			media = append(media, mediaDevice{node, label, port})
		}
	}
	for _, m := range media {
		if ports[m.port] {
			found[m.node] = m.name
		}
	}
	return found
}
