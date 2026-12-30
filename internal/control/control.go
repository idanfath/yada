package control

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"os"
	"slices"
	"sync"
	"time"

	"yada/internal/config"
	"yada/internal/ui"
)

const (
	colorIdle   = "#444444"
	colorError  = "#b3261e"
	watchdog    = 5 * time.Second
	releasePoll = 20 * time.Millisecond
	retryDelay  = 2 * time.Second
)

var colors = []string{"#2f6fed", "#c2561f", "#2a8a50", "#8a45b8"}

type input interface {
	read(buffer []byte) ([]inputEvent, error)
	grab(on bool) error
	held() (bool, error)
	close()
}

func (d *inputDevice) close() { d.file.Close() }

type label interface {
	Show(color, text string, duration time.Duration)
}

type device struct {
	config.Device
	number    int
	color     string
	phone     *phone
	clipboard []byte
}

func (d *device) title() string { return fmt.Sprintf("%d  %s", d.number, d.Name) }

type controller struct {
	devices []*device
	inputs  []input
	current *device
	label   label
	screen  *screen

	actions chan func()
	done    chan struct{}
	stop    sync.Once
	helpers sync.WaitGroup

	onDevice bool
	pending  bool

	rightControl bool
	tap          bool
	keys         []byte
	modifiers    byte
	buttons      byte
	move         [4]int
}

func newController(devices []*device, label label, screen *screen) *controller {
	c := &controller{
		devices: devices,
		current: devices[0],
		label:   label,
		screen:  screen,
		actions: make(chan func(), 64),
		done:    make(chan struct{}),
		pending: true,
	}
	if i := slices.IndexFunc(devices, func(d *device) bool { return d.phone != nil }); i >= 0 {
		c.current = devices[i]
	}
	for _, d := range devices {
		if d.phone == nil {
			c.reconnect(d, nil)
		} else {
			c.listen(d, d.phone)
		}
	}
	return c
}

func (c *controller) post(action func()) bool {
	select {
	case c.actions <- action:
		return true
	case <-c.done:
		return false
	}
}

func (c *controller) quit() { c.stop.Do(func() { close(c.done) }) }

func (c *controller) running() bool {
	select {
	case <-c.done:
		return false
	default:
		return true
	}
}

func (c *controller) loop() {
	alarm := time.AfterFunc(watchdog, func() {
		fmt.Fprintln(os.Stderr, "\ryada: control stopped responding, giving the keyboard and mouse back")
		os.Exit(1)
	})
	defer alarm.Stop()
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for c.running() {
		alarm.Reset(watchdog)
		var released <-chan time.Time
		if c.pending {
			released = time.After(releasePoll)
		}
		select {
		case <-c.done:
			return
		case action := <-c.actions:
			action()
		case <-released:
		case <-tick.C:
		}
		if c.pending && c.running() {
			c.toDevice()
		}
		for _, d := range c.devices {
			if d.phone != nil {
				if err := d.phone.failure(); err != nil {
					c.lost(d, err)
				}
			}
		}
	}
}

func (c *controller) say(text, color string, duration time.Duration) {
	c.screen.status(text, color)
	c.label.Show(color, text, duration)
}

func (c *controller) showCurrent() {
	if c.onDevice {
		c.say(c.current.title(), c.current.color, 0)
	}
}

func (c *controller) activate() {
	target := c.current.phone
	target.press(androidWakeup)
	go func() {
		text := pcClipboard()
		c.post(func() { c.copyToDevice(target, text) })
	}()
	c.showCurrent()
}

func (c *controller) copyToDevice(target *phone, text []byte) {
	i := slices.IndexFunc(c.devices, func(d *device) bool { return d.phone == target })
	if i < 0 || len(text) == 0 || bytes.Equal(text, c.devices[i].clipboard) {
		return
	}
	if len(text) > clipboardMax {
		c.screen.log("The clipboard is too big to copy to the device")
		return
	}
	target.setClipboard(text)
	c.devices[i].clipboard = text
}

