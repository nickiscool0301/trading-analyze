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

type robotsFlight struct {
	done chan struct{}
}

func (c *Client) checkRobots(ctx context.Context, target *url.URL) error {
	if c.robotsDisabled {
		return nil
	}
	host := normalizeHost(target)
	for {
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
		if flight := c.robotsFlights[host]; flight != nil {
			c.hostsMu.Unlock()
			select {
			case <-flight.done:
				continue
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		flight := &robotsFlight{done: make(chan struct{})}
		c.robotsFlights[host] = flight
		c.hostsMu.Unlock()

		err := c.fetchRobots(ctx, target, host, now)
		c.hostsMu.Lock()
		delete(c.robotsFlights, host)
		close(flight.done)
		c.hostsMu.Unlock()
		return err
	}
}

func (c *Client) fetchRobots(ctx context.Context, target *url.URL, host string, now time.Time) error {
	robotsURL := *target
	robotsURL.Path, robotsURL.RawPath, robotsURL.RawQuery, robotsURL.Fragment = "/robots.txt", "", "", ""
	response, err := c.doRequestHops(ctx, &robotsURL, nil, false)
	if err != nil {
		if ClassOf(err) == ErrorTransient {
			c.cacheRobotsBlocked(host, now)
			return newRobotsTransient(err)
		}
		return err
	}
	body, readErr := io.ReadAll(response.Body)
	closeErr := response.Body.Close()
	if readErr != nil {
		c.cacheRobotsBlocked(host, now)
		return newRobotsTransient(readErr)
	}
	if closeErr != nil {
		c.cacheRobotsBlocked(host, now)
		return newRobotsTransient(closeErr)
	}
	if response.StatusCode == http.StatusNotFound {
		c.hostsMu.Lock()
		c.robots[host] = robotsEntry{expires: now.Add(24 * time.Hour)}
		c.hostsMu.Unlock()
		return nil
	}
	if class := classifyStatus(response.StatusCode); class != ErrorPermanent {
		failure := &responseError{err: newClassifiedError(class, errors.New(http.StatusText(response.StatusCode))), statusCode: response.StatusCode}
		if class == ErrorTransient {
			c.cacheRobotsBlocked(host, now)
			return newRobotsTransient(failure)
		}
		return failure
	}
	data, parseErr := robotstxt.FromStatusAndBytes(response.StatusCode, body)
	if parseErr != nil {
		c.cacheRobotsBlocked(host, now)
		return newRobotsTransient(parseErr)
	}
	c.hostsMu.Lock()
	c.robots[host] = robotsEntry{expires: now.Add(24 * time.Hour), data: data}
	c.hostsMu.Unlock()
	if !data.TestAgent(target.Path, c.userAgent) {
		return ErrRobotsDisallowed
	}
	return nil
}

func (c *Client) cacheRobotsBlocked(host string, now time.Time) {
	c.hostsMu.Lock()
	c.robots[host] = robotsEntry{expires: now.Add(c.robotsRetryWindow), blocked: true}
	c.hostsMu.Unlock()
}

func newRobotsTransient(err error) error {
	return newClassifiedError(ErrorTransient, errors.Join(errorsRobotsUnavailable, err))
}

var errorsRobotsUnavailable = &robotsUnavailableError{}

type robotsUnavailableError struct{}

func (*robotsUnavailableError) Error() string { return "robots.txt temporarily unavailable" }

func normalizeHost(u *url.URL) string {
	return strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
}
