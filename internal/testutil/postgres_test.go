package testutil

import (
	"errors"
	"testing"
)

func TestIsDockerUnavailable(t *testing.T) {
	tests := []struct {
		name string
		err  string
		want bool
	}{
		{name: "Docker API unavailable", err: "failed to connect to the Docker API at unix:///var/run/docker.sock", want: true},
		{name: "daemon unavailable", err: "Cannot connect to the Docker daemon", want: true},
		{name: "permission denied", err: "permission denied while accessing Docker socket", want: false},
		{name: "invalid configuration", err: "invalid DOCKER_HOST configuration", want: false},
		{name: "CLI failure", err: "docker: unknown command info", want: false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := isDockerUnavailable(errors.New(test.err)); got != test.want {
				t.Fatalf("isDockerUnavailable(%q) = %v, want %v", test.err, got, test.want)
			}
		})
	}
}