func (c *controller) copyToPC(d *device, text []byte) {
	if len(text) == 0 || bytes.Equal(text, d.clipboard) {
		return
	}
	d.clipboard = text
	go setPCClipboard(text)
}

func (c *controller) selectDevice(number int) {
	if number > len(c.devices) {
		return
	}
	d := c.devices[number-1]
	switch {
	case d.phone == nil:
		c.notConnected(d)
	case !c.onDevice:
		c.current, c.pending = d, true
	case d != c.current:
		c.releaseAll()
		c.current = d
		c.activate()
	}
}

func (c *controller) notConnected(d *device) {
	c.say(d.Name+" is not connected", colorError, 1500*time.Millisecond)
	if c.onDevice {
		time.AfterFunc(1500*time.Millisecond, func() { c.post(c.showCurrent) })
	}
}

func (c *controller) toDevice() {
	if c.current.phone == nil {
		c.pending = false
		c.notConnected(c.current)
		return
	}
	for _, in := range c.inputs {
		if held, err := in.held(); err == nil && held {
			return
		}
	}
	c.pending = false
	for _, in := range slices.Clone(c.inputs) {
		if err := in.grab(true); err != nil {
			c.toPC()
			c.say(fmt.Sprintf("Keyboard + mouse are in use (%v)", err), colorError, 2500*time.Millisecond)
			return
		}
	}
	c.onDevice = true
	c.activate()
}

func (c *controller) toPC() {
	for _, in := range c.inputs {
		in.grab(false)
	}
	if c.onDevice {
		c.onDevice = false
		c.say("PC", colorIdle, 900*time.Millisecond)
		c.releaseAll()
	}
	c.reset()
}

func (c *controller) reset() {
	c.keys, c.modifiers, c.buttons, c.move = nil, 0, 0, [4]int{}
}

func (c *controller) report(id uint16, data ...byte) {
	if c.current.phone != nil {
		c.current.phone.report(id, data)
	}
}

func (c *controller) releaseAll() {
	c.reset()
	c.sendKeys()
	c.sendMouse()
	c.report(mediaID, 0, 0)
}

func (c *controller) sendKeys() {
	report := make([]byte, 8)
	report[0] = c.modifiers
	copy(report[2:], c.keys)
	c.report(keyboardID, report...)
}

func clamp(value, limit int) int { return max(-limit, min(limit, value)) }

func (c *controller) sendMouse() {
	report := []byte{c.buttons}
	report = binary.LittleEndian.AppendUint16(report, uint16(int16(clamp(c.move[0], 32767))))
	report = binary.LittleEndian.AppendUint16(report, uint16(int16(clamp(c.move[1], 32767))))
	report = append(report, byte(int8(clamp(c.move[2], 127))), byte(int8(clamp(c.move[3], 127))))
	c.move = [4]int{}
	c.report(mouseID, report...)
}

func (c *controller) flushMove() {
	if c.move != [4]int{} {
		c.sendMouse()
	}
}

func set(mask *byte, bit byte, on bool) {
	if on {
		*mask |= bit
	} else {
		*mask &^= bit
	}
}

func (c *controller) rightControlKey(down bool) {
	c.rightControl = down
	switch {
	case down:
		c.tap = true
	case !c.tap:
	case c.onDevice:
		c.toPC()
	default:
		c.pending = !c.pending
	}
}

func (c *controller) shortcut(code uint16) {
	if code == keyQ {
		c.quit()
	} else if android, ok := shortcuts[code]; ok {
		c.current.phone.press(android)
	}
}

func (c *controller) key(code uint16, down bool) {
	if code == keyRightControl {
		c.rightControlKey(down)
		return
	}
	if down {
		c.tap = false
	}
	if number, ok := digits[code]; ok && c.rightControl && down {
		if number > 0 {
			c.selectDevice(number)
		} else if c.onDevice {
			c.toPC()
		}
		return
	}
	if !c.onDevice || c.current.phone == nil {
		return
	}
	button, isButton := buttons[code]
	modifier, isModifier := modifiers[code]
	media, isMedia := mediaKeys[code]
	usage, isKey := usages[code]
	switch {
	case c.rightControl && down && !isButton:
		c.shortcut(code)
	case isButton:
		c.flushMove()
		set(&c.buttons, button, down)
		c.sendMouse()
	case isModifier:
		set(&c.modifiers, modifier, down)
		c.sendKeys()
	case isMedia:
		if !down {
			media = 0
		}
		c.report(mediaID, binary.LittleEndian.AppendUint16(nil, media)...)
	case isKey && down != slices.Contains(c.keys, usage):
		if down {
			c.keys = append(c.keys, usage)
		} else {
			c.keys = slices.DeleteFunc(c.keys, func(k byte) bool { return k == usage })
		}
		c.sendKeys()
	}
}

