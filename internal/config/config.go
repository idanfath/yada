package config

import (
	"bufio"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

const (
	networkField = "@wifi"
	encryptField = "@encrypt"
)

type Device struct {
	Name  string
	Model string
}

func (d Device) Matches(model string) bool {
	ok, _ := path.Match(d.Model, model)
	return ok
}

type rule struct {
	devices  []string
	commands []string
	flag     string
	args     []string
}

func (r rule) coversDevice(name string) bool {
	return slices.Contains(r.devices, "*") || slices.Contains(r.devices, name)
}

func (r rule) coversCommand(command string) bool {
	return slices.Contains(r.commands, "all") || slices.Contains(r.commands, command)
}

type Config struct {
	Path     string
	Devices  []Device
	Networks []string
	Encrypt  bool
	rules    []rule
}

func directory(variable, fallback string) string {
	base := os.Getenv(variable)
	if base == "" {
		base = filepath.Join(os.Getenv("HOME"), fallback)
	}
	return filepath.Join(base, "yada")
}

func DefaultPath() string { return filepath.Join(directory("XDG_CONFIG_HOME", ".config"), "devices") }
func StateDir() string    { return directory("XDG_STATE_HOME", ".local/state") }
func DataDir() string     { return directory("XDG_DATA_HOME", ".local/share") }

func Load(file string) (*Config, error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, fmt.Errorf("can't read the config: %w", err)
	}
	defer f.Close()

	c := &Config{Path: file}
	lines := bufio.NewScanner(f)
	for number := 1; lines.Scan(); number++ {
		fields := strings.Fields(lines.Text())
		switch {
		case len(fields) == 0 || strings.HasPrefix(fields[0], "#"):
		case fields[0] == networkField:
			if len(fields) == 1 {
				return nil, fmt.Errorf("%s:%d: expected \"%s network name\"", file, number, networkField)
			}
			c.Networks = append(c.Networks, strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(lines.Text()), networkField)))
		case fields[0] == encryptField:
			if len(fields) != 2 || fields[1] != "on" && fields[1] != "off" {
				return nil, fmt.Errorf("%s:%d: expected \"%s on\" or \"%s off\"", file, number, encryptField, encryptField)
			}
			c.Encrypt = fields[1] == "on"
		case len(fields) == 2:
			c.Devices = append(c.Devices, Device{Name: fields[0], Model: fields[1]})
		case len(fields) > 3:
			c.rules = append(c.rules, rule{
				devices:  strings.Split(fields[0], ","),
				commands: strings.Split(fields[1], ","),
				flag:     fields[2],
				args:     fields[3:],
			})
		default:
			return nil, fmt.Errorf("%s:%d: expected \"name model\" or \"devices commands flag args\"", file, number)
		}
	}
	return c, lines.Err()
}

func (c *Config) Names() []string {
	names := make([]string, len(c.Devices))
	for i, d := range c.Devices {
		names[i] = d.Name
	}
	return names
}

func (c *Config) Device(name string) (Device, error) {
	if name == "" {
		return Device{}, fmt.Errorf("which device? (%s)", strings.Join(c.Names(), ", "))
	}
	for _, d := range c.Devices {
		if d.Name == name {
			return d, nil
		}
	}
	return Device{}, fmt.Errorf("unknown device '%s' (%s)", name, strings.Join(c.Names(), ", "))
}

func (c *Config) args(device, flag, command string) (args []string, known bool) {
	for _, r := range c.rules {
		if r.flag != flag || !r.coversDevice(device) {
			continue
		}
		known = true
		if r.coversCommand(command) {
			args = append(args, r.args...)
		}
	}
	return args, known
}

func (c *Config) Expand(device, command string, args []string) ([]string, error) {
	expanded, _ := c.args(device, "default", command)
	for _, arg := range args {
		custom, known := c.args(device, arg, command)
		switch {
		case !known || !strings.HasPrefix(arg, "--"):
			expanded = append(expanded, arg)
		case len(custom) == 0:
			return nil, fmt.Errorf("%s is not set for '%s' on %s (see %s)", arg, command, device, c.Path)
		default:
			expanded = append(expanded, custom...)
		}
	}
	return expanded, nil
}

func (c *Config) Flags(device, command string) []string {
	var flags []string
	for _, r := range c.rules {
		if strings.HasPrefix(r.flag, "--") && r.coversDevice(device) && r.coversCommand(command) &&
			!slices.Contains(flags, r.flag) {
			flags = append(flags, r.flag)
		}
	}
	return flags
}

func (c *Config) Trusts(network string) bool { return slices.Contains(c.Networks, network) }

func (c *Config) Trust(network string) error {
	data, err := os.ReadFile(c.Path)
	if err != nil {
		return err
	}
	line := networkField + "  " + network + "\n"
	if len(data) > 0 && data[len(data)-1] != '\n' {
		line = "\n" + line
	}
	if len(c.Networks) == 0 {
		line = "\n# Networks where yada may reach devices over Wi-Fi\n" + line
	}
	f, err := os.OpenFile(c.Path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	if _, err = f.WriteString(line); err != nil {
		f.Close()
		return err
	}
	c.Networks = append(c.Networks, network)
	return f.Close()
}
