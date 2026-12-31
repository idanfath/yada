package tui

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"yada/internal/adb"
	"yada/internal/config"
)

const example = `tab   PAD
fold  FOLD*
mi9   MI
*     mirror,use     default  --window-max=1200x800
tab   webcam         default  --front --rotate=90
tab   mirror         --fast   -m 1024
@wifi Home
`

const obedient = `echo "started $*"; trap 'echo bye; exit 0' TERM; while :; do sleep 0.02; done`

func newTest(t *testing.T, script string) *model {
	t.Helper()
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	file := filepath.Join(t.TempDir(), "devices")
	if err := os.WriteFile(file, []byte(example), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := config.Load(file)
	if err != nil {
		t.Fatal(err)
	}
	s := newSessions(func(args []string) *exec.Cmd {
		return exec.Command("sh", append([]string{"-c", script, "sh"}, args...)...)
	}, func() {})
	s.settle = 0
	t.Cleanup(s.close)
	m := newModel(c, s)
	m.entries = []adb.Entry{{Serial: "1.2.3.4:40000", State: "device", Model: "PAD", Kind: adb.WiFi}, {Serial: "X", State: "device", Model: "FOLD4", Kind: adb.USB}}
	m.checked = true
	return m
}

func press(m *model, keys ...string) {
	for _, key := range keys {
		m.queued = nil
		text := ""
		if len(key) == 1 {
			text = key
		}
		m.key(key, text)
		m.clamp()
	}
}

func plain(m *model) string { return ansi.Strip(m.draw()) }

func until(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for range 300 {
		if ok() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out: %s", what)
}

func contains(t *testing.T, m *model, parts ...string) {
	t.Helper()
	screen := plain(m)
	for _, part := range parts {
		if !strings.Contains(screen, part) {
			t.Errorf("%q is missing:\n%s", part, screen)
		}
	}
}

func first(m *model) session {
	if all := m.sessions.snapshot(); len(all) > 0 {
		return all[0]
	}
	return session{phase: ended}
}

func TestOptions(t *testing.T) {
	m := newTest(t, obedient)
	tab := optionsFor(m.config, cell{"tab", "webcam"})
	fold := optionsFor(m.config, cell{"fold", "webcam"})
	if got := arguments(tab, nil); got != nil {
		t.Errorf("defaults must add nothing, got %v", got)
	}
	chosen := selection{"Camera": 0, "Rotate": 1, "Microphone": 1}
	if got := arguments(tab, chosen); !slices.Equal(got, []string{"--back", "--mic"}) {
		t.Errorf("tab: got %v", got)
	}
	if got := arguments(fold, chosen); !slices.Equal(got, []string{"--rotate=90", "--mic"}) {
		t.Errorf("fold: got %v", got)
	}
	if got := arguments(optionsFor(m.config, cell{"tab", "mirror"}), selection{"--fast": 1, "Sound": 1}); !slices.Equal(got, []string{"--no-audio", "--fast"}) {
		t.Errorf("mirror: got %v", got)
	}
}

func TestOptionsShowConfigValues(t *testing.T) {
	file := filepath.Join(t.TempDir(), "devices")
	text := "tab PAD\ntab webcam default --zoom=1.3 --crop=4:3\n"
	if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := config.Load(file)
	if err != nil {
		t.Fatal(err)
	}
	options := optionsFor(c, cell{"tab", "webcam"})
	shown := map[string]string{}
	for _, o := range options {
		shown[o.label] = o.choices[o.initial].label
	}
	if shown["Zoom"] != "1.3" || shown["Crop"] != "4:3" || shown["Rotate"] != "0" {
		t.Errorf("got %v", shown)
	}
	if got := arguments(options, selection{"Zoom": 0, "Crop": 0}); !slices.Equal(got, []string{"--crop=off", "--zoom=1"}) {
		t.Errorf("got %v", got)
	}
}

func TestStartAndStop(t *testing.T) {
	m := newTest(t, obedient)
	contains(t, m, "2 of 3 connected", "encrypted", "USB", "offline", "$ yada mirror tab")
	press(m, "tab", "right", "enter")
	until(t, "running", func() bool { return len(first(m).lines) == 1 })
	if got := first(m).lines[0].text; got != "started mirror tab --no-audio" {
		t.Errorf("got %q", got)
	}
	contains(t, m, "● 00:0", "$ yada mirror tab --no-audio", "Enter stop")
	press(m, "tab")
	if m.editing {
		t.Error("the options of a running command must be locked")
	}
	press(m, "enter")
	until(t, "stopped", func() bool { return first(m).phase == ended })
	if s := first(m); s.failed || s.lines[len(s.lines)-1].text != "bye" {
		t.Errorf("not a clean stop: %+v", s)
	}
}

func TestMarkedDevices(t *testing.T) {
	m := newTest(t, obedient)
	press(m, "space", "down", "space", "up", "right", "right", "enter")
	until(t, "control", func() bool { return len(first(m).lines) == 1 })
	if got := first(m).lines[0].text; got != "started control tab,fold" {
		t.Errorf("got %q", got)
	}
	press(m, "down", "enter")
	until(t, "stopped", func() bool { return first(m).phase == ended })
	press(m, "right", "space", "up", "space", "enter")
	if n := len(m.sessions.snapshot()); n != 3 {
		t.Errorf("webcam on two devices must be two sessions, got %d in all", n)
	}
	press(m, "right", "enter")
	contains(t, m, "webcam already uses the camera of tab")
}

func TestRefusesOffline(t *testing.T) {
	m := newTest(t, obedient)
	press(m, "down", "down", "enter")
	contains(t, m, "mi9 is not connected, press r to reconnect")
	if len(m.sessions.snapshot()) != 0 {
		t.Error("nothing must start")
	}
}

func TestReportsFailure(t *testing.T) {
	m := newTest(t, `printf 'INFO: x\nyada: \033[31mbroken\033[0m cable\n  Plug it in\n' >&2; exit 1`)
	press(m, "enter")
	until(t, "ended", func() bool { return first(m).phase == ended })
	m.Update(sessionMsg{})
	contains(t, m, "mirror on tab stopped: broken cable")
	press(m, "l")
	contains(t, m, "failed after", "Plug it in")
	m.Update(sessionMsg{})
	if m.note != "" {
		t.Error("a failure must be reported once")
	}
}

func TestQuitStopsEverything(t *testing.T) {
	m := newTest(t, obedient)
	press(m, "enter", "down", "enter")
	until(t, "running", func() bool {
		all := m.sessions.snapshot()
		return len(all[0].lines) == 1 && len(all[1].lines) == 1
	})
	press(m, "q")
	contains(t, m, "Quit yada", "This stops mirror on tab and mirror on fold")
	press(m, "n")
	if m.asking != nil || first(m).phase != running {
		t.Error("n must change nothing")
	}
	press(m, "q", "y")
	until(t, "quit", func() bool {
		_, cmd := m.Update(sessionMsg{})
		if cmd == nil {
			return false
		}
		_, quit := cmd().(tea.QuitMsg)
		return quit
	})
	if m.sessions.start("mirror", []string{"tab"}, nil) == nil {
		t.Error("nothing may start while closing")
	}
}

func TestSettlesBetweenStarts(t *testing.T) {
	m := newTest(t, obedient)
	m.sessions.settle = 200 * time.Millisecond
	press(m, "enter", "right", "right", "right", "enter")
	until(t, "first", func() bool { return first(m).phase == running })
	if second := m.sessions.snapshot()[1]; second.phase != waiting {
		t.Error("the second start on a device must wait")
	}
	until(t, "second", func() bool { return m.sessions.snapshot()[1].phase == running })
}

func TestQuestions(t *testing.T) {
	m := newTest(t, obedient)
	m.Update(untrustedMsg{"Cafe", nil})
	m.Update(untrustedMsg{"Cafe", nil})
	contains(t, m, "The network Cafe is not trusted yet", "y trust it")
	if len(m.waiting) != 0 {
		t.Error("the same question must not wait twice")
	}
	press(m, "enter")
	if m.asking == nil {
		t.Error("Enter must not accept")
	}
	press(m, "y")
	m.queued[0]()
	if c, _ := config.Load(m.config.Path); !c.Trusts("Cafe") {
		t.Error("the network must be saved")
	}
	m.Update(unknownMsg{"Pixel_8"})
	press(m, "p", "x", "y", "backspace")
	contains(t, m, "New device Pixel_8", "› px")
	press(m, "esc")
	if m.asking != nil {
		t.Error("Esc must cancel")
	}
}

func TestSettings(t *testing.T) {
	m := newTest(t, obedient)
	m.network = "Cafe"
	press(m, "s")
	contains(t, m, "Encrypt Wi-Fi", "Home", "+ trust Cafe", "FOLD*", "--fast tab: mirror", "-m 1024")
	press(m, "down", "d")
	contains(t, m, "Stop trusting Home")
	press(m, "n", "up", "right")
	m.queued[0]()
	if c, _ := config.Load(m.config.Path); !c.Encrypt {
		t.Error("encryption must be saved")
	}
}

func TestEverySizeDraws(t *testing.T) {
	m := newTest(t, obedient)
	for _, name := range []string{"a-very-long-name-1", "b", "c", "d", "e", "f", "g", "h", "i", "j", "k", "l", "m", "n"} {
		m.config.Devices = append(m.config.Devices, config.Device{Name: name, Model: name})
	}
	for _, page := range []page{home, logs, settings} {
		for _, asking := range []*question{nil, {title: "Title", text: "Text", yes: "yes", no: "no"}} {
			for width := 60; width < 130; width += 23 {
				for height := 10; height < 50; height += 5 {
					for _, device := range []int{0, 3, len(m.config.Devices) - 1} {
						m.page, m.asking, m.width, m.height, m.device, m.setting = page, asking, width, height, device, device
						m.clamp()
						text := plain(m)
						if height >= minHeight && width >= minWidth && !strings.Contains(text, "yada") {
							t.Fatalf("no header at %dx%d", width, height)
						}
						foot := "quit"
						if page != home {
							foot = "back"
						}
						if asking != nil {
							foot = "n no"
						}
						if height >= minHeight && width >= minWidth && !strings.Contains(text, foot) {
							t.Fatalf("no %q at %dx%d, page %d:\n%s", foot, width, height, page, text)
						}
						for _, l := range strings.Split(text, "\n") {
							if ansi.StringWidth(l) > width && width >= minWidth {
								t.Fatalf("too wide at %d: %q", width, l)
							}
						}
					}
				}
			}
		}
	}
}

func TestMouse(t *testing.T) {
	m := newTest(t, obedient)
	m.width, m.height = 100, 30
	m.draw()
	x := m.frame.margin + gridLeft + 3*(maxWidth-gridLeft)/6 + 2
	m.Update(tea.MouseClickMsg{X: x, Y: 5, Button: tea.MouseLeft})
	if at := m.current(); at != (cell{"fold", "webcam"}) {
		t.Errorf("got %v", at)
	}
	m.draw()
	m.Update(tea.MouseClickMsg{X: x, Y: 5, Button: tea.MouseLeft})
	if len(m.sessions.snapshot()) != 1 {
		t.Error("a click on the selected cell must start it")
	}
}
