package main

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"yada/internal/adb"
	"yada/internal/config"
	"yada/internal/network"
	"yada/internal/scrcpy"
	"yada/internal/ui"
)

func list(c *config.Config) error {
	entries, err := adb.List()
	if err != nil {
		return err
	}
	var rows [][]string
	for _, device := range c.Devices {
		name := ui.Bold(device.Name)
		for _, kind := range []adb.Kind{adb.USB, adb.WiFi} {
			for _, serial := range adb.FindAll(entries, device, kind) {
				text := string(kind)
				if adb.Encrypted(serial) {
					text += ", encrypted"
				}
				rows = append(rows, []string{name, ui.Green("●") + " " + text, ui.Dim(serial)})
				name = ""
			}
		}
		if name != "" {
			rows = append(rows, []string{name, ui.Dim("○ not connected"), ""})
		}
	}
	fmt.Print(ui.Table(rows))
	return nil
}

func connect(c *config.Config, args []string) error {
	word := strings.Join(c.Names(), ",")
	if len(args) > 0 {
		word = args[0]
	}
	targets, err := devices(c, word)
	if err != nil {
		return err
	}
	return each(targets, "connecting", func(device config.Device) (string, error) {
		serial, err := adb.Connect(c, device)
		return "connected " + ui.Dim(serial) + security(c, serial), err
	})
}

func security(c *config.Config, serial string) string {
	switch {
	case adb.Encrypted(serial):
		return ", encrypted"
	case adb.FellBack(c, serial):
		return ui.Yellow(", " + adb.FallbackNotice)
	}
	return ""
}

func each(targets []config.Device, pending string, action func(config.Device) (string, error)) error {
	names := make([]string, len(targets))
	for i, device := range targets {
		names[i] = device.Name
	}
	if !ui.Tasks(names, pending, func(name string) (string, error) { return action(targets[slices.Index(names, name)]) }) {
		return scrcpy.ErrReported
	}
	return nil
}

func setup(c *config.Config, args []string) error {
	if len(args) == 0 {
		return listUSB(c)
	}
	device, err := c.Device(args[0])
	if err != nil {
		return err
	}
	return setUp(c, device)
}

func setUp(c *config.Config, device config.Device) error {
	serial, ip, err := adb.USBAddress(device)
	if err != nil {
		return err
	}
	name, err := network.To(ip)
	if err != nil {
		return err
	}
	if !c.Trusts(name) {
		question := fmt.Sprintf("The network %s is not trusted yet. Reach your devices over it?", ui.Bold(name))
		if !ui.Confirm(question) {
			fmt.Printf("  Not trusted. %s works over USB here.\n", device.Name)
			return nil
		}
		if err := c.Trust(name); err != nil {
			return err
		}
	}
	pending := "setting up"
	if c.Encrypt {
		pending += ", tap Allow if its screen asks about wireless debugging"
	}
	return each([]config.Device{device}, pending, func(device config.Device) (string, error) {
		serial, err := adb.Setup(c, device, serial, ip)
		return "connected at " + serial + security(c, serial) + ". You can unplug the cable.", err
	})
}

func listUSB(c *config.Config) error {
	entries, err := adb.List()
	if err != nil {
		return err
	}
	var rows [][]string
	var unfinished []config.Device
	for _, e := range entries {
		if e.Kind != adb.USB {
			continue
		}
		model := e.Model
		if model == "" {
			model = e.Serial
		}
		i := slices.IndexFunc(c.Devices, func(d config.Device) bool { return d.Matches(model) })
		name, status := ui.Dim("?"), ""
		if i >= 0 {
			name = ui.Bold(c.Devices[i].Name)
		}
		switch {
		case e.State != "device":
			status = ui.Yellow("! " + e.State + ", check the prompt on its screen")
		case i < 0:
			status = ui.Yellow("! not in " + c.Path)
		case adb.Address(c.Devices[i].Name) == "" || !adb.WiFiEnabled(e.Serial):
			status = ui.Red("✗") + " not set up"
			unfinished = append(unfinished, c.Devices[i])
		default:
			status = ui.Green("✓") + " set up"
			if _, ok := adb.Find(entries, c.Devices[i], adb.WiFi); ok {
				status += ", wifi connected"
			} else {
				status += ", wifi not connected, run: yada connect " + c.Devices[i].Name
			}
		}
		rows = append(rows, []string{name, model, status})
	}
	if len(rows) == 0 {
		return errors.New("nothing plugged in over USB")
	}
	fmt.Print(ui.Table(rows))
	return offerSetup(c, unfinished)
}

func offerSetup(c *config.Config, unfinished []config.Device) error {
	if len(unfinished) == 0 {
		return nil
	}
	if !ui.In || !ui.Out {
		for _, device := range unfinished {
			fmt.Println("  Run: yada setup " + device.Name)
		}
		return nil
	}
	options := make([]string, len(unfinished))
	for i, device := range unfinished {
		options[i] = device.Name
	}
	fmt.Println()
	i, ok := ui.Pick("Set up which device?", options)
	if !ok {
		return nil
	}
	return setUp(c, unfinished[i])
}
