package tui

import (
	"errors"
	"os"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"yada/internal/adb"
	"yada/internal/config"
	"yada/internal/network"
)

type (
	tickMsg    struct{}
	sessionMsg struct{}
	entriesMsg struct {
		entries []adb.Entry
		err     error
	}
	configMsg struct {
		config   *config.Config
		modified time.Time
		err      error
	}
	busyMsg struct {
		names []string
		note  string
	}
	doneMsg struct {
		names []string
		note  string
		err   error
	}
	untrustedMsg struct {
		network string
		then    tea.Cmd
	}
	networkMsg struct {
		name string
		err  error
	}
	unknownMsg struct{ model string }
)

func tick() tea.Cmd { return tea.Tick(time.Second, func(time.Time) tea.Msg { return tickMsg{} }) }

func readEntries() tea.Msg {
	entries, err := adb.List()
	return entriesMsg{entries, err}
}

func modified(path string) time.Time {
	info, err := os.Stat(path)
	if err != nil {
		return time.Time{}
	}
	return info.ModTime()
}

func readConfig(path string) tea.Msg {
	at := modified(path)
	c, err := config.Load(path)
	return configMsg{c, at, err}
}

func withConfig(path string, run func(c *config.Config) tea.Msg) tea.Cmd {
	return func() tea.Msg {
		c, err := config.Load(path)
		if err != nil {
			return doneMsg{err: err}
		}
		return run(c)
	}
}

func working(names []string, note string, then tea.Cmd) tea.Cmd {
	return tea.Sequence(func() tea.Msg { return busyMsg{names, note} }, then)
}

func connect(path string, names []string, quiet bool) tea.Cmd {
	var all []tea.Cmd
	for _, name := range names {
		all = append(all, working([]string{name}, "", withConfig(path, func(c *config.Config) tea.Msg {
			device, err := c.Device(name)
			if err != nil {
				return doneMsg{names: []string{name}, err: err}
			}
			serial, err := adb.Connect(c, device)
			if refused, ok := errors.AsType[adb.UntrustedError](err); ok {
				return tea.BatchMsg{
					func() tea.Msg { return doneMsg{names: []string{name}} },
					func() tea.Msg { return untrustedMsg{refused.Network, connect(path, names, quiet)} },
				}
			}
			if quiet {
				err = nil
			}
			note := ""
			if err == nil && adb.FellBack(c, serial) {
				note = name + ": " + adb.FallbackNotice
			}
			return doneMsg{names: []string{name}, note: note, err: err}
		})))
	}
	return tea.Batch(all...)
}

func trust(path, name string, then tea.Cmd) tea.Cmd {
	return withConfig(path, func(c *config.Config) tea.Msg {
		if !c.Trusts(name) {
			if err := c.Trust(name); err != nil {
				return doneMsg{err: err}
			}
		}
		return tea.BatchMsg{func() tea.Msg { return readConfig(path) }, then}
	})
}

func distrust(path, name string) tea.Cmd {
	return withConfig(path, func(c *config.Config) tea.Msg {
		if err := c.Distrust(name); err != nil {
			return doneMsg{err: err}
		}
		note := networkLabel(name) + " is not trusted anymore"
		dropped, err := adb.DropUntrusted(c)
		if len(dropped) > 0 {
			note += ", disconnected " + strings.Join(dropped, ", ")
		}
		return doneMsg{note: note, err: err}
	})
}

func setEncrypt(path string, on bool, reachable []string) tea.Cmd {
	return withConfig(path, func(c *config.Config) tea.Msg {
		if err := c.SetEncrypt(on); err != nil {
			return doneMsg{err: err}
		}
		if !on {
			return doneMsg{note: "Running commands keep their old connection until you restart them"}
		}
		all := []tea.Cmd{func() tea.Msg { return doneMsg{} }}
		for _, name := range reachable {
			device, err := c.Device(name)
			if err != nil {
				continue
			}
			all = append(all, working([]string{name}, "Tap Allow if a device asks about wireless debugging", func() tea.Msg {
				serial, err := adb.Encrypt(c, device)
				note := name + " is encrypted"
				if err == nil && !adb.Encrypted(serial) {
					note = name + ": " + adb.FallbackNotice
				}
				return doneMsg{names: []string{name}, note: note, err: err}
			}))
		}
		return tea.BatchMsg(all)
	})
}

func setUp(path, name string) tea.Cmd {
	return working([]string{name}, "Setting up "+name+", tap Allow if its screen asks", withConfig(path, func(c *config.Config) tea.Msg {
		fail := func(err error) tea.Msg { return doneMsg{names: []string{name}, err: err} }
		device, err := c.Device(name)
		if err != nil {
			return fail(err)
		}
		serial, ip, err := adb.USBAddress(device)
		if err != nil {
			return fail(err)
		}
		on, err := network.To(ip)
		if err != nil {
			return fail(err)
		}
		if !c.Trusts(on) {
			return tea.BatchMsg{
				func() tea.Msg { return doneMsg{names: []string{name}} },
				func() tea.Msg { return untrustedMsg{on, setUp(path, name)} },
			}
		}
		_, err = adb.Setup(c, device, serial, ip)
		return doneMsg{names: []string{name}, note: name + " works over Wi-Fi now, you can unplug the cable", err: err}
	}))
}

func findNew(path string) tea.Cmd {
	return withConfig(path, func(c *config.Config) tea.Msg {
		entries, err := adb.List()
		if err != nil {
			return doneMsg{err: err}
		}
		for _, e := range entries {
			known := slices.ContainsFunc(c.Devices, func(d config.Device) bool { return d.Matches(e.Model) })
			switch {
			case e.Kind != adb.USB || known:
			case e.State != "device":
				return doneMsg{err: errors.New("the new device is " + e.State + ", check the prompt on its screen")}
			case e.Model != "":
				return unknownMsg{e.Model}
			}
		}
		return doneMsg{err: errors.New("no new device on USB, check the cable and USB debugging")}
	})
}

func addDevice(path, name, model string) tea.Cmd {
	return withConfig(path, func(c *config.Config) tea.Msg {
		if err := c.AddDevice(name, model); err != nil {
			return doneMsg{err: err}
		}
		return tea.BatchMsg{func() tea.Msg { return readConfig(path) }, setUp(path, name)}
	})
}

func readNetwork(path string) tea.Cmd {
	return withConfig(path, func(c *config.Config) tea.Msg {
		name, err := adb.CurrentNetwork(c)
		return networkMsg{name, err}
	})
}

func networkLabel(name string) string {
	if wired, _, ok := strings.Cut(name, " router "); ok {
		return wired + ", wired"
	}
	return name
}
