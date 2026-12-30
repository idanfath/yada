package scrcpy

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/unix"

	"yada/internal/adb"
	"yada/internal/ui"
)

const loadWebcams = `modprobe -r v4l2loopback && exec modprobe v4l2loopback "$@"`

func webcamLabel(name string) string { return "Phone camera (" + name + ")" }

func loadedWebcams() map[string]string {
	nodes := map[string]string{}
	files, _ := filepath.Glob("/sys/devices/virtual/video4linux/video*/name")
	for _, file := range files {
		if label, err := os.ReadFile(file); err == nil {
			nodes[strings.TrimSpace(string(label))] = "/dev/" + filepath.Base(filepath.Dir(file))
		}
	}
	return nodes
}

func missingWebcam(targets []Target) string {
	loaded := loadedWebcams()
	for _, t := range targets {
		node, ok := loaded[webcamLabel(t.Device.Name)]
		if !ok || unix.Access(node, unix.W_OK) != nil {
			return t.Device.Name
		}
	}
	return ""
}

func addWebcams(all []string, targets []Target) error {
	if missingWebcam(targets) == "" {
		return nil
	}
	for label := range loadedWebcams() {
		if !strings.HasPrefix(label, "Phone camera") {
			return errors.New("another app's virtual webcam is loaded\nRemove it first: sudo modprobe -r v4l2loopback")
		}
	}
	labels := make([]string, len(all))
	for i, name := range all {
		labels[i] = webcamLabel(name)
	}
	sudo := exec.Command("sudo", "-p", "Password, to add virtual webcams (once per boot): ",
		"sh", "-c", loadWebcams, "sh", fmt.Sprintf("devices=%d", len(all)),
		"exclusive_caps="+strings.Join(slices.Repeat([]string{"1"}, len(all)), ","),
		"card_label="+strings.Join(labels, ","))
	sudo.Stdin, sudo.Stdout, sudo.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := sudo.Run(); err != nil {
		return errors.New("couldn't add the virtual webcams\nClose apps that use them and try again.")
	}
	for range 30 {
		if missingWebcam(targets) == "" {
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return fmt.Errorf("no access to the virtual webcam of %s", missingWebcam(targets))
}

const waitForServerFile = `f=/data/local/tmp/scrcpy-server.jar
i=0; while [ ! -e $f ] && [ $i -lt 40 ]; do sleep 0.05; i=$((i+1)); done
i=0; while [ -e $f ] && [ $i -lt 100 ]; do sleep 0.05; i=$((i+1)); done`

func webcam(ctx context.Context, serial, name string, args []string, mic bool, micArgs []string) error {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	node, ok := loadedWebcams()[webcamLabel(name)]
	if !ok {
		return fmt.Errorf("no virtual webcam for %s", name)
	}

	var sound sync.WaitGroup
	defer sound.Wait()
	defer stop()
	if mic {
		sound.Go(func() {
			adb.Run(serial, "shell", waitForServerFile)
			if ctx.Err() != nil {
				return
			}
			if err := microphone(ctx, serial, name, micArgs); err != nil && ctx.Err() == nil {
				ui.Fail(fmt.Errorf("the microphone of %s stopped: %w", name, err))
			}
		})
	}
	fmt.Printf("Webcam in your apps: %s. Close the preview to stop.\n", ui.Bold(webcamLabel(name)))
	return program(ctx, sharedSDL, nil, slices.Concat([]string{"--v4l2-sink=" + node, "-s", serial,
		"--window-title=" + name + " camera"}, args)...).Run()
}
