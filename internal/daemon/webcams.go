package daemon

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	webcamModule = "v4l2loopback"
	labelPrefix  = "Phone camera ("
	maxWebcams   = 8
	unloadRetry  = 5 * time.Second
)

var safeName = regexp.MustCompile(`^[A-Za-z0-9_-]{1,20}$`)

type webcams struct {
	lock       sync.Mutex
	users      int
	loadedByUs bool
}

func WebcamLabel(name string) string { return labelPrefix + name + ")" }

func moduleLoaded() bool {
	_, err := os.Stat("/sys/module/" + webcamModule)
	return err == nil
}

func webcamLabels() []string {
	var labels []string
	files, _ := filepath.Glob("/sys/devices/virtual/video4linux/video*/name")
	for _, file := range files {
		if label, err := os.ReadFile(file); err == nil {
			labels = append(labels, strings.TrimSpace(string(label)))
		}
	}
	return labels
}

func moduleArguments(names []string) ([]string, error) {
	if len(names) == 0 || len(names) > maxWebcams {
		return nil, fmt.Errorf("expected 1 to %d webcams", maxWebcams)
	}
	labels := make([]string, len(names))
	for i, name := range names {
		if !safeName.MatchString(name) {
			return nil, fmt.Errorf("the device name '%s' can't be used for a webcam\nUse up to 20 letters, digits, - and _.", name)
		}
		labels[i] = WebcamLabel(name)
	}
	return []string{
		webcamModule,
		fmt.Sprintf("devices=%d", len(names)),
		"exclusive_caps=" + strings.Join(slices.Repeat([]string{"1"}, len(names)), ","),
		"card_label=" + strings.Join(labels, ","),
	}, nil
}

func modprobe(args ...string) error {
	out, err := exec.Command("/usr/sbin/modprobe", args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func (w *webcams) acquire(names []string) error {
	arguments, err := moduleArguments(names)
	if err != nil {
		return err
	}
	w.lock.Lock()
	defer w.lock.Unlock()
	labels := webcamLabels()
	missing := slices.ContainsFunc(names, func(name string) bool { return !slices.Contains(labels, WebcamLabel(name)) })
	if missing || !moduleLoaded() {
		foreign := slices.ContainsFunc(labels, func(label string) bool { return !strings.HasPrefix(label, labelPrefix) })
		if foreign && moduleLoaded() {
			return errors.New("another app's virtual webcam is loaded\nRemove it first: sudo modprobe -r v4l2loopback")
		}
		if w.users > 0 {
			return errors.New("the devices in the config changed\nStop the other yada webcam first.")
		}
		if moduleLoaded() {
			if err := modprobe("-r", webcamModule); err != nil {
				return fmt.Errorf("couldn't reload the virtual webcams, an app still uses them\n%w", err)
			}
		}
		if err := modprobe(arguments...); err != nil {
			return fmt.Errorf("couldn't add the virtual webcams\n%w", err)
		}
	}
	w.loadedByUs = true
	w.users++
	return nil
}

func (w *webcams) release() {
	w.lock.Lock()
	defer w.lock.Unlock()
	w.users--
	w.unload()
}

func (w *webcams) unload() {
	if w.users > 0 || !w.loadedByUs {
		return
	}
	if moduleLoaded() && modprobe("-r", webcamModule) != nil {
		time.AfterFunc(unloadRetry, func() {
			w.lock.Lock()
			defer w.lock.Unlock()
			w.unload()
		})
		return
	}
	w.loadedByUs = false
}

func (w *webcams) idle() bool {
	w.lock.Lock()
	defer w.lock.Unlock()
	return !w.loadedByUs
}
