package validate

import (
	"bufio"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"time"
)

type ClamAV struct {
	address string
	timeout time.Duration
}

func NewClamAV(address string, timeout time.Duration) ClamAV {
	return ClamAV{address: address, timeout: timeout}
}

func (c ClamAV) Ping(ctx context.Context) error {
	dialer := net.Dialer{Timeout: c.timeout}
	conn, err := dialer.DialContext(ctx, "tcp", c.address)
	if err != nil {
		return err
	}
	defer conn.Close()
	deadline := time.Now().Add(c.timeout)
	if contextDeadline, ok := ctx.Deadline(); ok && contextDeadline.Before(deadline) {
		deadline = contextDeadline
	}
	if err := conn.SetDeadline(deadline); err != nil {
		return scanContextError(ctx, err)
	}
	if _, err := io.WriteString(conn, "PING\n"); err != nil {
		return scanContextError(ctx, err)
	}
	response, err := bufio.NewReader(conn).ReadString('\n')
	if err != nil {
		return scanContextError(ctx, err)
	}
	if strings.TrimSpace(response) != "PONG" {
		return fmt.Errorf("clamav: unexpected ping response %q", response)
	}
	return nil
}

func (c ClamAV) Scan(ctx context.Context, r io.Reader) (ScanStatus, error) {
	dialer := net.Dialer{Timeout: c.timeout}
	conn, err := dialer.DialContext(ctx, "tcp", c.address)
	if err != nil {
		return ScanError, err
	}
	stopClose := make(chan struct{})
	watcherDone := make(chan struct{})
	var finishMu sync.Mutex
	finished := false
	readerCloser, canCloseReader := r.(io.Closer)
	// A non-closable reader blocked in Read cannot be interrupted through io.Reader alone.
	go func() {
		defer close(watcherDone)
		select {
		case <-ctx.Done():
			finishMu.Lock()
			defer finishMu.Unlock()
			if finished {
				return
			}
			_ = conn.Close()
			if canCloseReader {
				_ = readerCloser.Close()
			}
		case <-stopClose:
		}
	}()
	defer func() {
		finishMu.Lock()
		finished = true
		close(stopClose)
		finishMu.Unlock()
		<-watcherDone
		_ = conn.Close()
	}()
	deadline := time.Now().Add(c.timeout)
	if contextDeadline, ok := ctx.Deadline(); ok && contextDeadline.Before(deadline) {
		deadline = contextDeadline
	}
	if err := conn.SetDeadline(deadline); err != nil {
		return ScanError, scanContextError(ctx, err)
	}
	if _, err := io.WriteString(conn, "zINSTREAM\x00"); err != nil {
		return ScanError, scanContextError(ctx, err)
	}
	chunk := make([]byte, 32*1024)
	for {
		if err := ctx.Err(); err != nil {
			return ScanError, err
		}
		n, readErr := r.Read(chunk)
		if err := ctx.Err(); err != nil {
			return ScanError, err
		}
		if n > 0 {
			var size [4]byte
			binary.BigEndian.PutUint32(size[:], uint32(n))
			if _, err := conn.Write(size[:]); err != nil {
				return ScanError, scanContextError(ctx, err)
			}
			if _, err := conn.Write(chunk[:n]); err != nil {
				return ScanError, scanContextError(ctx, err)
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return ScanError, scanContextError(ctx, readErr)
		}
	}
	if _, err := conn.Write([]byte{0, 0, 0, 0}); err != nil {
		return ScanError, scanContextError(ctx, err)
	}
	// The z-prefixed protocol uses NUL-terminated responses.
	response, err := bufio.NewReader(conn).ReadString('\x00')
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ScanError, ctxErr
		}
		if deadline, ok := ctx.Deadline(); ok && !time.Now().Before(deadline) {
			return ScanError, context.DeadlineExceeded
		}
		return ScanError, scanContextError(ctx, err)
	}
	response = strings.TrimSuffix(response, "\x00")
	switch {
	case strings.HasSuffix(response, " OK"):
		return ScanClean, nil
	case strings.HasSuffix(response, " FOUND"):
		return ScanInfected, nil
	case strings.HasSuffix(response, " ERROR"):
		return ScanError, nil
	default:
		return ScanError, fmt.Errorf("clamav: unexpected response %q", response)
	}
}

func scanContextError(ctx context.Context, err error) error {
	if ctxErr := ctx.Err(); ctxErr != nil {
		return ctxErr
	}
	return err
}
