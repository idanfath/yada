package network

import (
	"errors"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"unicode"
)

var (
	routeDevice   = regexp.MustCompile(`\bdev (\S+)`)
	routeGateway  = regexp.MustCompile(`\bvia (\S+)`)
	routerAddress = regexp.MustCompile(`\blladdr (\S+)`)
)

func find(pattern *regexp.Regexp, command string, args ...string) string {
	out, _ := exec.Command(command, args...).Output()
	if match := pattern.FindSubmatch(out); match != nil {
		return string(match[1])
	}
	return ""
}

func router(device string) string {
	gateway := find(routeGateway, "ip", "-4", "route", "show", "default", "dev", device)
	if gateway == "" {
		return ""
	}
	address := func() string { return find(routerAddress, "ip", "neigh", "show", gateway, "dev", device) }
	if found := address(); found != "" {
		return found
	}
	exec.Command("ping", "-c1", "-W1", gateway).Run()
	return address()
}

func To(ip string) (string, error) {
	device := find(routeDevice, "ip", "-4", "route", "get", ip)
	if device == "" {
		return "", errors.New("this PC is not on a network that reaches " + ip)
	}
	out, err := exec.Command("nmcli", "--escape", "no", "-g", "GENERAL.CONNECTION", "device", "show", device).Output()
	name := strings.TrimSpace(string(out))
	if err != nil || name == "" {
		return "", errors.New("can't tell which network this PC is on (" + device + ")")
	}
	if strings.ContainsFunc(name, unicode.IsControl) {
		return "", errors.New("the name of this network has control characters, so it can't be trusted")
	}
	if _, err := os.Stat("/sys/class/net/" + device + "/wireless"); err == nil {
		return name, nil
	}
	address := router(device)
	if address == "" {
		return "", errors.New("can't identify the router of the wired network " + name)
	}
	return name + " router " + address, nil
}
