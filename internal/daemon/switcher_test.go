package daemon

import (
	"bytes"
	"errors"
	"net"
	"os"
	"slices"
	"testing"
	"time"

	"yada/internal/protocol"
)

type recorder struct {
	net.Conn
	sent [][]byte
}

func (r *recorder) Write(data []byte) (int, error) {
	r.sent = append(r.sent, bytes.Clone(data))
	return len(data), nil
}
func (r *recorder) SetWriteDeadline(time.Time) error { return nil }

func (r *recorder) take() string {
	kinds := ""
	for _, message := range r.sent {
		kinds += string(message[0])
		if message[0] == protocol.Active || message[0] == protocol.Unavailable {
			kinds += string('0' + message[1])
		}
	}
	r.sent = nil
	return kinds
}

type fakeInput struct {
	grabbed, pressed bool
	refuse           error
}

func (f *fakeInput) read([]byte) ([]protocol.Event, error) { return nil, errors.New("unused") }
func (f *fakeInput) held() (bool, error)                   { return f.pressed, nil }
func (f *fakeInput) close()                                {}
func (f *fakeInput) grab(on bool) error {
	if on && f.refuse != nil {
		return f.refuse
	}
	f.grabbed = on
	return nil
}

func start() (*switcher, *fakeInput, *recorder) {
	conn, in := &recorder{}, &fakeInput{}
	s := newSwitcher(conn, 2)
	s.inputs = []input{in}
	s.setConnected(0b11)
	return s, in, conn
}

func press(code uint16) []protocol.Event {
	return []protocol.Event{{Kind: eventKey, Code: code, Value: 1}, {Kind: eventKey, Code: code, Value: 0}}
}

func with(code uint16) []protocol.Event {
	keys := press(keyRightControl)
	return slices.Concat(keys[:1], press(code), keys[1:])
}

func expect(t *testing.T, step string, conn *recorder, want string) {
	t.Helper()
	if got := conn.take(); got != want {
		t.Errorf("%s: sent %q, want %q", step, got, want)
	}
}

func TestNothingLeavesWhileOnThePC(t *testing.T) {
	s, in, conn := start()
	s.handle(press(keyA))
	s.handle([]protocol.Event{{Kind: eventRelative, Code: 0, Value: 5}})
	s.handle(with(keyA))
	expect(t, "typing on the PC", conn, "")
	if in.grabbed || s.onDevice || s.pending {
		t.Error("took the keyboard without Right Ctrl")
	}
}

func TestSwitching(t *testing.T) {
	s, in, conn := start()
	in.pressed = true
	s.handle(press(keyRightControl))
	s.toDevice()
	expect(t, "a key is still held", conn, "")
	in.pressed = false
	s.toDevice()
	expect(t, "tap", conn, "A1")
	if !in.grabbed {
		t.Error("not grabbed")
	}
	s.handle(press(keyA))
	expect(t, "typing on a device", conn, "E")
	s.handle(with(3))
	expect(t, "Right Ctrl + 2", conn, "A2E")
	s.handle(with(16))
	expect(t, "Right Ctrl + Q", conn, "SE")
	s.handle(with(5))
	expect(t, "unknown number", conn, "E")
	s.handle(with(11))
	expect(t, "Right Ctrl + 0", conn, "P")
	if in.grabbed {
		t.Error("still grabbed on the PC")
	}
	s.handle(press(keyRightControl))
	s.toDevice()
	expect(t, "back to the last device", conn, "A2")
}

func TestLostDevice(t *testing.T) {
	s, in, conn := start()
	s.handle(press(keyRightControl))
	s.toDevice()
	conn.take()
	s.setConnected(0b01)
	expect(t, "another device is lost", conn, "")
	s.setConnected(0b10)
	expect(t, "the current device is lost", conn, "P")
	if in.grabbed {
		t.Error("still grabbed")
	}
	s.handle(press(keyRightControl))
	s.toDevice()
	expect(t, "switching to a lost device", conn, "U1")
}

func TestRefusedGrabFreesEverything(t *testing.T) {
	s, in, conn := start()
	s.inputs = append(s.inputs, &fakeInput{refuse: errors.New("busy")})
	s.handle(press(keyRightControl))
	s.toDevice()
	expect(t, "refused", conn, "F")
	if in.grabbed || s.onDevice || s.pending {
		t.Error("still holding the keyboard")
	}
}

func TestModuleArguments(t *testing.T) {
	got, err := moduleArguments([]string{"tab", "fold"})
	want := []string{"v4l2loopback", "devices=2", "exclusive_caps=1,1", "card_label=Phone camera (tab),Phone camera (fold)"}
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("got %q, %v", got, err)
	}
	for _, names := range [][]string{nil, {"a b"}, {"a,b"}, {"a\n"}, {`a" x=1`}, make([]string, 9)} {
		if _, err := moduleArguments(names); err == nil {
			t.Errorf("%q must be refused", names)
		}
	}
}

func TestRealInputs(t *testing.T) {
	if os.Getenv("YADA_TEST_INPUTS") == "" {
		t.Skip("set YADA_TEST_INPUTS=1 as root to grab and free the real keyboard")
	}
	nodes := findInputs()
	if len(nodes) == 0 {
		t.Fatal("no inputs")
	}
	for node, name := range nodes {
		in, err := openInput(node, name)
		if err != nil {
			t.Fatal(err)
		}
		_, held := in.held()
		grabbed, freed := in.grab(true), in.grab(false)
		if held != nil || grabbed != nil || freed != nil {
			t.Errorf("%s: held %v, grab %v, free %v", name, held, grabbed, freed)
		}
		in.close()
	}
	t.Logf("%d inputs", len(nodes))
}
