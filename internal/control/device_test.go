package control

import (
	"bufio"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"yada/internal/adb"
	"yada/internal/config"
)

func TestMain(m *testing.M) {
	if len(os.Args) > 1 && (os.Args[1] == HelperCommand || os.Args[1] == ServeCommand) {
		run := Serve
		if os.Args[1] == HelperCommand {
			run = func() error { return Helper(os.Args[2]) }
		}
		if err := run(); err != nil {
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

type scriptedInput struct {
	fakeInput
	events chan []inputEvent
}

func (s *scriptedInput) read([]byte) ([]inputEvent, error) {
	events, ok := <-s.events
	if !ok {
		return nil, io.EOF
	}
	return events, nil
}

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
		p, err := connect(target)
		if err != nil {
			t.Fatal(err)
		}
		devices = append(devices, &device{Device: target, number: i + 1, phone: p})
		watchers = append(watchers, watch(t, p.serial))
	}
	if len(devices) != 2 {
		t.Fatal("needs two devices")
	}

	in := &scriptedInput{events: make(chan []inputEvent)}
	ctl := newController(devices, silent{}, &screen{})
	ctl.addInput(in)
	finished := make(chan struct{})
	go func() { ctl.loop(); close(finished) }()

	do := func(events []inputEvent) {
		in.events <- events
		time.Sleep(400 * time.Millisecond)
	}
	typing := func(step string, want ...bool) {
		t.Helper()
		for _, w := range watchers {
			w.saw("")
		}
		do(press(42))
		for i, w := range watchers {
			if got := w.saw("SHIFT"); got != want[i] {
				t.Errorf("%s: %s saw the key: %v, want %v", step, devices[i].Name, got, want[i])
			}
		}
	}

	time.Sleep(time.Second)
	typing("start", true, false)
	do(with(3))
	typing("Right Ctrl + 2", false, true)

	setPCClipboard([]byte("yada-test"))
	do(with(2))
	time.Sleep(300 * time.Millisecond)
	typing("Right Ctrl + 1", true, false)
	copied := make(chan string)
	ctl.post(func() { copied <- string(devices[0].clipboard) })
	if text := <-copied; text != "yada-test" {
		t.Errorf("clipboard sent to the device: %q", text)
	}

	do(with(11))
	typing("Right Ctrl + 0", false, false)
	do(press(keyRightControl))
	typing("tap", true, false)

	do(press(keyVolumeUp))
	if !watchers[0].saw("VOLUMEUP") {
		t.Error("volume key did not arrive")
	}
	do(press(114))

	old := make(chan *phone)
	ctl.post(func() { old <- devices[1].phone })
	dropped := <-old
	adb.Run(dropped.serial, "shell", "pkill -f [c]om.genymobile.scrcpy.Server")
	time.Sleep(300 * time.Millisecond)
	typing("second device lost", true, false)
	time.Sleep(4 * time.Second)
	do(with(3))
	typing("second device back", false, true)

	do(with(keyQ))
	select {
	case <-finished:
	case <-time.After(time.Second):
		t.Fatal("Right Ctrl + Q did not stop the loop")
	}
	start := time.Now()
	ctl.close()
	t.Logf("closed in %v", time.Since(start))
}

func TestRealInputs(t *testing.T) {
	if os.Getenv("YADA_TEST_INPUTS") == "" {
		t.Skip("set YADA_TEST_INPUTS=1 to test the sudo helper")
	}
	helper, err := startHelper()
	if err != nil {
		t.Fatal(err)
	}
	defer helper.Close()
	for {
		in, err := receiveInput(helper)
		if err != nil {
			t.Fatal(err)
		}
		if in == nil {
			return
		}
		_, held := in.held()
		grabbed, freed := in.grab(true), in.grab(false)
		t.Logf("%s: held %v, grab %v, ungrab %v", in.name, held, grabbed, freed)
		if held != nil || grabbed != nil || freed != nil {
			t.Error("the device can't be used")
		}
		in.close()
	}
}
