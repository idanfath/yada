package adb

import (
	"net"
	"strings"
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

const (
	secureService = "_adb-tls-connect._tcp.local."
	lookupTime    = 1500 * time.Millisecond
	askAgain      = 400 * time.Millisecond
)

var multicast = &net.UDPAddr{IP: net.IPv4(224, 0, 0, 251), Port: 5353}

type service struct {
	id   string
	ip   string
	port uint16
}

func question() ([]byte, error) {
	message := dnsmessage.Message{Questions: []dnsmessage.Question{{
		Name:  dnsmessage.MustNewName(secureService),
		Type:  dnsmessage.TypePTR,
		Class: dnsmessage.ClassINET | 1<<15,
	}}}
	return message.Pack()
}

func parseServices(packet []byte, ip string) []service {
	var message dnsmessage.Message
	if message.Unpack(packet) != nil {
		return nil
	}
	var found []service
	for _, records := range [][]dnsmessage.Resource{message.Answers, message.Additionals} {
		for _, record := range records {
			target, isService := record.Body.(*dnsmessage.SRVResource)
			instance, isSecure := strings.CutSuffix(record.Header.Name.String(), "."+secureService)
			instance, isADB := strings.CutPrefix(instance, "adb-")
			end := strings.LastIndex(instance, "-")
			if isService && isSecure && isADB && end > 0 {
				found = append(found, service{id: instance[:end], ip: ip, port: target.Port})
			}
		}
	}
	return found
}

func localAddresses() []net.IP {
	var found []net.IP
	addresses, _ := net.InterfaceAddrs()
	for _, address := range addresses {
		if network, ok := address.(*net.IPNet); ok && network.IP.To4() != nil && !network.IP.IsLoopback() {
			found = append(found, network.IP)
		}
	}
	return found
}

func lookup(wanted func(service) bool) (service, bool) {
	packet, err := question()
	if err != nil {
		return service{}, false
	}
	found := make(chan service)
	done := make(chan struct{})
	defer close(done)
	deadline := time.Now().Add(lookupTime)
	for _, ip := range localAddresses() {
		conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: ip})
		if err != nil {
			continue
		}
		defer conn.Close()
		conn.SetReadDeadline(deadline)
		go func() {
			buffer := make([]byte, 9000)
			for {
				n, from, err := conn.ReadFromUDP(buffer)
				if err != nil {
					return
				}
				for _, s := range parseServices(buffer[:n], from.IP.String()) {
					select {
					case found <- s:
					case <-done:
						return
					}
				}
			}
		}()
		go func() {
			for time.Now().Before(deadline) {
				if _, err := conn.WriteToUDP(packet, multicast); err != nil {
					return
				}
				select {
				case <-done:
					return
				case <-time.After(askAgain):
				}
			}
		}()
	}
	timeout := time.After(lookupTime)
	for {
		select {
		case s := <-found:
			if wanted(s) {
				return s, true
			}
		case <-timeout:
			return service{}, false
		}
	}
}
