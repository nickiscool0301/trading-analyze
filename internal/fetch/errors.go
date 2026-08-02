package fetch

import (
	"errors"
	"fmt"
)

type ErrorClass string

const (
	ErrorTransient     ErrorClass = "transient"
	ErrorGone          ErrorClass = "gone"
	ErrorAccessBlocked ErrorClass = "access_blocked"
	ErrorTLS           ErrorClass = "tls"
	ErrorPermanent     ErrorClass = "permanent"
)

var (
	ErrTransient        = errors.New("transient fetch failure")
	ErrGone             = errors.New("resource gone")
	ErrAccessBlocked    = errors.New("access blocked")
	ErrTLS              = errors.New("TLS verification failure")
	ErrPermanent        = errors.New("permanent fetch failure")
	ErrRobotsDisallowed = errors.New("robots.txt disallows crawling")
	ErrInvalidURL       = errors.New("invalid fetch URL")
)

type classifiedError struct {
	class ErrorClass
	err   error
}

func newClassifiedError(class ErrorClass, err error) error {
	if err == nil {
		err = errors.New(string(class))
	}
	return &classifiedError{class: class, err: err}
}

func (e *classifiedError) Error() string { return fmt.Sprintf("%s: %v", e.class, e.err) }
func (e *classifiedError) Unwrap() error { return e.err }
func (e *classifiedError) Is(target error) bool {
	switch e.class {
	case ErrorTransient:
		return target == ErrTransient
	case ErrorGone:
		return target == ErrGone
	case ErrorAccessBlocked:
		return target == ErrAccessBlocked
	case ErrorTLS:
		return target == ErrTLS
	case ErrorPermanent:
		return target == ErrPermanent
	default:
		return false
	}
}

func ClassOf(err error) ErrorClass {
	var classified *classifiedError
	if errors.As(err, &classified) {
		return classified.class
	}
	return ""
}

func StatusOf(err error) (int, bool) {
	var responseErr *responseError
	if !errors.As(err, &responseErr) || responseErr.statusCode == 0 {
		return 0, false
	}
	return responseErr.statusCode, true
}
