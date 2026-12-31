package daemon

import (
	"errors"
	"maps"
	"slices"
	"testing"
	"unsafe"
)

type fakeDriver struct {
	devices map[string]int
	busy    bool
	full    int
}

func (f *fakeDriver) add(label string) error {
	if len(f.devices) == f.full {
		return errors.New("full")
	}
	f.devices[label] = len(f.devices) + 10
	return nil
}

func (f *fakeDriver) remove(number int) error {
	if f.busy {
		return errors.New("busy")
	}
	maps.DeleteFunc(f.devices, func(_ string, n int) bool { return n == number })
	return nil
}

func (f *fakeDriver) list() map[string]int { return maps.Clone(f.devices) }

func (f *fakeDriver) expect(t *testing.T, what string, want ...string) {
	t.Helper()
	if got := slices.Sorted(maps.Keys(f.devices)); !slices.Equal(got, want) {
		t.Errorf("%s: got %q, want %q", what, got, want)
	}
}

func TestWebcamsLeaveOtherAppsAlone(t *testing.T) {
	driver := &fakeDriver{devices: map[string]int{"Deglare": 2}, full: 8}
	w := webcams{driver: driver}
	if err := w.acquire([]string{"tab"}); err != nil {
		t.Fatal(err)
	}
	if err := w.acquire([]string{"tab", "fold"}); err != nil {
		t.Fatal(err)
	}
	driver.expect(t, "two users", "Deglare", "Phone camera (fold)", "Phone camera (tab)")
	w.release()
	driver.expect(t, "one user left", "Deglare", "Phone camera (fold)", "Phone camera (tab)")
	driver.busy = true
	w.release()
	if w.idle() {
		t.Error("idle while an app holds a webcam")
	}
	driver.busy = false
	w.remove()
	driver.expect(t, "released", "Deglare")
	if !w.idle() {
		t.Error("not idle")
	}
}

func TestFailedWebcamsAreRemoved(t *testing.T) {
	driver := &fakeDriver{devices: map[string]int{}, full: 1}
	w := webcams{driver: driver}
	if w.acquire([]string{"tab", "fold"}) == nil {
		t.Error("no error")
	}
	driver.expect(t, "failed")
	if !w.idle() {
		t.Error("not idle")
	}
}

func TestWebcamLabels(t *testing.T) {
	got, err := webcamLabels([]string{"tab", "a234567890123456"})
	if err != nil || !slices.Equal(got, []string{"Phone camera (tab)", "Phone camera (a234567890123456)"}) {
		t.Errorf("got %q, %v", got, err)
	}
	for _, names := range [][]string{nil, {"a b"}, {"a,b"}, {"a\n"}, {`a" x=1`}, {"a2345678901234567"}, make([]string, 9)} {
		if _, err := webcamLabels(names); err == nil {
			t.Errorf("%q must be refused", names)
		}
	}
	if size := unsafe.Sizeof(loopbackConfig{}); size != loopbackAdd>>16&0x3fff {
		t.Errorf("the config is %d bytes", size)
	}
}
