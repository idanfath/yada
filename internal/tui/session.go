package tui

import (
	"errors"
	"fmt"
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode"

	"github.com/charmbracelet/x/ansi"
)

const (
	maxLines   = 500
	maxEnded   = 10
	settleTime = 4 * time.Second
	stopTime   = 8 * time.Second
)

type phase int

const (
	waiting phase = iota
	running
	stopping
	ended
)

type line struct {
	at   time.Time
	text string
}

type session struct {
	id       int
	action   string
	devices  []string
	args     []string
	phase    phase
	from     time.Time
	until    time.Time
	lines    []line
	failed   bool
	reported bool
	partial  string
	process  *exec.Cmd
	stopped  chan struct{}
}

func (s *session) on(device string) bool { return slices.Contains(s.devices, device) }
func (s *session) title() string         { return s.action + " on " + strings.Join(s.devices, ", ") }
func (s *session) command() []string {
	return append([]string{s.action, strings.Join(s.devices, ",")}, s.args...)
}

func (s *session) usesCamera() bool { return s.action == "webcam" || s.action == "camera" }
func (s *session) usesMic() bool {
	return s.action == "mic" || s.action == "webcam" && slices.Contains(s.args, "--mic")
}

func (s *session) reason() string {
	for _, l := range slices.Backward(s.lines) {
		if text, ok := strings.CutPrefix(l.text, "yada: "); ok {
			return text
		}
	}
	for _, l := range slices.Backward(s.lines) {
		if text, ok := strings.CutPrefix(l.text, "ERROR: "); ok {
			return text
		}
	}
	if len(s.lines) > 0 {
		return s.lines[len(s.lines)-1].text
	}
	return "no output"
}

type sessions struct {
	lock     sync.Mutex
	list     []*session
	next     int
	closed   bool
	group    sync.WaitGroup
	spawn    chan func()
	command  func(args []string) *exec.Cmd
	changed  func()
	settling map[string]time.Time
	settle   time.Duration
}

func newSessions(command func(args []string) *exec.Cmd, changed func()) *sessions {
	m := &sessions{command: command, changed: changed, spawn: make(chan func()), settling: map[string]time.Time{}, settle: settleTime}
	go func() {
		runtime.LockOSThread()
		for start := range m.spawn {
			start()
		}
		runtime.UnlockOSThread()
	}()
	return m
}

func (m *sessions) conflict(s *session) error {
	for _, other := range m.list {
		if other.phase == ended {
			continue
		}
		if s.action == "control" && other.action == "control" {
			return errors.New("control is already running, stop it first")
		}
		for _, device := range s.devices {
			if !other.on(device) {
				continue
			}
			switch {
			case s.action == other.action:
				return fmt.Errorf("%s is already running on %s", s.action, device)
			case s.usesCamera() && other.usesCamera():
				return fmt.Errorf("%s already uses the camera of %s", other.action, device)
			case s.usesMic() && other.usesMic():
				return fmt.Errorf("%s already uses the microphone of %s", other.action, device)
			}
		}
	}
	return nil
}

func (m *sessions) start(action string, devices, args []string) error {
	m.lock.Lock()
	defer m.lock.Unlock()
	if m.closed {
		return errors.New("yada is closing")
	}
	m.next++
	s := &session{id: m.next, action: action, devices: devices, args: args, from: time.Now(), stopped: make(chan struct{})}
	if err := m.conflict(s); err != nil {
		return err
	}
	begin := time.Now()
	for _, device := range devices {
		if free := m.settling[device]; free.After(begin) {
			begin = free
		}
	}
	for _, device := range devices {
		m.settling[device] = begin.Add(m.settle)
	}
	m.list = append(m.list, s)
	m.group.Go(func() { m.run(s, time.Until(begin)) })
	return nil
}

