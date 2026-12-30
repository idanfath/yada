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

func Find(entries []Entry, device config.Device, kind Kind) (string, bool) {
	for _, e := range entries {
		if e.State == "device" && e.Kind == kind && device.Matches(e.Model) {
			return e.Serial, true
		}
	}
	return "", false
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

func addressFile(name string) string { return filepath.Join(config.StateDir(), name+".ip") }

func Address(name string) string {
	ip, _ := os.ReadFile(addressFile(name))
	return strings.TrimSpace(string(ip))
}

type UntrustedError struct{ Network, Device string }

func (e UntrustedError) Error() string {
	return fmt.Sprintf("the network \"%s\" is not trusted, so %s only works over USB here\nPlug in USB and run: yada setup %s",
		e.Network, e.Device, e.Device)
}

func requireTrust(c *config.Config, device, ip string) error {
	name, err := network.To(ip)
	if err != nil {
		return err
	}
	if !c.Trusts(name) {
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
		for _, e := range entries {
			if e.Serial == target || e.Kind == WiFi && device.Matches(e.Model) {
				exec.Command("adb", "disconnect", e.Serial).Run()
			}
		}
		return "", err
	}
	if connected(entries, device, target) {
		return target, nil
	}

	exec.Command("adb", "disconnect", target).Run()
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	out, _ := exec.CommandContext(ctx, "adb", "connect", target).CombinedOutput()
	for range 5 {
		if entries, err = List(); err != nil {
			return "", err
		}
		if connected(entries, device, target) {
			return target, nil
		}
		time.Sleep(300 * time.Millisecond)
	}
	reason := strings.TrimSpace(string(out))
	if reason == "" {
		reason = "timed out"
	}
	return "", fmt.Errorf("can't reach %s at %s (%s)\nRebooted or new IP? Plug in USB and run: yada setup %s",
		device.Name, target, reason, device.Name)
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
	if err := os.MkdirAll(config.StateDir(), 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(addressFile(device.Name), []byte(ip+"\n"), 0o644); err != nil {
		return "", err
	}
	time.Sleep(time.Second)
	if _, err := Run(serial, "wait-for-device"); err != nil {
		return "", err
	}
	return Connect(c, device)
}
