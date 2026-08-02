package fetch

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
)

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
	if seconds, err := strconv.Atoi(value); err == nil && seconds >= 0 {
		return time.Duration(seconds) * time.Second, true
	}
	date, err := http.ParseTime(value)
	if err != nil {
		return 0, false
	}
	if date.Before(now) {
		return 0, true
	}
	return date.Sub(now), true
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
