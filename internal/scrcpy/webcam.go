package scrcpy

import (
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/unix"

	"yada/internal/adb"
	"yada/internal/protocol"
	"yada/internal/ui"
)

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

func addWebcams(all []string, targets []Target) (net.Conn, error) {
	service, _, err := protocol.Dial(protocol.Hello{Kind: protocol.KindWebcams, Names: all})
	if err != nil {
		return nil, err
	}
	for range 30 {
		if missingWebcam(targets) == "" {
			return service, nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	service.Close()
	return nil, fmt.Errorf("no access to the virtual webcam of %s", missingWebcam(targets))
}

const waitForServerFile = `f=/data/local/tmp/scrcpy-server.jar
i=0; while [ ! -e $f ] && [ $i -lt 40 ]; do sleep 0.05; i=$((i+1)); done
i=0; while [ -e $f ] && [ $i -lt 100 ]; do sleep 0.05; i=$((i+1)); done`

func webcam(ctx context.Context, serial, name string, args []string, camera cameraOptions, micArgs []string) error {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	node, ok := loadedWebcams()[webcamLabel(name)]
	if !ok {
		return fmt.Errorf("no virtual webcam for %s", name)
	}

	var sound sync.WaitGroup
	defer sound.Wait()
	defer stop()
	if camera.mic {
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
	stopHint := "Ctrl+C to stop."
	if camera.preview {
		stopHint = "Close the preview to stop."
	}
	fmt.Printf("Webcam in your apps: %s. %s\n", ui.Bold(webcamLabel(name)), stopHint)
	return runCamera(ctx, name, sharedSDL, slices.Concat([]string{"--v4l2-sink=" + node, "-s", serial,
		"--window-title=" + name + " camera"}, args))
}
