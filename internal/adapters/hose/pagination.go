package hose

import (
	"errors"
	"sort"
	"strings"
)

type transitionResponse struct {
	settled bool
	err     error
}

type transitionState struct {
	before    string
	responses map[string]transitionResponse
}

func newTransitionState() *transitionState {
	return &transitionState{responses: map[string]transitionResponse{}}
}

func (s *transitionState) begin(before string) {
	s.before = before
	s.responses = map[string]transitionResponse{}
}

func (s *transitionState) responseReceived(id string) {
	if _, exists := s.responses[id]; !exists {
		s.responses[id] = transitionResponse{}
	}
}

func (s *transitionState) bodyFinished(id string) {
	response := s.responses[id]
	response.settled = true
	s.responses[id] = response
}

func (s *transitionState) bodyFailed(id string, err error) {
	response := s.responses[id]
	response.settled = true
	response.err = err
	s.responses[id] = response
}

func (s *transitionState) loadingFailed(id string, err error) { s.bodyFailed(id, err) }

func (s *transitionState) ready(after string, quiet bool) bool {
	if s.before == after {
		return false
	}
	if len(s.responses) == 0 {
		return quiet
	}
	for _, response := range s.responses {
		if !response.settled {
			return false
		}
	}
	return true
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
