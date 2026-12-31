package daemon

import (
	"errors"
	"log"
	"net"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"yada/internal/protocol"
)

const (
	systemdSocket = 3
	idlePeriod    = 15 * time.Second
	maxDevices    = 8
)

type server struct {
	control  sync.Mutex
	webcams  webcams
	sessions atomic.Int32
}

func Run() error {
	if os.Getenv("LISTEN_FDS") != "1" {
		return errors.New("start this through systemd: systemctl start yada.socket")
	}
	listener, err := net.FileListener(os.NewFile(systemdSocket, "socket"))
	if err != nil {
		return err
	}
	s := &server{webcams: webcams{driver: loopback{}}}
	go s.exitWhenIdle()
	for {
		conn, err := listener.Accept()
		if err != nil {
			return err
		}
		s.sessions.Add(1)
		go func() {
			defer s.sessions.Add(-1)
			defer conn.Close()
			s.serve(conn)
		}()
	}
}

func (s *server) exitWhenIdle() {
	quiet := 0
	for range time.Tick(idlePeriod) {
		if s.sessions.Load() > 0 || !s.webcams.idle() {
			quiet = 0
		} else if quiet++; quiet == 2 {
			os.Exit(0)
		}
	}
}

func (s *server) serve(conn net.Conn) {
	var hello protocol.Hello
	conn.SetDeadline(time.Now().Add(protocol.Timeout))
	if protocol.Receive(conn, &hello) != nil {
		return
	}
	conn.SetDeadline(time.Time{})
	switch {
	case hello.Version != protocol.Version:
		refuse(conn, errors.New("yada and its service have different versions\nRun ./install.sh in the project folder."))
	case hello.Kind == protocol.KindControl:
		s.serveControl(conn, hello)
	case hello.Kind == protocol.KindWebcams:
		s.serveWebcams(conn, hello)
	default:
		refuse(conn, errors.New("unknown request"))
	}
}

func refuse(conn net.Conn, err error) { protocol.Send(conn, protocol.Reply{Error: err.Error()}) }

func (s *server) serveControl(conn net.Conn, hello protocol.Hello) {
	if hello.Devices < 1 || hello.Devices > maxDevices {
		refuse(conn, errors.New("control works with 1 to 8 devices"))
		return
	}
	if !s.control.TryLock() {
		refuse(conn, errors.New("yada control is already running"))
		return
	}
	defer s.control.Unlock()
	session := newSwitcher(conn, hello.Devices)
	names := session.scan()
	if len(names) == 0 {
		session.close()
		refuse(conn, errors.New("no keyboard or mouse found"))
		return
	}
	if protocol.Send(conn, protocol.Reply{Inputs: names}) != nil {
		session.close()
		return
	}
	if err := session.run(); !errors.Is(err, errClosed) {
		log.Print("control ended: ", err)
	}
}

func (s *server) serveWebcams(conn net.Conn, hello protocol.Hello) {
	if err := s.webcams.acquire(hello.Names); err != nil {
		log.Print(err)
		refuse(conn, err)
		return
	}
	defer s.webcams.release()
	if protocol.Send(conn, protocol.Reply{}) == nil {
		conn.Read(make([]byte, 1))
	}
}
