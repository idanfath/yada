package protocol

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"syscall"
	"time"
)

const (
	Socket  = "/run/yada.sock"
	Version = 1

	Heartbeat = time.Second
	Timeout   = 5 * time.Second
	MaxSize   = 4096
)

const (
	KindControl = "control"
	KindWebcams = "webcams"
)

const (
	Active      = 'A'
	PC          = 'P'
	Unavailable = 'U'
	Shortcut    = 'S'
	Events      = 'E'
	Failure     = 'F'
)

type Hello struct {
	Version int
	Kind    string
	Devices int
	Names   []string
}

type Reply struct {
	Error  string
	Inputs []string
}

type Event struct {
	Kind, Code uint16
	Value      int32
}

const eventSize = 8

func EncodeEvents(events []Event) []byte {
	message := []byte{Events}
	for _, e := range events {
		message = binary.LittleEndian.AppendUint16(message, e.Kind)
		message = binary.LittleEndian.AppendUint16(message, e.Code)
		message = binary.LittleEndian.AppendUint32(message, uint32(e.Value))
	}
	return message
}

func DecodeEvents(payload []byte) []Event {
	events := make([]Event, 0, len(payload)/eventSize)
	for ; len(payload) >= eventSize; payload = payload[eventSize:] {
		events = append(events, Event{
			Kind:  binary.LittleEndian.Uint16(payload),
			Code:  binary.LittleEndian.Uint16(payload[2:]),
			Value: int32(binary.LittleEndian.Uint32(payload[4:])),
		})
	}
	return events
}

func Send(conn net.Conn, message any) error {
	data, err := json.Marshal(message)
	if err != nil {
		return err
	}
	_, err = conn.Write(data)
	return err
}

func Receive(conn net.Conn, message any) error {
	buffer := make([]byte, MaxSize)
	n, err := conn.Read(buffer)
	if err != nil {
		return err
	}
	return json.Unmarshal(buffer[:n], message)
}

func Dial(hello Hello) (net.Conn, Reply, error) {
	var reply Reply
	conn, err := net.Dial("unixpacket", Socket)
	switch {
	case errors.Is(err, fs.ErrNotExist), errors.Is(err, syscall.ECONNREFUSED):
		return nil, reply, errors.New("the yada service is not running\nInstall it with ./install.sh in the project folder.")
	case errors.Is(err, fs.ErrPermission):
		return nil, reply, errors.New("the yada service belongs to another user\nInstall it for yourself with ./install.sh in the project folder.")
	case err != nil:
		return nil, reply, err
	}
	hello.Version = Version
	conn.SetDeadline(time.Now().Add(20 * time.Second))
	if err = Send(conn, hello); err == nil {
		err = Receive(conn, &reply)
	}
	if err != nil {
		conn.Close()
		return nil, reply, fmt.Errorf("the yada service did not answer: %w\nSee: journalctl -u yada", err)
	}
	if reply.Error != "" {
		conn.Close()
		return nil, reply, errors.New(reply.Error)
	}
	conn.SetDeadline(time.Time{})
	return conn, reply, nil
}
