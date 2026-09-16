//go:build linux

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"reflect"
	"syscall"
	"time"
)

func terminationSignals() []os.Signal { return []os.Signal{os.Interrupt, syscall.SIGTERM} }
func setProcessGroup(cmd *exec.Cmd)   { cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} }
func signalGroup(pid int, signal syscall.Signal) error {
	if pid <= 1 || pid == syscall.Getpgrp() {
		return fmt.Errorf("refusing invalid owned process group %d", pid)
	}
	e := syscall.Kill(-pid, signal)
	if e == syscall.ESRCH {
		return nil
	}
	return e
}
func liveGroup(s hostSnapshot, pid int) bool {
	for _, p := range s.Processes {
		if p.Group == pid && p.State != "Z" && p.State != "X" {
			return true
		}
	}
	return false
}

// The command starts in a fresh group; descendants inherit it. Never signal by
// executable name, user, or host load. Even after the leader exits, clean up
// descendants in that same group before allowing another measurement.
func stopOwned(cmd *exec.Cmd, done <-chan error) (error, error) {
	termErr := signalGroup(cmd.Process.Pid, syscall.SIGTERM)
	timer := time.NewTimer(500 * time.Millisecond)
	defer timer.Stop()
	select {
	case e := <-done:
		return e, errors.Join(termErr, signalGroup(cmd.Process.Pid, syscall.SIGKILL))
	case <-timer.C:
		killErr := signalGroup(cmd.Process.Pid, syscall.SIGKILL)
		timer.Reset(2 * time.Second)
		select {
		case e := <-done:
			return e, errors.Join(termErr, killErr)
		case <-timer.C:
			return nil, errors.Join(termErr, killErr, fmt.Errorf("owned process did not reap after SIGKILL"))
		}
	}
}

