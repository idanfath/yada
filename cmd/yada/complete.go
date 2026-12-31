package main

import (
	"fmt"
	"slices"
	"strings"

	"yada/internal/config"
	"yada/internal/scrcpy"
)

const completeCommand = "__complete"

var descriptions = [][2]string{
	{"setup", "Enable Wi-Fi ADB over USB"},
	{"connect", "Reconnect without a cable"},
	{"list", "Show devices and connections"},
	{"wifi", "Trusted networks"},
	{"encrypt", "Encrypted Wi-Fi, experimental"},
	{"control", "PC keyboard and mouse, no window"},
	{"use", "Mirror with the input captured"},
	{"mirror", "Show the screen"},
	{"camera", "Show the camera"},
	{"webcam", "Use the camera in PC apps"},
	{"mic", "Use the microphone in PC apps"},
	{"adb", "Run an adb command"},
	{"help", "Show help"},
}

var builtin = map[string][]string{
	"camera": {"--front", "--back", "--flip", "--rotate=90", "--rotate=180", "--rotate=270", "--crop=square", "--crop=4:3", "--crop=16:9", "--crop=3:4", "--crop=9:16", "--zoom=1.5", "--zoom=2"},
	"webcam": {"--front", "--back", "--flip", "--rotate=90", "--rotate=180", "--rotate=270", "--crop=square", "--crop=4:3", "--crop=16:9", "--crop=3:4", "--crop=9:16", "--zoom=1.5", "--zoom=2", "--mic", "--preview"},
}

func complete(c *config.Config, words []string) {
	if len(words) <= 1 {
		for _, d := range descriptions {
			fmt.Printf("%s\t%s\n", d[0], d[1])
		}
		return
	}
	command, before, word := words[0], words[1:len(words)-1], words[len(words)-1]
	isScrcpy := slices.Contains(scrcpy.Commands, command)
	switch {
	case command == "encrypt" && len(before) == 0:
		fmt.Println("on\noff")
	case command == "wifi" && len(before) == 0:
		fmt.Println("add\tTrust the current network\nremove\tStop trusting a network")
	case command == "wifi" && len(before) == 1 && before[0] == "remove":
		fmt.Println(strings.Join(c.Networks, "\n"))
	case isScrcpy && strings.HasPrefix(word, "-"):
		completeFlags(c, command, before)
	case isScrcpy, command == "control" && len(before) == 0, command == "connect" && len(before) == 0:
		completeDevices(c, before, word)
	case (command == "setup" || command == "adb") && len(before) == 0:
		fmt.Println(strings.Join(c.Names(), "\n"))
	}
}

func completeDevices(c *config.Config, before []string, word string) {
	used := strings.Split(strings.Join(append(before, word), ","), ",")
	prefix := word[:strings.LastIndex(word, ",")+1]
	for _, name := range c.Names() {
		if !slices.Contains(used, name) || strings.HasSuffix(word, name) {
			fmt.Println(prefix + name)
		}
	}
}

func completeFlags(c *config.Config, command string, before []string) {
	flags := slices.Clone(builtin[command])
	for _, word := range before {
		for name := range strings.SplitSeq(word, ",") {
			if _, err := c.Device(name); err == nil {
				flags = append(flags, c.Flags(name, command)...)
			}
		}
	}
	if command != "mic" {
		flags = append(flags, "--window-max=")
	}
	slices.Sort(flags)
	fmt.Println(strings.Join(slices.Compact(flags), "\n"))
}