func (c *controller) handle(events []inputEvent) {
	for _, e := range events {
		if !c.running() {
			return
		}
		switch e.kind {
		case eventKey:
			if e.value != 2 {
				c.key(e.code, e.value == 1)
			}
		case eventRelative:
			if axis, ok := axes[e.code]; ok && c.onDevice {
				c.move[axis] += int(e.value)
			}
		case eventSync:
			if e.code == syncDropped && c.onDevice {
				c.releaseAll()
			}
		}
	}
	c.flushMove()
}

func (c *controller) addInput(in input) {
	c.inputs = append(c.inputs, in)
	if c.onDevice {
		if held, err := in.held(); err == nil && held {
			c.toPC()
			c.pending = true
		} else {
			in.grab(true)
		}
	}
	go func() {
		buffer := make([]byte, eventSize*64)
		for {
			events, err := in.read(buffer)
			if err != nil {
				c.post(func() { c.removeInput(in) })
				return
			}
			if !c.post(func() { c.handle(events) }) {
				return
			}
		}
	}()
}

func (c *controller) removeInput(in input) {
	c.inputs = slices.DeleteFunc(c.inputs, func(other input) bool { return other == in })
	in.close()
	if c.onDevice {
		c.releaseAll()
	}
}

func (c *controller) listen(d *device, p *phone) {
	go func() {
		for {
			text, err := p.next()
			posted := c.post(func() {
				switch {
				case d.phone != p:
				case err != nil:
					c.lost(d, err)
				default:
					c.copyToPC(d, text)
				}
			})
			if err != nil || !posted {
				return
			}
		}
	}()
}

func (c *controller) lost(d *device, reason error) {
	old := d.phone
	d.phone = nil
	if d == c.current {
		c.pending = false
		c.toPC()
	}
	c.screen.log(fmt.Sprintf("%s disconnected (%v). Reconnecting", d.Name, reason))
	c.say(d.Name+" disconnected", colorError, 2500*time.Millisecond)
	if c.onDevice {
		time.AfterFunc(2500*time.Millisecond, func() { c.post(c.showCurrent) })
	}
	c.reconnect(d, old)
}

func (c *controller) reconnect(d *device, old *phone) {
	c.helpers.Go(func() {
		if old != nil {
			old.close()
		}
		for c.running() {
			p, err := connect(d.Device)
			if err == nil {
				if !c.post(func() { c.reconnected(d, p) }) {
					p.close()
				}
				return
			}
			select {
			case <-c.done:
			case <-time.After(retryDelay):
			}
		}
	})
}

func (c *controller) reconnected(d *device, p *phone) {
	d.phone, d.clipboard = p, nil
	c.listen(d, p)
	c.screen.log(ui.Green("✓") + " " + d.Name + " connected")
	if !c.onDevice {
		c.label.Show(d.color, d.Name+" connected", 1500*time.Millisecond)
	}
}

func (c *controller) close() {
	c.quit()
	for _, in := range c.inputs {
		in.grab(false)
		in.close()
	}
	finished := make(chan struct{})
	go func() { c.helpers.Wait(); close(finished) }()
	select {
	case <-finished:
	case <-time.After(3 * time.Second):
	}
	for drained := false; !drained; {
		select {
		case action := <-c.actions:
			action()
		default:
			drained = true
		}
	}
	var group sync.WaitGroup
	for _, d := range c.devices {
		if d.phone != nil {
			group.Go(d.phone.close)
		}
	}
	group.Wait()
}
