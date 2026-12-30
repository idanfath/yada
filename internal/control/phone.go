package control

import (
	"bufio"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"

	"yada/internal/adb"
	"yada/internal/config"
)

const (
	serverJar     = "/usr/share/scrcpy/scrcpy-server"
	serverVersion = "3.3.4"
	remoteJar     = "/data/local/tmp/yada-control.jar"
	clipboardMax  = 1<<18 - 14
	sendTimeout   = 2 * time.Second
)

const (
	sendKeycode   = 0
	sendClipboard = 9
	sendUHIDNew   = 12
	sendUHIDInput = 13
)

const (
	receiveClipboard    = 0
	receiveClipboardAck = 1
	receiveUHIDOutput   = 2
)

type tail struct {
	lock sync.Mutex
	data []byte
}

func (t *tail) Write(data []byte) (int, error) {
	t.lock.Lock()
	defer t.lock.Unlock()
	t.data = append(t.data, data...)
	t.data = t.data[max(0, len(t.data)-1000):]
	return len(data), nil
}

func (t *tail) text() string {
	t.lock.Lock()
	defer t.lock.Unlock()
	return strings.TrimSpace(string(t.data))
}

type phone struct {
	conn    net.Conn
	reader  *bufio.Reader
	serial  string
	port    string
	server  *exec.Cmd
	output  tail
	stopped chan struct{}

	lock   sync.Mutex
	failed error
}

func connect(c *config.Config, device config.Device) (*phone, error) {
	serial, err := adb.Serial(c, device)
	if err != nil {
		return nil, err
	}
	p := &phone{serial: serial}
	if err := p.open(); err != nil {
		p.close()
		return nil, fmt.Errorf("%s: %w", device.Name, err)
	}
	return p, nil
}

func (p *phone) open() error {
	id := fmt.Sprintf("%08x", rand.Int32())
	if _, err := adb.Run(p.serial, "push", serverJar, remoteJar); err != nil {
		return err
	}
	p.server = exec.Command("adb", "-s", p.serial, "shell", "CLASSPATH="+remoteJar+
		" app_process / com.genymobile.scrcpy.Server "+serverVersion+" scid="+id+
		" log_level=warn tunnel_forward=true video=false audio=false cleanup=false"+
		" power_on=false send_device_meta=false clipboard_autosync=true")
	p.server.Stdout, p.server.Stderr = &p.output, &p.output
	p.server.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := p.server.Start(); err != nil {
		p.server = nil
		return err
	}
	p.stopped = make(chan struct{})
	go func() { p.server.Wait(); close(p.stopped) }()

	var err error
	if p.port, err = adb.Run(p.serial, "forward", "tcp:0", "localabstract:scrcpy_"+id); err != nil {
		return err
	}
	if err := p.dial(); err != nil {
		return err
	}
	for _, d := range descriptors {
		data, err := hex.DecodeString(d.data)
		if err != nil {
			return err
		}
		message := binary.BigEndian.AppendUint16([]byte{sendUHIDNew}, d.id)
		message = append(message, 0, 0, 0, 0, byte(len(d.name)))
		message = append(message, d.name...)
		message = binary.BigEndian.AppendUint16(message, uint16(len(data)))
		p.send(append(message, data...))
	}
	return p.failure()
}

func (p *phone) dial() error {
	for range 80 {
		conn, err := net.DialTimeout("tcp", "127.0.0.1:"+p.port, 2*time.Second)
		if err != nil {
			return err
		}
		conn.SetReadDeadline(time.Now().Add(2 * time.Second))
		if _, err := conn.Read(make([]byte, 1)); err == nil {
			conn.SetReadDeadline(time.Time{})
			p.conn = conn
			p.start()
			return nil
		}
		conn.Close()
		select {
		case <-p.stopped:
			return fmt.Errorf("the server stopped on the device\n%s", p.output.text())
		case <-time.After(100 * time.Millisecond):
		}
	}
	return fmt.Errorf("the server did not start on the device\n%s", p.output.text())
}

func (p *phone) failure() error {
	p.lock.Lock()
	defer p.lock.Unlock()
	return p.failed
}

func (p *phone) send(data []byte) {
	p.lock.Lock()
	defer p.lock.Unlock()
	if p.failed != nil {
		return
	}
	p.conn.SetWriteDeadline(time.Now().Add(sendTimeout))
	_, p.failed = p.conn.Write(data)
}

func (p *phone) report(id uint16, data []byte) {
	message := binary.BigEndian.AppendUint16([]byte{sendUHIDInput}, id)
	message = binary.BigEndian.AppendUint16(message, uint16(len(data)))
	p.send(append(message, data...))
}

func (p *phone) press(keycode uint32) {
	for action := range byte(2) {
		message := binary.BigEndian.AppendUint32([]byte{sendKeycode, action}, keycode)
		p.send(append(message, make([]byte, 8)...))
	}
}

func (p *phone) setClipboard(text []byte) {
	message := append([]byte{sendClipboard}, make([]byte, 9)...)
	message = binary.BigEndian.AppendUint32(message, uint32(len(text)))
	p.send(append(message, text...))
}

func (p *phone) start() { p.reader = bufio.NewReader(p.conn) }

func (p *phone) next() ([]byte, error) { return readMessage(p.reader) }

func readMessage(r *bufio.Reader) (clipboard []byte, err error) {
	kind, err := r.ReadByte()
	if err != nil {
		return nil, err
	}
	switch kind {
	case receiveClipboard:
		var length uint32
		if err := binary.Read(r, binary.BigEndian, &length); err != nil {
			return nil, err
		}
		if length > clipboardMax+14 {
			return nil, errors.New("unexpected data from the device")
		}
		text := make([]byte, length)
		_, err := io.ReadFull(r, text)
		return text, err
	case receiveClipboardAck:
		_, err := r.Discard(8)
		return nil, err
	case receiveUHIDOutput:
		var header struct{ ID, Length uint16 }
		if err := binary.Read(r, binary.BigEndian, &header); err != nil {
			return nil, err
		}
		_, err := r.Discard(int(header.Length))
		return nil, err
	}
	return nil, errors.New("unexpected data from the device")
}

func (p *phone) close() {
	if p.conn != nil {
		p.conn.Close()
	}
	if p.port != "" {
		adb.Run(p.serial, "forward", "--remove", "tcp:"+p.port)
	}
	adb.Run(p.serial, "shell", "rm", "-f", remoteJar)
	if p.server == nil {
		return
	}
	select {
	case <-p.stopped:
	case <-time.After(2 * time.Second):
		p.server.Process.Kill()
		<-p.stopped
	}
}
