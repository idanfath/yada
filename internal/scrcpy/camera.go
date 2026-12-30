package scrcpy

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"time"

	"yada/internal/ui"
)

const (
	cameraAttempts = 3
	cameraStartup  = 10 * time.Second
	disconnected   = 2
)

func runCamera(ctx context.Context, device, scrcpy string, args []string) error {
	for attempt := 1; ; attempt++ {
		started := time.Now()
		err := program(ctx, scrcpy, nil, args...).Run()
		exit, failed := errors.AsType[*exec.ExitError](err)
		if !failed || exit.ExitCode() != disconnected || ctx.Err() != nil ||
			attempt == cameraAttempts || time.Since(started) > cameraStartup {
			return err
		}
		fmt.Println(ui.Yellow("The camera of " + device + " stopped while starting. Trying again."))
	}
}
