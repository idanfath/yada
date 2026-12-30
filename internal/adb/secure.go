package adb

import (
	"net"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"yada/internal/config"
)

const (
	reachTime  = 1500 * time.Millisecond
	allowTime  = 30 * time.Second
	shellUser  = "2000"
	listening  = "0A"
	openedByIP = "/proc/net/tcp6"
)

const FallbackNotice = "not encrypted, is wireless debugging on?"

func Encrypted(serial string) bool {
	_, port, err := net.SplitHostPort(serial)
	return err == nil && port != Port
}

func FellBack(c *config.Config, serial string) bool {
	return c.Encrypt && strings.HasSuffix(serial, ":"+Port)
}

func parseSecurePort(sockets string) (string, bool) {
	for line := range strings.Lines(sockets) {
		fields := strings.Fields(line)
		if len(fields) < 8 || fields[3] != listening || fields[7] != shellUser {
			continue
		}
		address, hex, _ := strings.Cut(fields[1], ":")
		port, err := strconv.ParseUint(hex, 16, 16)
		if err == nil && strings.Trim(address, "0") == "" && strconv.FormatUint(port, 10) != Port {
			return strconv.FormatUint(port, 10), true
		}
	}
	return "", false
}

func securePort(serial string) (string, bool) {
	sockets, err := Run(serial, "shell", "cat "+openedByIP)
	if err != nil {
		return "", false
	}
	return parseSecurePort(sockets)
}

func saveID(name, serial string) {
	if id, err := Run(serial, "shell", "getprop ro.serialno"); err == nil && id != "" {
		save(name, "id", id)
	}
}

func enableSecure(name, serial string) {
	if _, err := Run(serial, "shell", "settings put global adb_wifi_enabled 1"); err != nil {
		return
	}
	for deadline := time.Now().Add(allowTime); time.Now().Before(deadline); time.Sleep(500 * time.Millisecond) {
		if port, ok := securePort(serial); ok {
			save(name, "port", port)
			return
		}
	}
}

func Encrypt(c *config.Config, device config.Device) (string, error) {
	before, err := List()
	if err != nil {
		return "", err
	}
	plain, err := Connect(c, device)
	if err != nil || Encrypted(plain) {
		return plain, err
	}
	saveID(device.Name, plain)
	enableSecure(device.Name, plain)
	serial, err := Connect(c, device)
	if err == nil && Encrypted(serial) && !connected(before, device, plain) {
		exec.Command("adb", "disconnect", plain).Run()
	}
	return serial, err
}

func dialSecure(device config.Device, ip, port string) (string, bool) {
	target := net.JoinHostPort(ip, port)
	conn, err := net.DialTimeout("tcp", target, reachTime)
	if err != nil {
		return "", false
	}
	conn.Close()
	if dial(device, target) != nil {
		return "", false
	}
	save(device.Name, "ip", ip)
	save(device.Name, "port", port)
	if saved(device.Name, "id") == "" {
		saveID(device.Name, target)
	}
	return target, true
}

func connectSecure(c *config.Config, device config.Device, ip string, entries []Entry) (string, bool) {
	if port := saved(device.Name, "port"); port != "" {
		target := net.JoinHostPort(ip, port)
		if connected(entries, device, target) {
			return target, true
		}
		if serial, ok := dialSecure(device, ip, port); ok {
			return serial, true
		}
	}
	id := saved(device.Name, "id")
	s, ok := lookup(func(s service) bool { return s.id == id || id == "" && s.ip == ip })
	if !ok || requireTrust(c, device.Name, s.ip) != nil {
		return "", false
	}
	return dialSecure(device, s.ip, strconv.Itoa(int(s.port)))
}
