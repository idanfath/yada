package control

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"slices"
	"sync"
	"time"

	"yada/internal/adb"
	"yada/internal/config"
	"yada/internal/protocol"
	"yada/internal/ui"
)

const (
	colorIdle     = "#c9cdd2"
	colorError    = "#e5645a"
	retryDelay    = 2 * time.Second
	messageTime   = 1500 * time.Millisecond
	reconnectTime = 5 * time.Second
)

var colors = []string{"#5b8def", "#e08a4f", "#4fb286", "#b07fe0"}

type label interface {
	Show(color, text string, duration time.Duration, pulse bool)
}

type device struct {
	config.Device
	number    int
	color     string
	phone     *phone
	clipboard []byte
}

type controller struct {
	config  *config.Config
	devices []*device
	current *device
	service net.Conn
	label   label
	screen  *screen
	shown   int

	actions chan func()
	done    chan struct{}
	stop    sync.Once
	failed  error
	helpers sync.WaitGroup

	onDevice  bool
	keys      []byte
	modifiers byte
	buttons   byte
	move      [4]int
}

func newController(config *config.Config, devices []*device, service net.Conn, label label, screen *screen) *controller {
	c := &controller{
		config:  config,
		devices: devices,
		current: devices[0],
		service: service,
		label:   label,
		screen:  screen,
		actions: make(chan func(), 64),
		done:    make(chan struct{}),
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
	go c.receive()
	c.sendConnected()
	beat := time.NewTicker(protocol.Heartbeat)
	defer beat.Stop()
	for c.running() {
		select {
		case <-c.done:
			return
		case action := <-c.actions:
			action()
		case <-beat.C:
			c.sendConnected()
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

func (c *controller) sendConnected() {
	var mask byte
	for _, d := range c.devices {
		if d.phone != nil {
			mask |= 1 << (d.number - 1)
		}
	}
	c.service.SetWriteDeadline(time.Now().Add(sendTimeout))
	if _, err := c.service.Write([]byte{mask}); err != nil {
		c.serviceLost()
	}
}

func (c *controller) serviceLost() {
	if c.running() {
		c.failed = errors.New("the yada service stopped\nSee: journalctl -u yada")
		c.quit()
	}
}

func (c *controller) receive() {
	for {
		buffer := make([]byte, protocol.MaxSize)
		n, err := c.service.Read(buffer)
		if err != nil || n == 0 {
			c.post(c.serviceLost)
			return
		}
		if !c.post(func() { c.message(buffer[0], buffer[1:n]) }) {
			return
		}
	}
}

func (c *controller) message(kind byte, payload []byte) {
	switch kind {
	case protocol.Events:
		c.handle(protocol.DecodeEvents(payload))
	case protocol.PC:
		c.toPC()
	case protocol.Failure:
		c.say("Keyboard + mouse are in use ("+string(payload)+")", colorError, 2500*time.Millisecond)
	case protocol.Shortcut:
		if len(payload) == 2 {
			c.shortcut(binary.LittleEndian.Uint16(payload))
		}
	case protocol.Active, protocol.Unavailable:
		if len(payload) != 1 || payload[0] < 1 || int(payload[0]) > len(c.devices) {
			return
		}
		d := c.devices[payload[0]-1]
		if kind == protocol.Active {
			c.toDevice(d)
		} else {
			c.notConnected(d)
		}
	}
}

func (c *controller) say(text, color string, duration time.Duration) {
	c.shown++
	c.screen.status(text, color)
	c.label.Show(color, text, duration, false)
}

func (c *controller) then(delay time.Duration, action func()) {
	shown := c.shown
	time.AfterFunc(delay, func() {
		c.post(func() {
			if c.shown == shown {
				action()
			}
		})
	})
}

func (c *controller) showCurrent() {
	if c.onDevice {
		c.say(c.current.Name, c.current.color, 0)
	}
}

func (c *controller) activate() {
	target := c.current.phone
	if target == nil {
		return
	}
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

func (c *controller) notConnected(d *device) {
	c.say(d.Name+" is not connected", colorError, messageTime)
	c.then(messageTime, c.showCurrent)
}

func (c *controller) toDevice(d *device) {
	if c.onDevice && d != c.current {
		c.releaseAll()
	}
	c.current, c.onDevice = d, true
	c.reset()
	c.activate()
}

func (c *controller) toPC() {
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

func (c *controller) shortcut(code uint16) {
	if code == keyQ {
		c.quit()
	} else if android, ok := shortcuts[code]; ok && c.current.phone != nil {
		c.current.phone.press(android)
	}
}

func (c *controller) key(code uint16, down bool) {
	if !c.onDevice || c.current.phone == nil {
		return
	}
	button, isButton := buttons[code]
	modifier, isModifier := modifiers[code]
	media, isMedia := mediaKeys[code]
	usage, isKey := usages[code]
	switch {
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

func (c *controller) handle(events []protocol.Event) {
	for _, e := range events {
		if !c.running() {
			return
		}
		switch e.Kind {
		case eventKey:
			if e.Value != 2 {
				c.key(e.Code, e.Value == 1)
			}
		case eventRelative:
			if axis, ok := axes[e.Code]; ok && c.onDevice {
				c.move[axis] += int(e.Value)
			}
		case eventSync:
			if e.Code == syncDropped && c.onDevice {
				c.releaseAll()
			}
		}
	}
	c.flushMove()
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
	c.sendConnected()
	if d == c.current {
		c.toPC()
	}
	c.screen.log(fmt.Sprintf("%s disconnected (%v). Reconnecting", d.Name, reason))
	c.say(d.Name+" disconnected", colorError, messageTime)
	c.then(messageTime, func() {
		if c.onDevice {
			c.showCurrent()
		} else if d.phone == nil {
			c.label.Show(d.color, d.Name+" reconnecting", reconnectTime, true)
		}
	})
	c.reconnect(d, old)
}

func (c *controller) reconnect(d *device, old *phone) {
	c.helpers.Go(func() {
		if old != nil {
			old.close()
		}
		explained := false
		for c.running() {
			p, err := connect(c.config, d.Device)
			if err == nil {
				if !c.post(func() { c.reconnected(d, p) }) {
					p.close()
				}
				return
			}
			if _, untrusted := errors.AsType[adb.UntrustedError](err); untrusted && !explained {
				explained = true
				c.post(func() { c.screen.log(err.Error()) })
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
	c.sendConnected()
	c.screen.log(ui.Green("✓") + " " + d.Name + " connected")
	if adb.FellBack(c.config, p.serial) {
		c.screen.log(ui.Yellow(d.Name + ": " + adb.FallbackNotice))
	}
	if !c.onDevice {
		c.label.Show(d.color, d.Name+" connected", messageTime, false)
	}
}

func (c *controller) close() {
	c.quit()
	c.service.Close()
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
