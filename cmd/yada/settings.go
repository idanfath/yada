package main

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"yada/internal/adb"
	"yada/internal/config"
	"yada/internal/network"
	"yada/internal/ui"
)

func encrypt(c *config.Config, args []string) error {
	word := strings.Join(args, " ")
	switch word {
	case "":
		if !c.Encrypt {
			fmt.Printf("  Encrypted Wi-Fi is %s %s\n", ui.Bold("off"), ui.Dim("(experimental, turn it on with: yada encrypt on)"))
			return nil
		}
		fmt.Printf("  Encrypted Wi-Fi is %s %s\n", ui.Bold("on"), ui.Dim("(experimental, turn it off with: yada encrypt off)"))
		return list(c)
	case "on", "off":
	default:
		return errors.New("use: yada encrypt on, or: yada encrypt off")
	}
	if err := c.SetEncrypt(word == "on"); err != nil {
		return err
	}
	fmt.Printf("  Encrypted Wi-Fi is %s\n", ui.Bold(word))
	fmt.Println("  " + ui.Dim("Commands that are already running keep their old connection until you restart them."))
	if !c.Encrypt {
		return nil
	}
	return each(c.Devices, "connecting, tap Allow if its screen asks about wireless debugging", func(device config.Device) (string, error) {
		serial, err := adb.Encrypt(c, device)
		return "connected " + ui.Dim(serial) + security(c, serial), err
	})
}

func currentNetwork(c *config.Config) (string, error) {
	for _, device := range c.Devices {
		if ip := adb.Address(device.Name); ip != "" {
			return network.To(ip)
		}
	}
	return network.To("1.1.1.1")
}

func wifi(c *config.Config, args []string) error {
	if len(args) == 0 {
		return listNetworks(c)
	}
	name := strings.Join(args[1:], " ")
	switch {
	case args[0] == "add" && name == "":
		return addNetwork(c)
	case args[0] == "add":
		return errors.New("add works for the network you are on, without a name: yada wifi add")
	case args[0] == "remove":
		return removeNetwork(c, name)
	}
	return errors.New("use: yada wifi, yada wifi add, or: yada wifi remove")
}

func listNetworks(c *config.Config) error {
	current, err := currentNetwork(c)
	var rows [][]string
	for _, name := range c.Networks {
		mark, note := ui.Dim("○"), ""
		if name == current {
			mark, note = ui.Green("●"), "current"
		}
		rows = append(rows, []string{mark + " " + name, note})
	}
	if len(rows) == 0 {
		rows = append(rows, []string{ui.Dim("no trusted networks"), ""})
	}
	if err == nil && !c.Trusts(current) {
		rows = append(rows, []string{ui.Yellow("!") + " " + current, "current, not trusted, run: yada wifi add"})
	}
	fmt.Print(ui.Table(rows))
	if err != nil {
		fmt.Println("  " + ui.Dim(err.Error()))
	}
	return nil
}

func askTrust(c *config.Config, name string) (bool, error) {
	if !ui.Confirm(fmt.Sprintf("The network %s is not trusted yet. Reach your devices over it?", ui.Bold(name))) {
		return false, nil
	}
	return true, c.Trust(name)
}

func addNetwork(c *config.Config) error {
	name, err := currentNetwork(c)
	if err != nil {
		return err
	}
	if c.Trusts(name) {
		fmt.Printf("  %s is already trusted\n", ui.Bold(name))
		return nil
	}
	trusted, err := askTrust(c, name)
	if err != nil {
		return err
	}
	if !trusted {
		fmt.Println("  Not trusted")
		return nil
	}
	fmt.Println("  Trusted. To connect, run: yada connect")
	return nil
}

func removeNetwork(c *config.Config, name string) error {
	if len(c.Networks) == 0 {
		return errors.New("no trusted networks")
	}
	if name == "" {
		if !ui.In || !ui.Out {
			return errors.New("which network? e.g. yada wifi remove " + c.Networks[0])
		}
		names := slices.Clone(c.Networks)
		i, ok := ui.Pick("Stop trusting which network?", names)
		if !ok {
			return nil
		}
		name = names[i]
	}
	if !c.Trusts(name) {
		return fmt.Errorf("'%s' is not in the list, see: yada wifi", name)
	}
	if err := c.Distrust(name); err != nil {
		return err
	}
	fmt.Printf("  %s is not trusted anymore\n", ui.Bold(name))
	dropped, err := adb.DropUntrusted(c)
	if len(dropped) > 0 {
		fmt.Printf("  Disconnected from Wi-Fi: %s\n", strings.Join(dropped, ", "))
	}
	return err
}
