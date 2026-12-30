package adb

import (
	"testing"

	"golang.org/x/net/dns/dnsmessage"

	"yada/internal/config"
)

const sockets = `  sl  local_address                         remote_address                        st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode
   0: 00000000000000000000000000000000:15B3 00000000000000000000000000000000:0000 0A 00000000:00000000 00:00000000 00000000  2000        0 1 1
   1: 0000000000000000FFFF00000100007F:8975 00000000000000000000000000000000:0000 0A 00000000:00000000 00:00000000 00000000  2000        0 2 1
   2: 00000000000000000000000000000000:8976 00000000000000000000000000000000:0000 0A 00000000:00000000 00:00000000 00000000 10202        0 3 1
`

func TestSecurePort(t *testing.T) {
	if port, ok := parseSecurePort(sockets); ok {
		t.Errorf("only 5555 is open: got %s", port)
	}
	secure := `   3: 00000000000000000000000000000000:82EF 00000000000000000000000000000000:0000 0A 00000000:00000000 00:00000000 00000000  2000        0 4 1`
	if port, _ := parseSecurePort(sockets + secure); port != "33519" {
		t.Errorf("got %q", port)
	}
}

func TestParseServices(t *testing.T) {
	record := func(name string) dnsmessage.Resource {
		return dnsmessage.Resource{
			Header: dnsmessage.ResourceHeader{Name: dnsmessage.MustNewName(name), Class: dnsmessage.ClassINET},
			Body:   &dnsmessage.SRVResource{Port: 33519, Target: dnsmessage.MustNewName("Android.local.")},
		}
	}
	message := dnsmessage.Message{Additionals: []dnsmessage.Resource{
		record("adb-RR-1-QIw55O._adb-tls-connect._tcp.local."),
		record("adb-RR-1-QIw55O._adb._tcp.local."),
		record("printer._adb-tls-connect._tcp.local."),
	}}
	packet, err := message.Pack()
	if err != nil {
		t.Fatal(err)
	}
	found := parseServices(packet, "192.168.1.9")
	if len(found) != 1 || found[0] != (service{"RR-1", "192.168.1.9", 33519}) {
		t.Errorf("got %v", found)
	}
	if parseServices(packet[:20], "192.168.1.9") != nil {
		t.Error("a cut packet must be ignored")
	}
}

func TestSecurity(t *testing.T) {
	c := &config.Config{Encrypt: true}
	for _, test := range []struct {
		serial              string
		encrypted, fellBack bool
	}{{"RRCW0", false, false}, {"192.168.1.9:5555", false, true}, {"192.168.1.9:33519", true, false}} {
		if Encrypted(test.serial) != test.encrypted || FellBack(c, test.serial) != test.fellBack {
			t.Errorf("wrong for %s", test.serial)
		}
	}
	if FellBack(&config.Config{}, "192.168.1.9:5555") {
		t.Error("nothing to report when encryption is off")
	}
}
