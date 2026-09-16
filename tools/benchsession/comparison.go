package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"sync"
	"time"
)

const comparisonQuietPolicy = "comparison-start-v1"

type comparisonContextKey struct{}

type comparisonRecord struct {
	Policy                 string        `json:"policy"`
	WaitFile               string        `json:"waitFile"`
	TraceFile              string        `json:"traceFile"`
	Start                  *hostSnapshot `json:"start,omitempty"`
	End                    *hostSnapshot `json:"end,omitempty"`
	Finished               time.Time     `json:"finished"`
	Noise                  []string      `json:"noise,omitempty"`
	Error                  string        `json:"error,omitempty"`
	PeakBackground         float64       `json:"peakBackgroundCores"`
	MeanBackground         float64       `json:"meanBackgroundCores"`
	PeakUnexplainedIO      *float64      `json:"peakUnexplainedIOStallFraction,omitempty"`
	TelemetrySamples       int           `json:"telemetrySamples"`
	IOObservedIntervals    int           `json:"ioObservedIntervals"`
	IOUnavailableIntervals int           `json:"ioUnavailableIntervals"`
	ExcludedProcesses      []string      `json:"excludedProcesses,omitempty"`
	ExternalCoreSeconds    float64       `json:"externalCoreSeconds,omitempty"`
}
type comparisonPoint struct {
	Host         hostSnapshot `json:"host"`
	OwnedGroup   int          `json:"ownedGroup,omitempty"`
	OwnedBlocked []activity   `json:"ownedBlocked,omitempty"`
}

// ownedIdentities collects every process that belonged to a benchmark-owned
// group at any observation in the window. Matching by (pid, start) keeps a
// released process's full tick history out of the external total without
// excluding an unrelated process that later reuses the PID.
func ownedIdentities(points []comparisonPoint) map[processIdentity]bool {
	owned := map[processIdentity]bool{}
	for _, point := range points {
		if point.OwnedGroup == 0 {
			continue
		}
		for pid, row := range point.Host.Processes {
			if row.Group == point.OwnedGroup {
				owned[processIdentity{pid: pid, start: row.Start}] = true
			}
		}
	}
	return owned
}

type comparisonTelemetry struct {
	telemetry
	Observations []comparisonPoint `json:"observations"`
}

// The original process monitor keeps its full-window exit protocol. This
// additional monitor spans the entire attempt, including hashing, validation
// and journal writes between jobs. All /proc reads are serialized and shared:
// extra process/exit observations retain CPU/PSI evidence inside group windows.
// Our controller and every process identity owned at any point in the window
// are excluded from external CPU; priors come from unfiltered tables.
type comparisonMonitor struct {
	mu          sync.Mutex
	obs         observer
	group       int
	excluded    map[processIdentity]bool
	points      []comparisonPoint
	ctx         context.Context
	cancel      context.CancelFunc
	finish      chan time.Time
	done        chan struct{}
	trace       *os.File
	writer      *json.Encoder
	p           plan
	r           jobRecord
	result      comparisonRecord
	coreSeconds float64
	finished    time.Time
}

func startComparison(ctx context.Context, p plan, folder string, obs observer) (*comparisonMonitor, error) {
	if e := os.Mkdir(folder, 0700); e != nil {
		return nil, e
	}
	m := &comparisonMonitor{obs: obs, p: p, finish: make(chan time.Time, 1), done: make(chan struct{}), result: comparisonRecord{Policy: comparisonQuietPolicy, WaitFile: filepath.Join(folder, "wait.jsonl"), TraceFile: filepath.Join(folder, "telemetry.jsonl")}}
	m.excluded, m.result.ExcludedProcesses = currentOrchestratorIdentities()
	quiet, e := os.OpenFile(m.result.WaitFile, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return nil, e
	}
	var writeErr error
	encoder := json.NewEncoder(quiet)
	wait, _ := positiveDuration(p.WaitTimeout)
	e = waitQuiet(ctx, obs, realClock{}, wait, func(s hostSnapshot) {
		if writeErr == nil {
			writeErr = encoder.Encode(s)
		}
	})
	e = errors.Join(e, writeErr, quiet.Close())
	if e != nil {
		return nil, e
	}
	m.trace, e = os.OpenFile(m.result.TraceFile, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return nil, e
	}
	m.writer = json.NewEncoder(m.trace)
	wall := time.Now()
	var start hostSnapshot
	if e == nil {
		start, e = m.captureLocked()
	}
	if e != nil {
		m.trace.Close()
		return nil, e
	}
	m.r.Start = &start
	m.checkState(start)
	m.ctx, m.cancel = context.WithCancel(ctx)
	go m.run(observationWall(wall, start.At))
	return m, nil
}
func (m *comparisonMonitor) TickRate() float64 { return m.obs.TickRate() }

