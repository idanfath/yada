package scrcpy

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"yada/internal/adb"
	"yada/internal/config"
	"yada/internal/ui"
)

const (
	latest     = "scrcpy"
	sharedSDL  = "/usr/bin/scrcpy"
	startDelay = 1500 * time.Millisecond
)

var ErrReported = errors.New("already reported")

var Commands = []string{"mirror", "use", "camera", "webcam", "mic"}

func program(ctx context.Context, name string, env []string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	cmd.Env = append(os.Environ(), env...)
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = 5 * time.Second
	return cmd
}

func pause(ctx context.Context, duration time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(duration):
		return true
	}
}

func Run(ctx context.Context, c *config.Config, command string, words []string) error {
	targets, err := Parse(c, words)
	if err != nil {
		return err
	}
	for i, t := range targets {
		if targets[i].Args, err = c.Expand(t.Device.Name, command, t.Args); err != nil {
			return err
		}
	}
	if command == "webcam" {
		service, err := addWebcams(c.Names(), targets)
		if err != nil {
			return err
		}
		defer service.Close()
	}

	var group sync.WaitGroup
	var failed atomic.Bool
	for i, t := range slices.Backward(targets) {
		group.Go(func() {
			err := open(ctx, c, command, t)
			if err == nil || ctx.Err() != nil {
				return
			}
			failed.Store(true)
			if _, reported := errors.AsType[*exec.ExitError](err); !reported {
				ui.Fail(err)
			}
		})
		if i > 0 && !pause(ctx, startDelay) {
			break
		}
	}
	group.Wait()
	if failed.Load() {
		return ErrReported
	}
	return nil
}

func open(ctx context.Context, c *config.Config, command string, t Target) error {
	name, args := t.Device.Name, t.Args
	var camera cameraOptions
	var err error
	if command == "camera" || command == "webcam" {
		if camera, err = parseCamera(command, args); err != nil {
			return err
		}
		args = camera.args
	}
	serial, err := adb.Serial(c, t.Device)
	if err != nil {
		return err
	}
	if adb.FellBack(c, serial) {
		fmt.Fprintln(os.Stderr, ui.Yellow(name+": "+adb.FallbackNotice))
	}
	if command == "mic" {
		return microphone(ctx, serial, name, args)
	}
	if args, err = fitWindow(args, func() (size, bool) { return screenSize(serial) }); err != nil {
		return err
	}

	switch command {
	case "mirror":
		return program(ctx, latest, nil, slices.Concat(
			[]string{"-s", serial, "--window-title=" + name, "--shortcut-mod=rctrl"}, args)...).Run()
	case "use":
		return captured(ctx, serial, name, args)
	case "camera":
		return runCamera(ctx, name, latest, slices.Concat(
			[]string{"-s", serial, "--window-title=" + name + " camera"}, args))
	case "webcam":
		var sound []string
		if camera.mic {
			if sound, err = c.Expand(name, "mic", nil); err != nil {
				return err
			}
		}
		if !camera.preview {
			args = append(args, "--no-window")
		}
		return webcam(ctx, serial, name, args, camera, sound)
	}
	return fmt.Errorf("unknown command '%s'", command)
}

func captured(ctx context.Context, serial, name string, args []string) error {
	var env []string
	shim := filepath.Join(config.DataDir(), "grab.so")
	if _, err := os.Stat(shim); err != nil {
		fmt.Fprintln(os.Stderr, ui.Yellow("grab.so is missing: Alt+Tab and Super stay on the PC. Run install.sh again."))
	} else if os.Getenv("WAYLAND_DISPLAY") != "" {
		env = []string{"SDL_VIDEODRIVER=wayland", "LD_PRELOAD=" + shim}
	}
	return program(ctx, sharedSDL, env, slices.Concat([]string{"-s", serial, "--window-title=" + name,
		"--keyboard=uhid", "--mouse=uhid", "--mouse-bind=++++", "--shortcut-mod=rctrl"}, args)...).Run()
}

var currentSize = regexp.MustCompile(`\bcur=(\d+x\d+)`)

func screenSize(serial string) (size, bool) {
	output, err := adb.Run(serial, "shell", "dumpsys window displays")
	if err != nil {
		return size{}, false
	}
	m := currentSize.FindStringSubmatch(output)
	if m == nil {
		return size{}, false
	}
	return parseSize(m[1])
}

func microphone(ctx context.Context, serial, name string, args []string) error {
	if slices.Contains(args, "--webcam") {
		return fmt.Errorf("use: yada webcam %s --mic", name)
	}
	ctx, stop := context.WithCancel(ctx)
	defer stop()

	node, label := "phone-mic-"+name, "Phone mic ("+name+")"
	loopback := program(ctx, "pw-loopback", nil,
		fmt.Sprintf(`--capture-props=media.class=Audio/Sink node.name=%s-in node.description="Phone mic input (%s)" priority.session=1`, node, name),
		fmt.Sprintf(`--playback-props=media.class=Audio/Source node.name=%s node.description="%s" priority.session=1`, node, label))
	if err := loopback.Start(); err != nil {
		return fmt.Errorf("couldn't add a virtual microphone: %w", err)
	}
	ended := make(chan struct{})
	go func() { loopback.Wait(); close(ended) }()
	defer func() { stop(); <-ended }()

	select {
	case <-ended:
		if ctx.Err() != nil {
			return nil
		}
		return errors.New("couldn't add a virtual microphone")
	case <-time.After(500 * time.Millisecond):
	}

	fmt.Printf("Microphone in your apps: %s. Ctrl+C to stop.\n", ui.Bold(label))
	return program(ctx, sharedSDL, []string{"PULSE_SINK=" + node + "-in", "SDL_AUDIODRIVER=pulseaudio"}, slices.Concat(
		[]string{"-s", serial, "--no-video", "--no-control", "--no-window", "--audio-source=mic"}, args)...).Run()
}