func (m *sessions) run(s *session, delay time.Duration) {
	select {
	case <-s.stopped:
		m.end(s, nil)
		return
	case <-time.After(delay):
	}

	started := make(chan error)
	m.spawn <- func() {
		m.lock.Lock()
		if s.phase != waiting {
			m.lock.Unlock()
			started <- nil
			return
		}
		cmd := m.command(s.command())
		cmd.Stdout, cmd.Stderr = &output{m, s}, nil
		cmd.Stderr = cmd.Stdout
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true, Pdeathsig: syscall.SIGTERM}
		cmd.WaitDelay = 2 * time.Second
		err := cmd.Start()
		if err == nil {
			s.process, s.phase, s.from = cmd, running, time.Now()
		}
		m.lock.Unlock()
		started <- err
	}
	err := <-started
	m.changed()
	if err == nil && s.process != nil {
		finished := make(chan struct{})
		go func() {
			select {
			case <-finished:
				return
			case <-s.stopped:
			}
			select {
			case <-finished:
			case <-time.After(stopTime):
				syscall.Kill(-s.process.Process.Pid, syscall.SIGKILL)
			}
		}()
		err = s.process.Wait()
		close(finished)
	}
	m.end(s, err)
}

func (m *sessions) end(s *session, err error) {
	m.lock.Lock()
	s.flush()
	s.failed = err != nil && s.phase != stopping
	if s.failed && len(s.lines) == 0 {
		s.add(err.Error())
	}
	s.phase, s.until = ended, time.Now()
	old := 0
	for _, other := range m.list {
		if other.phase == ended {
			old++
		}
	}
	m.list = slices.DeleteFunc(m.list, func(other *session) bool {
		if other.phase == ended && old > maxEnded {
			old--
			return true
		}
		return false
	})
	m.lock.Unlock()
	m.changed()
}

func (m *sessions) stop(id int) {
	m.lock.Lock()
	defer m.lock.Unlock()
	for _, s := range m.list {
		if s.id == id {
			s.halt()
		}
	}
}

func (s *session) halt() {
	if s.phase == stopping || s.phase == ended {
		return
	}
	s.phase = stopping
	close(s.stopped)
	if s.process != nil {
		s.process.Process.Signal(syscall.SIGTERM)
	}
}

func (m *sessions) stopAll() {
	m.lock.Lock()
	m.closed = true
	for _, s := range m.list {
		s.halt()
	}
	m.lock.Unlock()
}

func (m *sessions) close() {
	m.stopAll()
	m.group.Wait()
}

func (m *sessions) snapshot() []session {
	m.lock.Lock()
	defer m.lock.Unlock()
	out := make([]session, len(m.list))
	for i, s := range m.list {
		out[i] = *s
		out[i].lines = slices.Clone(s.lines)
	}
	return out
}

func (s *session) add(text string) {
	text = strings.TrimSpace(clean(text))
	if text == "" {
		return
	}
	s.lines = append(s.lines, line{time.Now(), text})
	if len(s.lines) > maxLines {
		s.lines = slices.Delete(s.lines, 0, len(s.lines)-maxLines)
	}
}

func (s *session) flush() {
	s.add(s.partial)
	s.partial = ""
}

type output struct {
	manager *sessions
	session *session
}

func (o *output) Write(data []byte) (int, error) {
	o.manager.lock.Lock()
	parts := strings.FieldsFunc(o.session.partial+string(data)+"\x00", func(r rune) bool { return r == '\n' || r == '\r' })
	for _, part := range parts[:len(parts)-1] {
		o.session.add(part)
	}
	o.session.partial = strings.TrimSuffix(parts[len(parts)-1], "\x00")
	if len(o.session.partial) > 4096 {
		o.session.flush()
	}
	o.manager.lock.Unlock()
	o.manager.changed()
	return len(data), nil
}

func clean(text string) string {
	return strings.Map(func(r rune) rune {
		if r == '\t' {
			return ' '
		}
		if !unicode.IsPrint(r) {
			return -1
		}
		return r
	}, ansi.Strip(text))
}
