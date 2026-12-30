package control

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"yada/internal/config"
	"yada/internal/indicator"
	"yada/internal/ui"
)

func Run(ctx context.Context, targets []config.Device) error {
	devices := make([]*device, len(targets))
	names := make([]string, len(targets))
	for i, t := range targets {
		names[i] = t.Name
		devices[i] = &device{Device: t, number: i + 1, color: colors[i%len(colors)]}
	}
	ui.Tasks(names, "connecting", func(name string) (string, error) {
		d := devices[slices.Index(names, name)]
		p, err := connect(d.Device)
		if err != nil {
			return "", err
		}
		d.phone = p
		return "ready", nil
	})
	closeAll := func() {
		for _, d := range devices {
			if d.phone != nil {
				d.phone.close()
			}
		}
	}
	connected := slices.ContainsFunc(devices, func(d *device) bool { return d.phone != nil })
	if !connected || ctx.Err() != nil {
		closeAll()
		if ctx.Err() != nil {
			return nil
		}
		return errors.New("no device to control")
	}

	helper, err := startHelper()
	if err != nil {
		closeAll()
		return err
	}
	defer helper.Close()
	var inputs []*inputDevice
	var used []string
	for {
		in, err := receiveInput(helper)
		if err != nil {
			closeAll()
			return errors.New("the input helper stopped")
		}
		if in == nil {
			break
		}
		inputs = append(inputs, in)
		if !slices.Contains(used, in.name) {
			used = append(used, in.name)
		}
	}

	label := indicator.Start()
	defer label.Close()
	if restore, err := ui.Raw(true); err == nil {
		defer restore()
	}
	fmt.Print(legend(devices, used))

	display := &screen{}
	c := newController(devices, label, display)
	for _, in := range inputs {
		c.addInput(in)
	}
	stopped := false
	go func() {
		for {
			in, err := receiveInput(helper)
			if err != nil {
				c.post(func() { stopped = true; c.quit() })
				return
			}
			if in != nil {
				c.post(func() { c.addInput(in) })
			}
		}
	}()
	go func() {
		select {
		case <-ctx.Done():
			c.quit()
		case <-c.done:
		}
	}()

	c.loop()
	c.close()
	display.end()
	if stopped {
		return errors.New("the input helper stopped")
	}
	return nil
}
