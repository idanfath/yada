package control

import (
	"context"
	"errors"
	"fmt"
	"net"
	"slices"
	"time"

	"yada/internal/adb"
	"yada/internal/config"
	"yada/internal/indicator"
	"yada/internal/protocol"
	"yada/internal/ui"
)

func Run(ctx context.Context, cfg *config.Config, targets []config.Device) error {
	service, reply, err := protocol.Dial(protocol.Hello{Kind: protocol.KindControl, Devices: len(targets)})
	if err != nil {
		return err
	}
	defer service.Close()
	alive := keepAlive(service)

	devices := make([]*device, len(targets))
	names := make([]string, len(targets))
	for i, t := range targets {
		names[i] = t.Name
		devices[i] = &device{Device: t, number: i + 1, color: ui.DeviceColor(slices.Index(cfg.Devices, t))}
	}
	ui.Tasks(names, "connecting", func(name string) (string, error) {
		d := devices[slices.Index(names, name)]
		p, err := connect(cfg, d.Device)
		if err != nil {
			return "", err
		}
		d.phone = p
		if adb.FellBack(cfg, p.serial) {
			return "ready" + ui.Yellow(", "+adb.FallbackNotice), nil
		}
		return "ready", nil
	})
	alive()
	connected := slices.ContainsFunc(devices, func(d *device) bool { return d.phone != nil })
	if !connected || ctx.Err() != nil {
		for _, d := range devices {
			if d.phone != nil {
				d.phone.close()
			}
		}
		if ctx.Err() != nil {
			return nil
		}
		return errors.New("no device to control")
	}

	label := indicator.Start()
	defer label.Close()
	if restore, err := ui.Raw(true); err == nil {
		defer restore()
	}
	fmt.Print(legend(devices, reply.Inputs))

	display := &screen{}
	c := newController(cfg, devices, service, label, display)
	c.say("Press Right Ctrl to start", colorIdle, 4*time.Second)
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
	return c.failed
}

func keepAlive(service net.Conn) (stop func()) {
	done, stopped := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(stopped)
		beat := time.NewTicker(protocol.Heartbeat)
		defer beat.Stop()
		for {
			service.Write([]byte{0})
			select {
			case <-done:
				return
			case <-beat.C:
			}
		}
	}()
	return func() { close(done); <-stopped }
}
