package adb

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"yada/internal/config"
	"yada/internal/network"
)

const Port = "5555"

type Kind string

const (
	USB  Kind = "usb"
	WiFi Kind = "wifi"
)

type Entry struct {
	Serial string
	State  string
	Model  string
	Kind   Kind
}

var modelField = regexp.MustCompile(`\bmodel:(\S+)`)

func parseList(output string) []Entry {
	var entries []Entry
	for line := range strings.Lines(output) {
		fields := strings.Fields(line)
		if len(fields) < 2 || strings.HasPrefix(line, "List of devices") || strings.HasPrefix(line, "*") {
			continue
		}
		e := Entry{Serial: fields[0], State: fields[1], Kind: USB}
		if strings.Contains(e.Serial, ":") || strings.Contains(e.Serial, "._tcp") {
			e.Kind = WiFi
		}
		if m := modelField.FindStringSubmatch(line); m != nil {
			e.Model = m[1]
		}
		entries = append(entries, e)
	}
	return entries
}

func List() ([]Entry, error) {
	out, err := exec.Command("adb", "devices", "-l").Output()
	if err != nil {
		return nil, fmt.Errorf("adb doesn't work: %w", err)
	}
	return parseList(string(out)), nil
}

func FindAll(entries []Entry, device config.Device, kind Kind) []string {
	var serials []string
	for _, e := range entries {
		if e.State == "device" && e.Kind == kind && device.Matches(e.Model) {
			serials = append(serials, e.Serial)
		}
	}
	return serials
}

func Find(entries []Entry, device config.Device, kind Kind) (string, bool) {
	serials := FindAll(entries, device, kind)
	if len(serials) == 0 {
		return "", false
	}
	return serials[0], true
}

func connected(entries []Entry, device config.Device, serial string) bool {
	return slices.ContainsFunc(entries, func(e Entry) bool {
		return e.Serial == serial && e.State == "device" && device.Matches(e.Model)
	})
}

func Run(serial string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "adb", append([]string{"-s", serial}, args...)...).Output()
	if err != nil {
		message := err.Error()
		var exit *exec.ExitError
		if errors.As(err, &exit) && len(exit.Stderr) > 0 {
			message = strings.TrimSpace(string(exit.Stderr))
		}
		return "", fmt.Errorf("adb %s: %s", args[0], message)
	}
	return strings.TrimSpace(string(out)), nil
}

func stateFile(name, field string) string { return filepath.Join(config.StateDir(), name+"."+field) }

func saved(name, field string) string {
	value, _ := os.ReadFile(stateFile(name, field))
	return strings.TrimSpace(string(value))
}

func save(name, field, value string) error {
	if err := os.MkdirAll(config.StateDir(), 0o755); err != nil {
		return err
	}
	return os.WriteFile(stateFile(name, field), []byte(value+"\n"), 0o644)
}

func Address(name string) string { return saved(name, "ip") }

func CurrentNetwork(c *config.Config) (string, error) {
	for _, device := range c.Devices {
		if ip := Address(device.Name); ip != "" {
			return network.To(ip)
		}
	}
	return network.To("1.1.1.1")
}

type UntrustedError struct{ Network, Device string }

func (e UntrustedError) Error() string {
	return fmt.Sprintf("the network \"%s\" is not trusted, so %s only works over USB here\nTo trust it, run: yada wifi add",
		e.Network, e.Device)
}

func requireTrust(c *config.Config, device, ip string) error {
	name, err := network.To(ip)
	if err != nil {
		return err
	}
	current, err := config.Load(c.Path)
	if err != nil {
		return err
	}
	if !current.Trusts(name) {
		return UntrustedError{name, device}
	}
	return nil
}

