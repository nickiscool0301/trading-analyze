package validate

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestClamAVScanUsesINSTREAMFramingAndMapsClean(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	serverErr := make(chan error, 1)
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			serverErr <- err
			return
		}
		defer conn.Close()
		reader := bufio.NewReader(conn)
		command, err := reader.ReadBytes(0)
		if err != nil {
			serverErr <- err
			return
		}
		if string(command) != "zINSTREAM\x00" {
			serverErr <- fmt.Errorf("command = %q", command)
			return
		}
		var payload bytes.Buffer
		for {
			var size uint32
			if err := binary.Read(reader, binary.BigEndian, &size); err != nil {
				serverErr <- err
				return
			}
			if size == 0 {
				break
			}
			chunk := make([]byte, size)
			if _, err := io.ReadFull(reader, chunk); err != nil {
				serverErr <- err
				return
			}
			payload.Write(chunk)
		}
		if payload.String() != "payload" {
			serverErr <- fmt.Errorf("payload = %q", payload.Bytes())
			return
		}
		_, err = io.WriteString(conn, "stream: OK\x00")
		serverErr <- err
	}()

	scanner := NewClamAV(listener.Addr().String(), time.Second)
	status, err := scanner.Scan(context.Background(), strings.NewReader("payload"))
	if err != nil || status != ScanClean {
		t.Fatalf("status=%v err=%v", status, err)
	}
	if err := <-serverErr; err != nil {
		t.Fatal(err)
	}
}

func TestClamAVPingRequiresPONG(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	done := make(chan struct{})
	go func() {
		defer close(done)
		conn, acceptErr := listener.Accept()
		if acceptErr != nil {
			return
		}
		defer conn.Close()
		request := make([]byte, 5)
		if _, err := io.ReadFull(conn, request); err == nil && string(request) == "PING\n" {
			_, _ = io.WriteString(conn, "PONG\n")
		}
	}()

	if err := NewClamAV(listener.Addr().String(), time.Second).Ping(context.Background()); err != nil {
		t.Fatalf("ping: %v", err)
	}
	<-done
}

func TestClamAVScanMapsFoundAndError(t *testing.T) {
	for _, test := range []struct {
		name   string
		answer string
		want   ScanStatus
	}{
		{name: "infected", answer: "stream: FOUND\x00", want: ScanInfected},
		{name: "error", answer: "stream: ERROR\x00", want: ScanError},
	} {
		t.Run(test.name, func(t *testing.T) {
			listener, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			defer listener.Close()
			go func() {
				conn, _ := listener.Accept()
				if conn != nil {
					defer conn.Close()
					reader := bufio.NewReader(conn)
					_, _ = reader.ReadBytes(0)
					for {
						var size uint32
						if binary.Read(reader, binary.BigEndian, &size) != nil {
							return
						}
						if size == 0 {
							break
						}
						_, _ = io.CopyN(io.Discard, reader, int64(size))
					}
					io.WriteString(conn, test.answer)
				}
			}()
			status, err := NewClamAV(listener.Addr().String(), time.Second).Scan(context.Background(), strings.NewReader("x"))
			if err != nil || status != test.want {
				t.Fatalf("status=%v err=%v", status, err)
			}
		})
	}
}

