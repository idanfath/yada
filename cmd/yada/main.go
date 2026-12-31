package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"slices"
	"strings"
	"syscall"

	"yada/internal/adb"
	"yada/internal/config"
	"yada/internal/control"
	"yada/internal/scrcpy"
	"yada/internal/tui"
	"yada/internal/ui"
)

func usage(path string) string {
	section := func(title string, rows [][]string) string {
		for _, row := range rows {
			row[0], row[1] = ui.Pad(row[0], len("control")), ui.Pad(row[1], len("<device> <args...>"))
		}
		return "\n" + ui.Bold(title) + "\n" + ui.Table(rows)
	}
	return ui.Logo() +
		"\n  Run " + ui.Bold("yada") + " without a command for the menu\n" +
		section("Connect", [][]string{
			{"setup", "", "list devices plugged in over USB"},
			{"setup", "<device>", "enable Wi-Fi ADB over USB and trust the network"},
			{"connect", "[device,...]", "reconnect without a cable, all devices if omitted"},
			{"list", "", "show devices and how they are connected"},
			{"wifi", "[add|remove]", "show, trust, or forget networks"},
			{"encrypt", "[on|off]", "encrypt Wi-Fi connections (experimental)"},
			{"adb", "<device> <args...>", "run any adb command on the device"},
		}) +
		section("Control", [][]string{
			{"control", "<device,...>", "PC keyboard + mouse on the devices, no window"},
			{"use", "<devices> [args]", "mirror with the keyboard + mouse captured by the first device"},
			{"mirror", "<devices> [args]", "show the screen on the PC"},
		}) +
		section("Camera and sound", [][]string{
			{"camera", "<devices> [args]", "show the camera (--front, --rotate=90, --flip, --crop=4:3, --zoom=1.5)"},
			{"webcam", "<devices> [args]", "use the camera in PC apps (same, plus --mic, --preview)"},
			{"mic", "<devices> [args]", "use the microphone in PC apps"},
		}) +
		"\n" + ui.Bold("Args") + " go to scrcpy and belong to the devices just before them\n" +
		ui.Table([][]string{
			{"yada mirror tab,fold --fast", ui.Dim("both")},
			{"yada webcam tab --front fold --back", ui.Dim("each its own")},
			{"yada mirror tab --window-max=1200x800", ui.Dim("keep the window within that size")},
		}) +
		"\n" + ui.Dim("Devices, default args and custom flags: "+path) + "\n"
}

func run(ctx context.Context, args []string) error {
	path := config.DefaultPath()
	command := "help"
	if len(args) == 0 && ui.In && ui.Out {
		c, err := config.Load(path)
		if err != nil {
			return err
		}
		return tui.Run(ctx, c)
	}
	if len(args) > 0 {
		command, args = args[0], args[1:]
	}
	switch command {
	case "help", "-h", "--help":
		fmt.Print(usage(path))
		return nil
	}

	c, err := config.Load(path)
	if command == completeCommand {
		if err == nil {
			complete(c, args)
		}
		return nil
	}
	if err != nil {
		return err
	}
	switch command {
	case "setup":
		return setup(c, args)
	case "connect":
		return connect(c, args)
	case "list":
		return list(c)
	case "wifi":
		return wifi(c, args)
	case "encrypt":
		return encrypt(c, args)
	case "adb":
		return runADB(c, args)
	case "control":
		targets, err := controlTargets(c, args)
		if err != nil {
			return err
		}
		return control.Run(ctx, c, targets)
	}
	if slices.Contains(scrcpy.Commands, command) {
		return scrcpy.Run(ctx, c, command, args)
	}
	return fmt.Errorf("unknown command '%s'\nSee: yada help", command)
}

func devices(c *config.Config, word string) ([]config.Device, error) {
	var found []config.Device
	for name := range strings.SplitSeq(word, ",") {
		device, err := c.Device(name)
		if err != nil {
			return nil, err
		}
		if !slices.Contains(found, device) {
			found = append(found, device)
		}
	}
	return found, nil
}

func controlTargets(c *config.Config, args []string) ([]config.Device, error) {
	example := "yada control " + strings.Join(c.Names(), ",")
	if len(args) == 0 {
		return nil, fmt.Errorf("which devices? e.g. %s", example)
	}
	if len(args) > 1 {
		return nil, fmt.Errorf("separate devices with a comma, e.g. %s", example)
	}
	return devices(c, args[0])
}

func runADB(c *config.Config, args []string) error {
	name := ""
	if len(args) > 0 {
		name = args[0]
	}
	device, err := c.Device(name)
	if err != nil {
		return err
	}
	serial, err := adb.Serial(c, device)
	if err != nil {
		return err
	}
	path, err := exec.LookPath("adb")
	if err != nil {
		return err
	}
	return syscall.Exec(path, append([]string{"adb", "-s", serial}, args[1:]...), os.Environ())
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	if err := run(ctx, os.Args[1:]); err != nil {
		if !errors.Is(err, scrcpy.ErrReported) {
			ui.Fail(err)
		}
		os.Exit(1)
	}
}
