//go:build !linux

package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"time"
)

func newObserver() (observer, error) {
	return nil, fmt.Errorf("benchsession requires Linux /proc for background monitoring and process-group cleanup")
}
func lockSession() (func(), error) {
	return nil, fmt.Errorf("benchsession execution requires Linux flock")
}
func perfVersion(context.Context, string) (string, error) {
	return "", fmt.Errorf("perf execution requires Linux")
}
func sameChangeTime(a, b os.FileInfo) bool { return true }
func terminationSignals() []os.Signal      { return []os.Signal{os.Interrupt} }
func executeProcess(_ context.Context, _ *exec.Cmd, _ observer, _, _ time.Duration, _ func(telemetry) error, r *jobRecord) {
	r.Error = "benchsession execution requires Linux"
}

func childrenSeconds() (float64, error) { return 0, fmt.Errorf("requires Linux child CPU accounting") }

func currentOrchestratorIdentities() (map[processIdentity]bool, []string) { return nil, nil }
