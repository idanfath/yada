package control

import (
	"bytes"
	"net"
	"slices"
	"sync"
	"testing"
	"time"

	"yada/internal/config"
	"yada/internal/protocol"
)

type recorder struct {
	net.Conn
	lock sync.Mutex
	sent [][]byte
}

func (r *recorder) Write(data []byte) (int, error) {
	r.lock.Lock()
	defer r.lock.Unlock()
	r.sent = append(r.sent, bytes.Clone(data))
	return len(data), nil
}
func (r *recorder) SetWriteDeadline(time.Time) error { return nil }

func (r *recorder) reports(id byte) [][]byte {
	r.lock.Lock()
	defer r.lock.Unlock()
	var found [][]byte
	for _, message := range r.sent {
		if message[0] == sendUHIDInput && message[2] == id {
			found = append(found, message[5:])
		}
	}
	r.sent = nil
	return found
}

type silent struct{}

func (silent) Show(string, string, time.Duration, bool) {}

func setup() (*controller, []*recorder) {
	recorders := []*recorder{{}, {}}
	c := &controller{label: silent{}, screen: &screen{}, service: &recorder{},
		actions: make(chan func(), 64), done: make(chan struct{})}
	for i, name := range []string{"tab", "fold"} {
		c.devices = append(c.devices, &device{Device: config.Device{Name: name}, number: i + 1, phone: &phone{conn: recorders[i]}})
	}
	c.current = c.devices[0]
	return c, recorders
}

func press(code uint16) []byte {
	return protocol.EncodeEvents([]protocol.Event{{Kind: eventKey, Code: code, Value: 1}, {Kind: eventKey, Code: code, Value: 0}})[1:]
}

func TestKeysGoToTheActiveDevice(t *testing.T) {
	const keyA, usageA = 30, 4
	c, sent := setup()
	c.message(protocol.Events, press(keyA))
	if len(sent[0].reports(keyboardID)) != 0 {
		t.Fatal("a key arrived before switching")
	}
	for number := range byte(2) {
		c.message(protocol.Active, []byte{number + 1})
		sent[0].reports(keyboardID)
		sent[1].reports(keyboardID)
		c.message(protocol.Events, press(keyA))
		got, other := sent[number].reports(keyboardID), sent[1-number].reports(keyboardID)
		if len(got) != 2 || got[0][2] != usageA || got[1][2] != 0 || len(other) != 0 {
			t.Fatalf("device %d: got %v, the other got %v", number+1, got, other)
		}
	}
	c.message(protocol.PC, nil)
	if got := sent[1].reports(keyboardID); len(got) != 1 || !bytes.Equal(got[0], make([]byte, 8)) {
		t.Fatalf("keys were not released: %v", got)
	}
	c.message(protocol.Shortcut, []byte{keyQ, 0})
	if c.running() {
		t.Fatal("Right Ctrl + Q did not quit")
	}
}

func TestMouse(t *testing.T) {
	c, sent := setup()
	c.onDevice = true
	c.handle([]protocol.Event{{Kind: eventRelative, Code: 0, Value: 5}, {Kind: eventRelative, Code: 1, Value: -3},
		{Kind: eventKey, Code: buttonLeft, Value: 1}, {Kind: eventRelative, Code: 8, Value: -1}})
	got := sent[0].reports(mouseID)
	want := [][]byte{{0, 5, 0, 0xfd, 0xff, 0, 0}, {1, 0, 0, 0, 0, 0, 0}, {1, 0, 0, 0, 0, 0xff, 0}}
	if !slices.EqualFunc(got, want, bytes.Equal) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestReadMessage(t *testing.T) {
	near, far := net.Pipe()
	p := &phone{conn: near}
	p.start()
	go far.Write([]byte{1, 0, 0, 0, 0, 0, 0, 0, 9, 2, 0, 1, 0, 1, 7, 0, 0, 0, 0, 2, 'h', 'i', 99})
	for _, want := range []string{"", "", "hi"} {
		if text, err := p.next(); err != nil || string(text) != want {
			t.Fatalf("got %q, %v, want %q", text, err, want)
		}
	}
	if _, err := p.next(); err == nil {
		t.Fatal("unknown message accepted")
	}
}
