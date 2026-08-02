package validate

import (
	"bufio"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"strings"
	"time"
)

type ClamAV struct {
	address string
	timeout time.Duration
}

func NewClamAV(address string, timeout time.Duration) ClamAV {
	return ClamAV{address: address, timeout: timeout}
}

func (c ClamAV) Scan(ctx context.Context, r io.Reader) (ScanStatus, error) {
	dialer := net.Dialer{Timeout: c.timeout}
	conn, err := dialer.DialContext(ctx, "tcp", c.address)
	if err != nil {
		return ScanError, err
	}
	defer conn.Close()
	stopClose := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			_ = conn.Close()
		case <-stopClose:
		}
	}()
	defer close(stopClose)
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
			return ScanError, readErr
		}
	}
	if _, err := conn.Write([]byte{0, 0, 0, 0}); err != nil {
		return ScanError, scanContextError(ctx, err)
	}
	response, err := bufio.NewReader(conn).ReadString('\n')
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ScanError, ctxErr
		}
		if deadline, ok := ctx.Deadline(); ok && !time.Now().Before(deadline) {
			return ScanError, context.DeadlineExceeded
		}
		return ScanError, scanContextError(ctx, err)
	}
	switch {
	case strings.HasSuffix(response, " OK\n"):
		return ScanClean, nil
	case strings.HasSuffix(response, " FOUND\n"):
		return ScanInfected, nil
	case strings.HasSuffix(response, " ERROR\n"):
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
