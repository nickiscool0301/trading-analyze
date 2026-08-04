package testutil

import (
	"bufio"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"sync"
	"testing"
)

type ClamAVMode string

const (
	ClamAVClean    ClamAVMode = "clean"
	ClamAVInfected ClamAVMode = "infected"
	ClamAVError    ClamAVMode = "error"
)

type ClamAVServer struct {
	listener net.Listener
	mu       sync.RWMutex
	mode     ClamAVMode
}

func NewClamAV(t *testing.T) *ClamAVServer {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(fmt.Errorf("listen fake ClamAV: %w", err))
	}
	server := &ClamAVServer{listener: listener, mode: ClamAVClean}
	t.Cleanup(func() { _ = server.Close() })
	go server.serve()
	return server
}

func (s *ClamAVServer) Address() string { return s.listener.Addr().String() }

func (s *ClamAVServer) SetMode(mode ClamAVMode) {
	s.mu.Lock()
	s.mode = mode
	s.mu.Unlock()
}

func (s *ClamAVServer) Close() error { return s.listener.Close() }

func (s *ClamAVServer) serve() {
	for {
		conn, err := s.listener.Accept()
		if err != nil {
			return
		}
		go s.handle(conn)
	}
}

func (s *ClamAVServer) handle(conn net.Conn) {
	defer conn.Close()
	reader := bufio.NewReader(conn)
	prefix := make([]byte, 5)
	if _, err := io.ReadFull(reader, prefix); err != nil {
		return
	}
	command := string(prefix)
	if command != "PING\n" {
		suffix := make([]byte, len("zINSTREAM\x00")-len(prefix))
		if _, err := io.ReadFull(reader, suffix); err != nil {
			return
		}
		command += string(suffix)
	}
	switch command {
	case "PING\n":
		_, _ = io.WriteString(conn, "PONG\n")
	case "zINSTREAM\x00":
		for {
			var size [4]byte
			if _, err := io.ReadFull(reader, size[:]); err != nil {
				return
			}
			length := binary.BigEndian.Uint32(size[:])
			if length == 0 {
				break
			}
			if _, err := io.CopyN(io.Discard, reader, int64(length)); err != nil {
				return
			}
		}
		s.mu.RLock()
		mode := s.mode
		s.mu.RUnlock()
		switch mode {
		case ClamAVInfected:
			_, _ = io.WriteString(conn, "stream: Eicar-SYMBOLIC FOUND\x00")
		case ClamAVError:
			_, _ = io.WriteString(conn, "stream: ERROR\x00")
		default:
			_, _ = io.WriteString(conn, "stream: OK\x00")
		}
	}
}