// Keep deadlines on Go's monotonic clock while aligning them to /proc's UTC
// observation timestamp. Function-entry scheduling alone could shorten a
// window if the caller was descheduled before Snapshot captured its timestamp.
// Synthetic observers may use an independent timeline; retain call start then.
func observationWall(callStarted time.Time, observedUTC time.Time) time.Time {
	delta := observedUTC.Sub(callStarted.UTC())
	if delta >= 0 && delta <= time.Since(callStarted) {
		return callStarted.Add(delta)
	}
	return callStarted
}
func executeProcess(ctx context.Context, cmd *exec.Cmd, obs observer, interval, limit time.Duration, log func(telemetry) error, r *jobRecord) {
	windowWall := time.Now()
	start, e := obs.Snapshot()
	if e != nil {
		r.Error = e.Error()
		return
	}
	windowWall = observationWall(windowWall, start.At)
	ownStart, e := obs.SelfSeconds()
	if e != nil {
		r.Error = e.Error()
		return
	}
	r.Start = &start
	startBlocked := classifyBlocked(start, -1, os.Getpid())
	r.StartIOWaiters = startBlocked.External
	r.StartKernelWaiters = startBlocked.Kernel
	if len(r.StartIOWaiters) > 0 {
		addNoise(r, "unrelated userspace task blocked")
	}
	r.Started = time.Now().UTC()
	if e = ctx.Err(); e != nil {
		r.Error = e.Error()
		return
	}
	setProcessGroup(cmd)
	if launcher, ok := obs.(interface{ startOwned(*exec.Cmd) error }); ok {
		e = launcher.startOwned(cmd)
	} else {
		e = cmd.Start()
	}
	if e != nil {
		r.Error = e.Error()
		return
	}
	// Cleanup cannot depend on a successful /proc read: the leader may exit
	// before the first telemetry tick while leaving descendants behind. The
	// leader is waited for below; always signal any remaining owned group on
	// return, including when the final observation itself fails.
	defer func() {
		if owner, ok := obs.(interface{ releaseOwned(int) }); ok {
			defer owner.releaseOwned(cmd.Process.Pid)
		}
		if e := signalGroup(cmd.Process.Pid, syscall.SIGKILL); e != nil {
			if r.Error != "" {
				r.Error += "; "
			}
			r.Error += "owned group cleanup: " + e.Error()
		}
	}()
	done := make(chan error, 1)
	reaped := make(chan time.Time, 1)
	go func() { e := cmd.Wait(); reaped <- time.Now().UTC(); done <- e }()
	// One-shot deadlines start at the preceding observation, avoiding both
	// short ticker catch-up intervals and quantized CPU spikes at process exit.
	next := time.NewTimer(max(0, time.Until(windowWall.Add(interval))))
	defer next.Stop()
	timeout := time.NewTimer(limit)
	defer timeout.Stop()
	previous := start
	var waitErr, errorDuring error
	checkState := func(current hostSnapshot) blockedTasks {
		if !reflect.DeepEqual(start.Governor, current.Governor) {
			addNoise(r, "CPU governor changed")
		}
		if start.Affinity != current.Affinity {
			addNoise(r, "controller CPU affinity changed")
		}
		blocked := classifyBlocked(current, cmd.Process.Pid, os.Getpid())
		if len(blocked.External) > 0 {
			addNoise(r, "unrelated userspace task blocked")
		}
		return blocked
	}
	var orchestrator map[processIdentity]bool
	if provider, ok := obs.(interface {
		exclusions() map[processIdentity]bool
	}); ok {
		orchestrator = provider.exclusions()
	}
	observe := func(postExit bool) error {
		observedWall := time.Now()
		current, e := obs.Snapshot()
		if e != nil {
			return e
		}
		var intermediate []hostSnapshot
		if r.Exit != nil {
			intermediate = []hostSnapshot{*r.Exit}
		}
		cores, active := backgroundExcluding(previous, current, cmd.Process.Pid, orchestrator, os.Getpid(), obs.TickRate(), intermediate...)
		blocked := checkState(current)
		if r.Exit != nil {
			if current.At.Before(r.Exit.At) || (current.IOTotals != nil && r.Exit.IOTotals != nil && (current.IOTotals.Some < r.Exit.IOTotals.Some || current.IOTotals.Full < r.Exit.IOTotals.Full)) {
				return fmt.Errorf("host clock/I/O counters moved backwards after process exit")
			}
		}
		previousBlocked := classifyBlocked(previous, cmd.Process.Pid, os.Getpid())
		// The attribution below uses every endpoint of the window, so the
		// emitted owned evidence must be that same union or a valid owned
		// stall could be reported without any corroborating task.
		ownedTasks := mergeActivities(blocked.Owned, previousBlocked.Owned)
		var stall *ioStallInterval
		if r.Exit != nil {
			exitBlocked := classifyBlocked(*r.Exit, cmd.Process.Pid, os.Getpid())
			ownedTasks = mergeActivities(ownedTasks, exitBlocked.Owned)
			stall, e = ioPressureThroughExit(previous, *r.Exit, current, len(ownedTasks) > 0)
		} else {
			stall, e = ioPressureChange(previous, current, len(ownedTasks) > 0)
		}
		if e != nil {
			return e
		}
		recordIOInterval(r, stall)
		if cores > r.PeakBackground {
			r.PeakBackground = cores
		}
		r.TelemetrySamples++
		r.End = &current
		windowStarted := previous.At
		previous = current
		windowWall = observationWall(observedWall, current.At)
		return log(telemetry{WindowStarted: windowStarted, PostExit: postExit, Host: current, BackgroundCores: cores, Active: active, IOWaiters: blocked.External, KernelWaiters: blocked.Kernel, OwnedWaiters: ownedTasks, IOStall: stall, IOUnavailable: stall == nil || stall.LowerBound})
	}
	running := true
	for running {
		select {
		case waitErr = <-done:
			running = false
		case <-ctx.Done():
			errorDuring = ctx.Err()
			var cleanup error
			waitErr, cleanup = stopOwned(cmd, done)
			errorDuring = errors.Join(errorDuring, cleanup)
			running = false
		case <-timeout.C:
			r.TimedOut = true
			errorDuring = fmt.Errorf("process timeout after %s", limit)
			var cleanup error
			waitErr, cleanup = stopOwned(cmd, done)
			errorDuring = errors.Join(errorDuring, cleanup)
			running = false
		case <-next.C:
			// A ready exit takes precedence over another scheduled observation.
			// This keeps leak checks prompt when both channels become ready.
			select {
			case waitErr = <-done:
				running = false
				continue
			default:
			}
			if e = observe(false); e != nil {
				errorDuring = e
				var cleanup error
				waitErr, cleanup = stopOwned(cmd, done)
				errorDuring = errors.Join(errorDuring, cleanup)
				running = false
			} else {
				next.Reset(max(0, time.Until(windowWall.Add(interval))))
			}
		}
	}
	select {
	case r.Finished = <-reaped:
	default:
		r.Finished = time.Now().UTC()
	}
	// Check and terminate survivors immediately. Waiting for the CPU window
	// first could let a leaked worker disappear and falsely make the job valid.
	exit, exitErr := obs.Snapshot()
	if exitErr != nil {
		errorDuring = errors.Join(errorDuring, exitErr, signalGroup(cmd.Process.Pid, syscall.SIGKILL))
	} else {
		r.Exit = &exit
		checkState(exit)
		if _, e := ioPressureChange(previous, exit, false); e != nil {
			errorDuring = errors.Join(errorDuring, e)
		}
		if liveGroup(exit, cmd.Process.Pid) {
			errorDuring = errors.Join(errorDuring, fmt.Errorf("owned descendants survived process exit"), signalGroup(cmd.Process.Pid, syscall.SIGKILL))
		}
	}
	if cmd.ProcessState != nil {
		exit := cmd.ProcessState.ExitCode()
		r.ExitCode = &exit
	}
	if waitErr != nil {
		errorDuring = errors.Join(errorDuring, waitErr)
	}
	if e := ctx.Err(); e != nil {
		errorDuring = errors.Join(errorDuring, e)
	}
	if errorDuring == nil {
		// Complete the existing sampling window, at most one interval beyond
		// exit. External work during this extension remains conservatively part
		// of CPU/I/O decisions. Finished continues to denote cmd.Wait completion.
		next.Stop()
		next.Reset(max(0, time.Until(windowWall.Add(interval))))
		select {
		case <-ctx.Done():
			errorDuring = ctx.Err()
		case <-next.C:
			errorDuring = observe(true)
		}
		if e := ctx.Err(); e != nil {
			errorDuring = errors.Join(errorDuring, e)
		}
	}
	r.MonitoringFinished = time.Now().UTC()
	r.PostExitMonitorNs = max(0, r.MonitoringFinished.Sub(r.Finished).Nanoseconds())
	ownEnd, e := obs.SelfSeconds()
	if e != nil {
		errorDuring = errors.Join(errorDuring, e)
	}
	if r.End != nil {
		seconds := r.End.At.Sub(start.At).Seconds()
		if seconds <= 0 || r.End.BusyTicks < start.BusyTicks {
			errorDuring = errors.Join(errorDuring, fmt.Errorf("host clock/CPU counters moved backwards"))
		} else if cmd.ProcessState != nil {
			// wait4 usage includes descendants waited for by benchrunner. The
			// residual covers the complete monitoring span (including post-exit
			// completion), catching external tasks that vanish between samples.
			// The orchestrator's own visible CPU is subtracted: it is fixed
			// overhead, recorded in the comparison evidence, not contention.
			child := cmd.ProcessState.UserTime().Seconds() + cmd.ProcessState.SystemTime().Seconds()
			orchestratorCPU := 0.0
			for id := range orchestrator {
				prior, ok := start.Processes[id.pid]
				if !ok || prior.Start != id.start {
					continue
				}
				if current, ok := r.End.Processes[id.pid]; ok && current.Start == id.start && current.Ticks > prior.Ticks {
					orchestratorCPU += float64(current.Ticks-prior.Ticks) / obs.TickRate()
				}
			}
			residual := float64(r.End.BusyTicks-start.BusyTicks)/obs.TickRate() - (ownEnd - ownStart) - child - orchestratorCPU
			if residual > 0 {
				r.MeanBackground = residual / seconds
			}
		}
	}
	if errorDuring != nil {
		r.Error = errorDuring.Error()
	}
}
func addNoise(r *jobRecord, reason string) {
	for _, old := range r.Noise {
		if old == reason {
			return
		}
	}
	r.Noise = append(r.Noise, reason)
}

func childrenSeconds() (float64, error) {
	var r syscall.Rusage
	if e := syscall.Getrusage(syscall.RUSAGE_CHILDREN, &r); e != nil {
		return 0, e
	}
	return float64(r.Utime.Sec+r.Stime.Sec) + float64(r.Utime.Usec+r.Stime.Usec)/1e6, nil
}
