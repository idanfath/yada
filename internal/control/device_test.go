package control

import (
	"bufio"
	"io"
	"net"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"yada/internal/adb"
	"yada/internal/config"
	"yada/internal/protocol"
)

type watcher struct {
	lock  sync.Mutex
	lines []string
}

func watch(t *testing.T, serial string) *watcher {
	w := &watcher{}
	cmd := exec.Command("adb", "-s", serial, "shell", "-tt", "getevent -l")
	hold, _ := cmd.StdinPipe()
	out, _ := cmd.StdoutPipe()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { hold.Close(); cmd.Process.Kill(); cmd.Wait() })
	go func() {
		for lines := bufio.NewScanner(out); lines.Scan(); {
			w.lock.Lock()
			w.lines = append(w.lines, lines.Text())
			w.lock.Unlock()
		}
	}()
	return w
}

func (w *watcher) saw(text string) bool {
	w.lock.Lock()
	defer w.lock.Unlock()
	found := slices.ContainsFunc(w.lines, func(line string) bool { return strings.Contains(line, text) })
	w.lines = nil
	return found
}

func TestOnDevices(t *testing.T) {
	names := os.Getenv("YADA_TEST_DEVICES")
	if names == "" {
		t.Skip("set YADA_TEST_DEVICES=tab,fold to test on real devices")
	}
	c, err := config.Load(config.DefaultPath())
	if err != nil {
		t.Fatal(err)
	}
	saved := pcClipboard()
	defer func() {
		if saved != nil {
			setPCClipboard(saved)
		}
	}()

	var devices []*device
	var watchers []*watcher
	for i, name := range strings.Split(names, ",") {
		target, err := c.Device(name)
		if err != nil {
			t.Fatal(err)
		}
		p, err := connect(c, target)
		if err != nil {
			t.Fatal(err)
		}
		devices = append(devices, &device{Device: target, number: i + 1, phone: p})
		watchers = append(watchers, watch(t, p.serial))
	}
	if len(devices) != 2 {
		t.Fatal("needs two devices")
	}

	near, far := net.Pipe()
	go io.Copy(io.Discard, far)
	ctl := newController(c, devices, near, silent{}, &screen{})
	finished := make(chan struct{})
	go func() { ctl.loop(); close(finished) }()
	do := func(kind byte, payload ...byte) {
		far.Write(append([]byte{kind}, payload...))
		time.Sleep(400 * time.Millisecond)
	}
	typing := func(step string, want ...bool) {
		t.Helper()
		for _, w := range watchers {
			w.saw("")
		}
		do(protocol.Events, press(42)...)
		for i, w := range watchers {
			if got := w.saw("SHIFT"); got != want[i] {
				t.Errorf("%s: %s saw the key: %v, want %v", step, devices[i].Name, got, want[i])
			}
		}
	}

	time.Sleep(time.Second)
	typing("on the PC", false, false)
	do(protocol.Active, 1)
	typing("first device", true, false)
	do(protocol.Active, 2)
	typing("second device", false, true)

	setPCClipboard([]byte("yada-test"))
	do(protocol.Active, 1)
	time.Sleep(300 * time.Millisecond)
	typing("back to the first device", true, false)
	copied := make(chan string)
	ctl.post(func() { copied <- string(devices[0].clipboard) })
	if text := <-copied; text != "yada-test" {
		t.Errorf("clipboard sent to the device: %q", text)
	}

	do(protocol.PC)
	typing("back to the PC", false, false)
	do(protocol.Active, 1)

	do(protocol.Events, press(115)...)
	if !watchers[0].saw("VOLUMEUP") {
		t.Error("volume key did not arrive")
	}
	do(protocol.Events, press(114)...)

	old := make(chan *phone)
	ctl.post(func() { old <- devices[1].phone })
	dropped := <-old
	adb.Run(dropped.serial, "shell", "pkill -f [c]om.genymobile.scrcpy.Server")
	time.Sleep(300 * time.Millisecond)
	typing("second device lost", true, false)
	time.Sleep(4 * time.Second)
	do(protocol.Active, 2)
	typing("second device back", false, true)

	do(protocol.Shortcut, keyQ, 0)
	select {
	case <-finished:
	case <-time.After(time.Second):
		t.Fatal("Right Ctrl + Q did not stop the loop")
	}
	start := time.Now()
	ctl.close()
	t.Logf("closed in %v", time.Since(start))
}
