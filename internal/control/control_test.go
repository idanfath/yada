package control

import (
	"bytes"
	"errors"
	"net"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"yada/internal/config"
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

func (r *recorder) take() [][]byte {
	r.lock.Lock()
	defer r.lock.Unlock()
	sent := r.sent
	r.sent = nil
	return sent
}

type fakeInput struct {
	grabbed, pressed bool
	refuse           error
}

func (f *fakeInput) read([]byte) ([]inputEvent, error) { return nil, errors.New("unused") }
func (f *fakeInput) held() (bool, error)               { return f.pressed, nil }
func (f *fakeInput) close()                            {}
func (f *fakeInput) grab(on bool) error {
	if on && f.refuse != nil {
		return f.refuse
	}
	f.grabbed = on
	return nil
}

type silent struct{}

func (silent) Show(string, string, time.Duration) {}

func setup() (*controller, *fakeInput, []*recorder) {
	recorders := []*recorder{{}, {}}
	c := &controller{label: silent{}, screen: &screen{}, actions: make(chan func(), 64), done: make(chan struct{})}
	for i, name := range []string{"tab", "fold"} {
		c.devices = append(c.devices, &device{Device: config.Device{Name: name}, number: i + 1, phone: &phone{conn: recorders[i]}})
	}
	c.current = c.devices[0]
	in := &fakeInput{}
	c.inputs = []input{in}
	return c, in, recorders
}

func press(code uint16) []inputEvent {
	return []inputEvent{{eventKey, code, 1}, {eventKey, code, 0}}
}

func with(code uint16) []inputEvent {
	return slices.Concat([]inputEvent{{eventKey, keyRightControl, 1}}, press(code), []inputEvent{{eventKey, keyRightControl, 0}})
}

func reports(sent [][]byte, id byte) [][]byte {
	var found [][]byte
	for _, message := range sent {
		if message[0] == sendUHIDInput && message[2] == id {
			found = append(found, message[5:])
		}
	}
	return found
}

func TestSwitching(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, in, sent := setup()
		c.handle(press(keyA))
		if len(sent[0].take())+len(sent[1].take()) != 0 {
			t.Fatal("keys typed on the PC reached a device")
		}

		in.pressed = true
		c.pending = true
		c.toDevice()
		if c.onDevice || in.grabbed {
			t.Fatal("switched while a key was held")
		}
		in.pressed = false
		c.toDevice()
		if !c.onDevice || !in.grabbed {
			t.Fatal("did not switch")
		}

		sent[0].take()
		c.handle(press(keyA))
		got := reports(sent[0].take(), keyboardID)
		if len(got) != 2 || got[0][2] != 4 || got[1][2] != 0 || len(sent[1].take()) != 0 {
			t.Fatalf("wrong key reports %v", got)
		}

		c.handle(with(3))
		sent[0].take()
		sent[1].take()
		c.handle(press(keyA))
		if c.current != c.devices[1] || len(sent[0].take()) != 0 || len(reports(sent[1].take(), keyboardID)) != 2 {
			t.Fatal("Right Ctrl + 2 did not move to the second device")
		}

		c.handle(with(11))
		if c.onDevice || in.grabbed {
			t.Fatal("Right Ctrl + 0 did not give the input back")
		}
		c.handle(press(keyRightControl))
		if !c.pending || c.current != c.devices[1] {
			t.Fatal("a tap must go back to the last device")
		}
		c.toDevice()
		c.handle(with(keyQ))
		if c.running() {
			t.Fatal("Right Ctrl + Q did not quit")
		}
	})
}

func TestMouse(t *testing.T) {
	c, _, sent := setup()
	c.onDevice = true
	c.handle([]inputEvent{{eventRelative, 0, 5}, {eventRelative, 1, -3}, {eventKey, buttonLeft, 1}, {eventRelative, 8, -1}})
	got := reports(sent[0].take(), mouseID)
	want := [][]byte{{0, 5, 0, 0xfd, 0xff, 0, 0}, {1, 0, 0, 0, 0, 0, 0}, {1, 0, 0, 0, 0, 0xff, 0}}
	if !slices.EqualFunc(got, want, bytes.Equal) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestRefusedGrabFreesEverything(t *testing.T) {
	c, in, _ := setup()
	refused := &fakeInput{refuse: errors.New("busy")}
	c.inputs = append(c.inputs, refused)
	c.toDevice()
	if c.onDevice || in.grabbed || c.pending {
		t.Fatal("still holding the keyboard after a refused grab")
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
