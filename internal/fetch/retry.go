package fetch

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const maxBackoff = 30 * time.Second
const maxDuration = time.Duration(1<<63 - 1)

func exponentialBackoff(base time.Duration, attempt int) time.Duration {
	if base <= 0 || attempt <= 0 {
		return 0
	}
	if base >= maxBackoff {
		return maxBackoff
	}
	delay := base
	for i := 1; i < attempt; i++ {
		if delay > maxBackoff/2 {
			return maxBackoff
		}
		delay *= 2
	}
	if delay > maxBackoff {
		return maxBackoff
	}
	return delay
}

func classifyStatus(code int) ErrorClass {
	switch {
	case code == http.StatusTooManyRequests || code >= 500:
		return ErrorTransient
	case code == http.StatusNotFound || code == http.StatusGone:
		return ErrorGone
	case code == http.StatusForbidden || code == http.StatusUnauthorized:
		return ErrorAccessBlocked
	default:
		return ErrorPermanent
	}
}

func parseRetryAfter(value string, now time.Time) (time.Duration, bool) {
	value = strings.TrimSpace(value)
	if seconds, err := strconv.ParseInt(value, 10, 64); err == nil && seconds >= 0 {
		return retryAfterSeconds(uint64(seconds))
	}
	if value != "" && strings.Trim(value, "0123456789") == "" {
		return maxDuration, true
	}
	date, err := http.ParseTime(value)
	if err != nil {
		return 0, false
	}
	if date.Before(now) {
		return 0, true
	}
	seconds := date.Unix() - now.Unix()
	if seconds < 0 || seconds > int64(maxDuration/time.Second) {
		return maxDuration, true
	}
	delay := time.Duration(seconds) * time.Second
	nanos := date.Nanosecond() - now.Nanosecond()
	if nanos < 0 {
		if delay > 0 {
			delay -= time.Second
		}
		nanos += int(time.Second)
	}
	if delay > maxDuration-time.Duration(nanos) {
		return maxDuration, true
	}
	return delay + time.Duration(nanos), true
}

func retryAfterSeconds(seconds uint64) (time.Duration, bool) {
	if seconds > uint64(maxDuration/time.Second) {
		return maxDuration, true
	}
	return time.Duration(seconds) * time.Second, true
}

func isTransientNetworkError(err error) bool {
	if err == nil || isTLSError(err) {
		return false
	}
	var netErr interface {
		Timeout() bool
		Temporary() bool
	}
	return errors.As(err, &netErr) && (netErr.Timeout() || netErr.Temporary())
}
