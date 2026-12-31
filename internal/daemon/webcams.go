package daemon

import (
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"
)

const (
	labelPrefix = "Phone camera ("
	maxWebcams  = 8
	removeRetry = 5 * time.Second
)

var safeName = regexp.MustCompile(`^[A-Za-z0-9_-]{1,16}$`)

type webcamDriver interface {
	add(label string) error
	remove(number int) error
	list() map[string]int
}

type webcams struct {
	lock   sync.Mutex
	driver webcamDriver
	users  int
	added  bool
}

func WebcamLabel(name string) string { return labelPrefix + name + ")" }

func webcamLabels(names []string) ([]string, error) {
	if len(names) == 0 || len(names) > maxWebcams {
		return nil, fmt.Errorf("expected 1 to %d webcams", maxWebcams)
	}
	labels := make([]string, len(names))
	for i, name := range names {
		if !safeName.MatchString(name) {
			return nil, fmt.Errorf("the device name '%s' can't be used for a webcam\nUse up to 16 letters, digits, - and _.", name)
		}
		labels[i] = WebcamLabel(name)
	}
	return labels, nil
}

func (w *webcams) acquire(names []string) error {
	labels, err := webcamLabels(names)
	if err != nil {
		return err
	}
	w.lock.Lock()
	defer w.lock.Unlock()
	w.added = true
	present := w.driver.list()
	for _, label := range labels {
		if _, ok := present[label]; ok {
			continue
		}
		if err := w.driver.add(label); err != nil {
			w.remove()
			return fmt.Errorf("couldn't add the virtual webcams, is v4l2loopback 0.13 or newer installed?\n%w", err)
		}
	}
	w.users++
	return nil
}

func (w *webcams) release() {
	w.lock.Lock()
	defer w.lock.Unlock()
	w.users--
	w.remove()
}

func (w *webcams) remove() {
	if w.users > 0 || !w.added {
		return
	}
	busy := false
	for label, number := range w.driver.list() {
		if strings.HasPrefix(label, labelPrefix) && w.driver.remove(number) != nil {
			busy = true
		}
	}
	if busy {
		time.AfterFunc(removeRetry, func() {
			w.lock.Lock()
			defer w.lock.Unlock()
			w.remove()
		})
		return
	}
	w.added = false
}

func (w *webcams) idle() bool {
	w.lock.Lock()
	defer w.lock.Unlock()
	return !w.added
}
