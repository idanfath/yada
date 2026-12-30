package daemon

import (
	"encoding/binary"
	"errors"
	"net"
	"os"
	"slices"
	"time"

	"golang.org/x/sys/unix"

	"yada/internal/protocol"
)

const (
	releasePoll = 20 * time.Millisecond
	scanPeriod  = 2 * time.Second
	sendTimeout = time.Second
)

var (
	errTimeout = errors.New("the client stopped responding")
	errClosed  = errors.New("the client is gone")
)

type input interface {
	read(buffer []byte) ([]protocol.Event, error)
	grab(on bool) error
	held() (bool, error)
	close()
}

type identity struct {
	name          string
	inode, number uint64
}

type switcher struct {
	conn    net.Conn
	devices int
	actions chan func()
	done    chan struct{}
	failed  error

	inputs    []input
	known     map[string]identity
	connected byte
	current   int
	onDevice  bool
	pending   bool

	rightControl bool
	tap          bool
	queue        []protocol.Event
}

func newSwitcher(conn net.Conn, devices int) *switcher {
	return &switcher{
		conn:    conn,
		devices: devices,
		current: 1,
		actions: make(chan func(), 64),
		done:    make(chan struct{}),
		known:   map[string]identity{},
	}
}

func (s *switcher) post(action func()) bool {
	select {
	case s.actions <- action:
		return true
	case <-s.done:
		return false
	}
}

func (s *switcher) fail(err error) {
	if s.failed == nil {
		s.failed = err
	}
}

func (s *switcher) run() error {
	defer s.close()
	go s.listen()
	hang := time.AfterFunc(protocol.Timeout, func() { os.Exit(1) })
	defer hang.Stop()
	scan := time.NewTicker(scanPeriod)
	defer scan.Stop()
	beat := time.NewTicker(protocol.Heartbeat)
	defer beat.Stop()

	for s.failed == nil {
		hang.Reset(protocol.Timeout)
		var released <-chan time.Time
		if s.pending {
			released = time.After(releasePoll)
		}
		select {
		case action := <-s.actions:
			action()
		case <-released:
		case <-beat.C:
		case <-scan.C:
			s.scan()
		}
		if s.pending && s.failed == nil {
			s.toDevice()
		}
	}
	return s.failed
}

func (s *switcher) listen() {
	buffer := make([]byte, protocol.MaxSize)
	for {
		s.conn.SetReadDeadline(time.Now().Add(protocol.Timeout))
		n, err := s.conn.Read(buffer)
		if err != nil || n != 1 {
			reason := errClosed
			if errors.Is(err, os.ErrDeadlineExceeded) {
				reason = errTimeout
			}
			s.post(func() { s.fail(reason) })
			return
		}
		mask := buffer[0]
		if !s.post(func() { s.setConnected(mask) }) {
			return
		}
	}
}

func (s *switcher) setConnected(mask byte) {
	s.connected = mask
	if !s.available(s.current) && s.onDevice {
		s.toPC()
	}
}

func (s *switcher) available(number int) bool {
	return number >= 1 && number <= s.devices && s.connected>>(number-1)&1 == 1
}

func (s *switcher) send(message ...byte) {
	s.conn.SetWriteDeadline(time.Now().Add(sendTimeout))
	if _, err := s.conn.Write(message); err != nil {
		s.fail(errClosed)
	}
}

func (s *switcher) flush() {
	if len(s.queue) > 0 {
		s.send(protocol.EncodeEvents(s.queue)...)
		s.queue = s.queue[:0]
	}
}

func (s *switcher) scan() []string {
	now := map[string]identity{}
	var names []string
	for node, name := range findInputs() {
		var stat unix.Stat_t
		if unix.Stat(node, &stat) != nil {
			continue
		}
		id := identity{name, stat.Ino, stat.Rdev}
		if s.known[node] != id {
			device, err := openInput(node, name)
			if err != nil {
				continue
			}
			s.addInput(device)
		}
		now[node] = id
		names = append(names, name)
	}
	s.known = now
	slices.Sort(names)
	return slices.Compact(names)
}

func (s *switcher) addInput(in input) {
	s.inputs = append(s.inputs, in)
	if s.onDevice {
		if held, err := in.held(); err == nil && held {
			s.toPC()
			s.pending = true
		} else {
			in.grab(true)
		}
	}
	go func() {
		buffer := make([]byte, eventSize*64)
		for {
			events, err := in.read(buffer)
			if err != nil {
				s.post(func() { s.removeInput(in) })
				return
			}
			if !s.post(func() { s.handle(events) }) {
				return
			}
		}
	}()
}

func (s *switcher) removeInput(in input) {
	s.inputs = slices.DeleteFunc(s.inputs, func(other input) bool { return other == in })
	in.close()
	if s.onDevice {
		s.queue = append(s.queue, protocol.Event{Kind: eventSync, Code: syncDropped})
		s.flush()
	}
}

func (s *switcher) handle(events []protocol.Event) {
	for _, e := range events {
		switch {
		case e.Kind == eventKey && e.Value != 2:
			s.key(e)
		case e.Kind == eventRelative, e.Kind == eventSync && e.Code == syncDropped:
			s.forward(e)
		}
	}
	s.flush()
}

func (s *switcher) forward(e protocol.Event) {
	if s.onDevice {
		s.queue = append(s.queue, e)
	}
}

func (s *switcher) key(e protocol.Event) {
	down := e.Value == 1
	if e.Code == keyRightControl {
		s.rightControlKey(down)
		return
	}
	if down {
		s.tap = false
	}
	number, isDigit := digits[e.Code]
	isButton := e.Code >= buttonFirst && e.Code <= buttonLast
	switch {
	case s.rightControl && down && isDigit && number > 0:
		s.selectDevice(number)
	case s.rightControl && down && isDigit:
		s.toPC()
	case s.rightControl && down && !isButton && s.onDevice:
		s.flush()
		s.send(binary.LittleEndian.AppendUint16([]byte{protocol.Shortcut}, e.Code)...)
	default:
		s.forward(e)
	}
}

func (s *switcher) rightControlKey(down bool) {
	s.rightControl = down
	switch {
	case down:
		s.tap = true
	case !s.tap:
	case s.onDevice:
		s.toPC()
	default:
		s.pending = !s.pending
	}
}

func (s *switcher) selectDevice(number int) {
	switch {
	case number > s.devices:
	case !s.available(number):
		s.flush()
		s.send(protocol.Unavailable, byte(number))
	case !s.onDevice:
		s.current, s.pending = number, true
	case number != s.current:
		s.flush()
		s.current = number
		s.send(protocol.Active, byte(number))
	}
}

func (s *switcher) toDevice() {
	if !s.available(s.current) {
		s.pending = false
		s.send(protocol.Unavailable, byte(s.current))
		return
	}
	for _, in := range s.inputs {
		if held, err := in.held(); err == nil && held {
			return
		}
	}
	s.pending = false
	for _, in := range s.inputs {
		if err := in.grab(true); err != nil {
			s.release()
			s.send(append([]byte{protocol.Failure}, err.Error()...)...)
			return
		}
	}
	s.onDevice = true
	s.send(protocol.Active, byte(s.current))
}

func (s *switcher) release() {
	for _, in := range s.inputs {
		in.grab(false)
	}
}

func (s *switcher) toPC() {
	s.pending = false
	if !s.onDevice {
		return
	}
	s.release()
	s.flush()
	s.onDevice = false
	s.send(protocol.PC)
}

func (s *switcher) close() {
	close(s.done)
	s.release()
	for _, in := range s.inputs {
		in.close()
	}
}
