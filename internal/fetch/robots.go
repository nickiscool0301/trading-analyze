package fetch

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/temoto/robotstxt"
)

type robotsEntry struct {
	expires time.Time
	data    *robotstxt.RobotsData
	blocked bool
}

func (c *Client) checkRobots(ctx context.Context, target *url.URL) error {
	if c.robotsDisabled {
		return nil
	}
	host := normalizeHost(target)
	now := c.now()
	c.hostsMu.Lock()
	entry, ok := c.robots[host]
	if ok && now.Before(entry.expires) {
		c.hostsMu.Unlock()
		if entry.blocked {
			return newClassifiedError(ErrorTransient, errorsRobotsUnavailable)
		}
		if entry.data != nil && !entry.data.TestAgent(target.Path, c.userAgent) {
			return ErrRobotsDisallowed
		}
		return nil
	}
	c.hostsMu.Unlock()

	robotsURL := *target
	robotsURL.Path, robotsURL.RawPath, robotsURL.RawQuery, robotsURL.Fragment = "/robots.txt", "", "", ""
	response, err := c.doRequestRaw(ctx, &robotsURL, nil)
	if err != nil {
		if ClassOf(err) == ErrorTransient {
			c.hostsMu.Lock()
			c.robots[host] = robotsEntry{expires: now.Add(c.robotsRetryWindow), blocked: true}
			c.hostsMu.Unlock()
		}
		return err
	}
	body, readErr := io.ReadAll(response.Body)
	closeErr := response.Body.Close()
	if readErr != nil {
		return newClassifiedError(ErrorTransient, readErr)
	}
	if closeErr != nil {
		return newClassifiedError(ErrorTransient, closeErr)
	}
	if response.StatusCode == http.StatusNotFound {
		c.hostsMu.Lock()
		c.robots[host] = robotsEntry{expires: now.Add(24 * time.Hour)}
		c.hostsMu.Unlock()
		return nil
	}
	if class := classifyStatus(response.StatusCode); class != ErrorPermanent {
		failure := newClassifiedError(class, errors.New(http.StatusText(response.StatusCode)))
		if class == ErrorTransient {
			c.hostsMu.Lock()
			c.robots[host] = robotsEntry{expires: now.Add(c.robotsRetryWindow), blocked: true}
			c.hostsMu.Unlock()
		}
		return failure
	}
	data, parseErr := robotstxt.FromStatusAndBytes(response.StatusCode, body)
	if parseErr != nil {
		return newClassifiedError(ErrorTransient, parseErr)
	}
	c.hostsMu.Lock()
	c.robots[host] = robotsEntry{expires: now.Add(24 * time.Hour), data: data}
	c.hostsMu.Unlock()
	if !data.TestAgent(target.Path, c.userAgent) {
		return ErrRobotsDisallowed
	}
	return nil
}

var errorsRobotsUnavailable = &robotsUnavailableError{}

type robotsUnavailableError struct{}

func (*robotsUnavailableError) Error() string { return "robots.txt temporarily unavailable" }

func normalizeHost(u *url.URL) string {
	return strings.ToLower(strings.TrimSuffix(u.Host, "."))
}