// exclusions returns the orchestrator identities that the job-level monitor
// must exclude from external CPU accounting as well.
func (m *comparisonMonitor) exclusions() map[processIdentity]bool { return m.excluded }
func (m *comparisonMonitor) SelfSeconds() (float64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.obs.SelfSeconds()
}
func (m *comparisonMonitor) Snapshot() (hostSnapshot, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.captureLocked()
}
func (m *comparisonMonitor) captureLocked() (hostSnapshot, error) {
	s, e := m.obs.Snapshot()
	if e != nil {
		return s, e
	}
	if len(m.points) > 0 && s.At.Before(m.points[len(m.points)-1].Host.At) {
		return s, fmt.Errorf("comparison observation clock moved backwards")
	}
	blocked := classifyBlocked(s, m.group, os.Getpid())
	m.points = append(m.points, comparisonPoint{Host: s, OwnedGroup: m.group, OwnedBlocked: blocked.Owned})
	return s, nil
}

// Hold the same lock as Snapshot across launch and ownership registration, so
// no observation can misclassify a just-started benchmark as unrelated work.
func (m *comparisonMonitor) startOwned(cmd *exec.Cmd) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.group != 0 {
		return fmt.Errorf("comparison already owns a running process group")
	}
	if e := cmd.Start(); e != nil {
		return e
	}
	m.group = cmd.Process.Pid
	return nil
}
func (m *comparisonMonitor) releaseOwned(pid int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.group == pid {
		m.group = 0
	}
}
func (m *comparisonMonitor) checkState(s hostSnapshot) {
	if m.r.Start != nil {
		if s.Affinity != m.r.Start.Affinity {
			addNoise(&m.r, "controller CPU affinity changed")
		}
		if !reflect.DeepEqual(s.Governor, m.r.Start.Governor) {
			addNoise(&m.r, "CPU governor changed")
		}
	}
}
func (m *comparisonMonitor) observeLocked() error {
	points := m.points
	if len(points) < 2 {
		return fmt.Errorf("missing comparison monitoring interval")
	}
	first, last := points[0], points[len(points)-1]
	interval, _ := positiveDuration(m.p.SampleInterval)
	if last.Host.At.Sub(first.Host.At) < interval {
		return fmt.Errorf("short comparison monitoring interval")
	}
	snapshots := make([]hostSnapshot, len(points))
	owned := false
	var external, kernel, ownedTasks []activity
	for i, point := range points {
		snapshots[i] = point.Host
		m.checkState(point.Host)
		blocked := classifyBlocked(point.Host, point.OwnedGroup, os.Getpid())
		external = append(external, blocked.External...)
		kernel = append(kernel, blocked.Kernel...)
		ownedTasks = append(ownedTasks, blocked.Owned...)
		owned = owned || len(blocked.Owned) > 0
	}
	if len(external) > 0 {
		addNoise(&m.r, "unrelated userspace task blocked")
	}
	intermediate := make([]hostSnapshot, 0, len(points)-2)
	for _, point := range points[1 : len(points)-1] {
		intermediate = append(intermediate, point.Host)
	}
	excluded := ownedIdentities(points)
	for id := range m.excluded {
		excluded[id] = true
	}
	cores, active := backgroundExcluding(first.Host, last.Host, -1, excluded, os.Getpid(), m.obs.TickRate(), intermediate...)
	stall, e := ioPressureAcross(snapshots, owned)
	if e != nil {
		return e
	}
	recordIOInterval(&m.r, stall)
	m.r.PeakBackground = max(m.r.PeakBackground, cores)
	// The whole-comparison mean is the integral of the same excluded
	// per-window rate used for the peak, so fixed orchestration overhead is
	// excluded from both.
	m.coreSeconds += cores * last.Host.At.Sub(first.Host.At).Seconds()
	m.r.TelemetrySamples++
	m.r.End = &last.Host
	if e = m.writer.Encode(comparisonTelemetry{telemetry: telemetry{WindowStarted: first.Host.At, Host: last.Host, BackgroundCores: cores, Active: active, IOWaiters: external, KernelWaiters: kernel, OwnedWaiters: ownedTasks, IOStall: stall, IOUnavailable: stall == nil || stall.LowerBound}, Observations: points}); e != nil {
		return e
	}
	m.points = []comparisonPoint{last}
	return nil
}
func (m *comparisonMonitor) run(wall time.Time) {
	defer close(m.done)
	interval, _ := positiveDuration(m.p.SampleInterval)
	timer := time.NewTimer(max(0, time.Until(wall.Add(interval))))
	defer timer.Stop()
	for {
		select {
		case <-m.ctx.Done():
			m.r.Error = m.ctx.Err().Error()
			return
		case at := <-m.finish:
			m.finished = at // Finish the full interval; never divide by a short tail.
		case <-timer.C:
			m.mu.Lock()
			wall = time.Now()
			s, e := m.captureLocked()
			if e == nil {
				e = m.observeLocked()
			}
			m.mu.Unlock()
			if e != nil {
				m.r.Error = e.Error()
				m.cancel()
				return
			}
			select {
			case at := <-m.finish:
				m.finished = at
			default:
			}
			if !m.finished.IsZero() && !s.At.Before(m.finished) {
				return
			}
			timer.Reset(max(0, time.Until(observationWall(wall, s.At).Add(interval))))
		}
	}
}
func (m *comparisonMonitor) stop() *comparisonRecord {
	m.finish <- time.Now().UTC()
	<-m.done
	m.cancel()
	e := m.trace.Close()
	if m.r.Error == "" && e != nil {
		m.r.Error = e.Error()
	}
	if m.r.Start != nil && m.r.End != nil {
		span := m.r.End.At.Sub(m.r.Start.At).Seconds()
		if span > 0 {
			m.r.MeanBackground = max(0, m.coreSeconds/span)
		}
	}
	// The approved limit applies to the whole-comparison mean: sustained
	// external CPU invalidates the attempt. Single-window peaks are recorded
	// (PeakBackground) and disclosed, but a burst from the desktop or the
	// tool driving the run does not by itself discard an otherwise quiet
	// comparison.
	if m.r.MeanBackground > m.p.MaxBackgroundCores {
		addNoise(&m.r, "whole-comparison external CPU exceeded limit")
	}
	limit := m.p.MaxIOStallFraction
	if limit == 0 {
		limit = defaultMaxIOStallFraction
	}
	if m.r.PeakUnexplainedIOStallFraction != nil && *m.r.PeakUnexplainedIOStallFraction > limit {
		addNoise(&m.r, "unexplained comparison system I/O stall exceeded limit")
	}
	m.result.Start = m.r.Start
	m.result.End = m.r.End
	m.result.Finished = time.Now().UTC()
	m.result.Error = m.r.Error
	m.result.Noise = m.r.Noise
	m.result.PeakBackground = m.r.PeakBackground
	m.result.MeanBackground = m.r.MeanBackground
	m.result.PeakUnexplainedIO = m.r.PeakUnexplainedIOStallFraction
	m.result.TelemetrySamples = m.r.TelemetrySamples
	m.result.IOObservedIntervals = m.r.IOObservedIntervals
	m.result.IOUnavailableIntervals = m.r.IOUnavailableIntervals
	m.result.ExternalCoreSeconds = m.coreSeconds
	return &m.result
}
