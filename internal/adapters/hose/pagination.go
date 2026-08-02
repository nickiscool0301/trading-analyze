package hose

import (
	"errors"
	"sort"
	"strings"
	"time"
)

type transitionResponse struct {
	settled bool
	err     error
}

type transitionState struct {
	before        string
	responses     map[string]transitionResponse
	lastActivity  time.Time
	pageChangedAt time.Time
}

func newTransitionState() *transitionState {
	return &transitionState{responses: map[string]transitionResponse{}}
}

func (s *transitionState) begin(before string) {
	s.beginAt(before, time.Now())
}

func (s *transitionState) beginAt(before string, now time.Time) {
	s.before = before
	s.responses = map[string]transitionResponse{}
	s.lastActivity = now
	s.pageChangedAt = time.Time{}
}

func (s *transitionState) responseReceived(id string) {
	s.responseReceivedAt(id, time.Now())
}

func (s *transitionState) responseReceivedAt(id string, now time.Time) {
	s.networkActivityAt(now)
	if _, exists := s.responses[id]; !exists {
		s.responses[id] = transitionResponse{}
	}
}

func (s *transitionState) networkActivityAt(now time.Time) { s.lastActivity = now }

func (s *transitionState) bodyFinished(id string) {
	s.bodyFinishedAt(id, time.Now())
}

func (s *transitionState) bodyFinishedAt(id string, now time.Time) {
	response := s.responses[id]
	response.settled = true
	s.responses[id] = response
	s.lastActivity = now
}

func (s *transitionState) bodyFailed(id string, err error) {
	s.bodyFailedAt(id, err, time.Now())
}

func (s *transitionState) bodyFailedAt(id string, err error, now time.Time) {
	response := s.responses[id]
	response.settled = true
	response.err = err
	s.responses[id] = response
	s.lastActivity = now
}

func (s *transitionState) loadingFailed(id string, err error) { s.bodyFailed(id, err) }

func (s *transitionState) ready(after string, quiet bool) bool {
	if len(s.responses) == 0 {
		return after != s.before && quiet
	}
	if after != s.before && s.pageChangedAt.IsZero() {
		s.pageChangedAt = time.Now()
	}
	return s.readyAt(after, time.Now(), 0)
}

func (s *transitionState) readyAt(after string, now time.Time, quietPeriod time.Duration) bool {
	if s.before == after {
		return false
	}
	if s.pageChangedAt.IsZero() {
		s.pageChangedAt = now
		return false
	}
	for _, response := range s.responses {
		if !response.settled {
			return false
		}
	}
	quietSince := s.lastActivity
	if s.pageChangedAt.After(quietSince) {
		quietSince = s.pageChangedAt
	}
	return !now.Before(quietSince.Add(quietPeriod))
}

func (s *transitionState) error() error {
	ids := make([]string, 0)
	for id, response := range s.responses {
		if response.err != nil {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	if len(ids) == 0 {
		return nil
	}
	parts := make([]string, 0, len(ids))
	for _, id := range ids {
		parts = append(parts, id+": "+s.responses[id].err.Error())
	}
	return errors.New(strings.Join(parts, "; "))
}