func Connect(c *config.Config, device config.Device) (string, error) {
	entries, err := List()
	if err != nil {
		return "", err
	}
	ip := Address(device.Name)
	if ip == "" {
		return "", fmt.Errorf("no saved IP for %s\nPlug in USB and run: yada setup %s", device.Name, device.Name)
	}
	target := ip + ":" + Port
	if err := requireTrust(c, device.Name, ip); err != nil {
		drop(entries, device, target)
		return "", err
	}
	if c.Encrypt {
		if serial, ok := connectSecure(c, device, ip, entries); ok {
			return serial, nil
		}
	}
	alreadyOpen := connected(entries, device, target)
	if err := dial(device, target); err != nil {
		return "", fmt.Errorf("can't reach %s at %s (%w)\nRebooted or new IP? Plug in USB and run: yada setup %s",
			device.Name, target, err, device.Name)
	}
	if c.Encrypt {
		if port, ok := securePort(target); ok {
			if serial, ok := dialSecure(device, ip, port); ok {
				if !alreadyOpen {
					exec.Command("adb", "disconnect", target).Run()
				}
				return serial, nil
			}
		}
	}
	return target, nil
}

func drop(entries []Entry, device config.Device, target string) bool {
	dropped := false
	for _, e := range entries {
		if e.Serial == target || e.Kind == WiFi && device.Matches(e.Model) {
			exec.Command("adb", "disconnect", e.Serial).Run()
			dropped = true
		}
	}
	return dropped
}

func DropUntrusted(c *config.Config) ([]string, error) {
	entries, err := List()
	if err != nil {
		return nil, err
	}
	var dropped []string
	for _, device := range c.Devices {
		ip := Address(device.Name)
		if ip != "" && requireTrust(c, device.Name, ip) != nil && drop(entries, device, ip+":"+Port) {
			dropped = append(dropped, device.Name)
		}
	}
	return dropped, nil
}

func dial(device config.Device, target string) error {
	if entries, err := List(); err != nil || connected(entries, device, target) {
		return err
	}
	exec.Command("adb", "disconnect", target).Run()
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	out, _ := exec.CommandContext(ctx, "adb", "connect", target).CombinedOutput()
	for range 5 {
		entries, err := List()
		if err != nil {
			return err
		}
		if connected(entries, device, target) {
			return nil
		}
		time.Sleep(300 * time.Millisecond)
	}
	if reason := strings.TrimSpace(string(out)); reason != "" {
		return errors.New(reason)
	}
	return errors.New("timed out")
}

func Serial(c *config.Config, device config.Device) (string, error) {
	entries, err := List()
	if err != nil {
		return "", err
	}
	if serial, ok := Find(entries, device, USB); ok {
		return serial, nil
	}
	return Connect(c, device)
}

func WiFiEnabled(serial string) bool {
	port, err := Run(serial, "shell", "getprop service.adb.tcp.port")
	return err == nil && port == Port
}

var ipv4 = regexp.MustCompile(`inet (\d+(?:\.\d+){3})/`)

func USBAddress(device config.Device) (serial, ip string, err error) {
	entries, err := List()
	if err != nil {
		return "", "", err
	}
	serial, ok := Find(entries, device, USB)
	if !ok {
		return "", "", fmt.Errorf("%s not found on USB\nCheck the cable, USB debugging, and the prompt on its screen.", device.Name)
	}
	output, err := Run(serial, "shell", "ip -4 -o addr show wlan0")
	match := ipv4.FindStringSubmatch(output)
	if err != nil || match == nil {
		return "", "", fmt.Errorf("%s has no Wi-Fi address. Is its Wi-Fi on?", device.Name)
	}
	return serial, match[1], nil
}

func Setup(c *config.Config, device config.Device, serial, ip string) (string, error) {
	if err := requireTrust(c, device.Name, ip); err != nil {
		return "", err
	}
	if _, err := Run(serial, "tcpip", Port); err != nil {
		return "", fmt.Errorf("couldn't enable Wi-Fi ADB on %s\n%w", device.Name, err)
	}
	if err := save(device.Name, "ip", ip); err != nil {
		return "", err
	}
	time.Sleep(time.Second)
	if _, err := Run(serial, "wait-for-device"); err != nil {
		return "", err
	}
	if c.Encrypt {
		saveID(device.Name, serial)
		enableSecure(device.Name, serial)
	}
	return Connect(c, device)
}