func TestClamAVScanHonorsContextDeadline(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	go func() {
		conn, _ := listener.Accept()
		if conn != nil {
			defer conn.Close()
			time.Sleep(200 * time.Millisecond)
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	_, err = NewClamAV(listener.Addr().String(), time.Second).Scan(ctx, strings.NewReader("x"))
	if err == nil || !strings.Contains(err.Error(), "context deadline exceeded") {
		t.Fatalf("error = %v", err)
	}
}

func TestClamAVScanCancellationInterruptsBlockedSocket(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	accepted := make(chan struct{})
	framed := make(chan struct{})
	go func() {
		conn, acceptErr := listener.Accept()
		if acceptErr != nil {
			return
		}
		defer conn.Close()
		close(accepted)
		reader := bufio.NewReader(conn)
		_, _ = reader.ReadBytes(0)
		for {
			var size uint32
			if binary.Read(reader, binary.BigEndian, &size) != nil {
				return
			}
			if size == 0 {
				break
			}
			_, _ = io.CopyN(io.Discard, reader, int64(size))
		}
		close(framed)
		_, _ = io.Copy(io.Discard, reader)
	}()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	result := make(chan error, 1)
	go func() {
		_, scanErr := NewClamAV(listener.Addr().String(), 5*time.Second).Scan(ctx, strings.NewReader("payload"))
		result <- scanErr
	}()
	select {
	case <-accepted:
	case <-time.After(time.Second):
		t.Fatal("scanner did not connect")
	}
	select {
	case <-framed:
	case <-time.After(time.Second):
		t.Fatal("scanner did not finish INSTREAM framing")
	}
	cancel()
	select {
	case scanErr := <-result:
		if !errors.Is(scanErr, context.Canceled) {
			t.Fatalf("error = %v, want context.Canceled", scanErr)
		}
	case <-time.After(time.Second):
		t.Fatal("scan remained blocked after cancellation")
	}
}

func TestClamAVScanCancellationClosesBlockingReader(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	accepted := make(chan struct{})
	go func() {
		conn, acceptErr := listener.Accept()
		if acceptErr != nil {
			return
		}
		defer conn.Close()
		close(accepted)
		_, _ = io.Copy(io.Discard, conn)
	}()
	reader := newBlockingClosableReader()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	result := make(chan error, 1)
	go func() {
		_, scanErr := NewClamAV(listener.Addr().String(), 5*time.Second).Scan(ctx, reader)
		result <- scanErr
	}()
	select {
	case <-accepted:
	case <-time.After(time.Second):
		t.Fatal("scanner did not connect")
	}
	select {
	case <-reader.started:
	case <-time.After(time.Second):
		t.Fatal("scanner did not start reading payload")
	}
	cancel()
	select {
	case scanErr := <-result:
		if !errors.Is(scanErr, context.Canceled) {
			t.Fatalf("error = %v, want context.Canceled", scanErr)
		}
	case <-time.After(time.Second):
		t.Fatal("scan remained blocked on closable reader")
	}
}

type blockingClosableReader struct {
	started   chan struct{}
	closed    chan struct{}
	startOnce sync.Once
	closeOnce sync.Once
}

func newBlockingClosableReader() *blockingClosableReader {
	return &blockingClosableReader{started: make(chan struct{}), closed: make(chan struct{})}
}

func (r *blockingClosableReader) Read([]byte) (int, error) {
	r.startOnce.Do(func() { close(r.started) })
	<-r.closed
	return 0, io.ErrClosedPipe
}

func (r *blockingClosableReader) Close() error {
	r.closeOnce.Do(func() { close(r.closed) })
	return nil
}

type cancelingErrorReader struct {
	cancel context.CancelFunc
}

func (r cancelingErrorReader) Read([]byte) (int, error) {
	r.cancel()
	return 0, errors.New("reader failed")
}

func TestClamAVScanMapsReaderErrorToConcurrentCancellation(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	go func() {
		conn, acceptErr := listener.Accept()
		if acceptErr == nil {
			defer conn.Close()
			_, _ = io.Copy(io.Discard, conn)
		}
	}()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	_, scanErr := NewClamAV(listener.Addr().String(), time.Second).Scan(ctx, cancelingErrorReader{cancel: cancel})
	if !errors.Is(scanErr, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", scanErr)
	}
}

type returnRaceReader struct {
	reader          *bytes.Reader
	returned        atomic.Bool
	closedAfterScan chan struct{}
	closeOnce       sync.Once
}

func newReturnRaceReader() *returnRaceReader {
	return &returnRaceReader{
		reader:          bytes.NewReader([]byte("payload")),
		closedAfterScan: make(chan struct{}),
	}
}

func (r *returnRaceReader) Read(p []byte) (int, error) { return r.reader.Read(p) }

func (r *returnRaceReader) Close() error {
	if r.returned.Load() {
		r.closeOnce.Do(func() { close(r.closedAfterScan) })
	}
	return nil
}

func TestClamAVWatcherDoesNotCloseReaderAfterNormalReturn(t *testing.T) {
	normalReturns := 0
	for i := 0; i < 100; i++ {
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		go func() {
			conn, acceptErr := listener.Accept()
			if acceptErr != nil {
				return
			}
			defer conn.Close()
			reader := bufio.NewReader(conn)
			_, _ = reader.ReadBytes(0)
			for {
				var size uint32
				if binary.Read(reader, binary.BigEndian, &size) != nil {
					return
				}
				if size == 0 {
					break
				}
				_, _ = io.CopyN(io.Discard, reader, int64(size))
			}
			_, _ = io.WriteString(conn, "stream: OK\x00")
			cancel()
		}()
		reader := newReturnRaceReader()
		status, scanErr := NewClamAV(listener.Addr().String(), time.Second).Scan(ctx, reader)
		reader.returned.Store(true)
		cancel()
		listener.Close()
		if scanErr != nil || status != ScanClean {
			continue
		}
		normalReturns++
		select {
		case <-reader.closedAfterScan:
			t.Fatalf("iteration %d: watcher closed reader after Scan returned", i)
		case <-time.After(time.Millisecond):
		}
	}
	if normalReturns == 0 {
		t.Fatal("stress test observed no normal returns")
	}
}
