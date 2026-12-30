package adb

import (
	"testing"

	"yada/internal/config"
)

const listing = `List of devices attached
RRCW0            device usb:1-5 product:q model:SM_F936B device:q transport_id:16
192.168.1.9:5555 device product:p model:23043RP34G device:p transport_id:5
192.168.1.8:5555 offline product:q model:SM_F936B device:q transport_id:14
`

func TestEntries(t *testing.T) {
	entries := parseList(listing)
	tab, fold := config.Device{Name: "tab", Model: "23043RP34G"}, config.Device{Name: "fold", Model: "SM_F936*"}
	if len(entries) != 3 {
		t.Fatalf("got %v", entries)
	}
	if serial, ok := Find(entries, fold, USB); !ok || serial != "RRCW0" {
		t.Errorf("fold on USB: %q", serial)
	}
	for _, test := range []struct {
		device config.Device
		serial string
		want   bool
	}{
		{tab, "192.168.1.9:5555", true},
		{tab, "192.168.1.7:5555", false},
		{fold, "192.168.1.9:5555", false},
		{fold, "192.168.1.8:5555", false},
	} {
		if got := connected(entries, test.device, test.serial); got != test.want {
			t.Errorf("%s at %s: got %v", test.device.Name, test.serial, got)
		}
	}
}
