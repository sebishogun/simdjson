//go:build linux

package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"syscall"
	"time"
)

// Version probing is outside measurements, but still bounded and owns only
// its fresh process group. Canceling preparation never signals other tasks.
func perfVersion(parent context.Context, path string) (string, error) {
	ctx, cancel := context.WithTimeout(parent, 5*time.Second)
	defer cancel()
	cmd := exec.Command(path, "version")
	cmd.Env = []string{"LC_ALL=C", "PERF_CONFIG=/dev/null"}
	var output bytes.Buffer
	cmd.Stdout, cmd.Stderr = &output, &output
	setProcessGroup(cmd)
	if e := ctx.Err(); e != nil {
		return "", e
	}
	if e := cmd.Start(); e != nil {
		return "", e
	}
	defer signalGroup(cmd.Process.Pid, syscall.SIGKILL)
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case e := <-done:
		if e != nil {
			return "", fmt.Errorf("perf version: %w: %s", e, output.String())
		}
		return output.String(), nil
	case <-ctx.Done():
		_, e := stopOwned(cmd, done)
		return "", errors.Join(ctx.Err(), e)
	}
}
