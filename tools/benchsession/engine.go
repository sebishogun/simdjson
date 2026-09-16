package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
)

type jobRecord struct {
	Job                            job           `json:"job"`
	Command                        []string      `json:"command"`
	CommandSHA256                  string        `json:"commandSHA256"`
	Environment                    []string      `json:"environment"`
	Started                        time.Time     `json:"started"`
	Finished                       time.Time     `json:"finished"`
	MonitoringFinished             time.Time     `json:"monitoringFinished,omitempty"`
	PostExitMonitorNs              int64         `json:"postExitMonitorNs,omitempty"`
	ExitCode                       *int          `json:"exitCode,omitempty"`
	TimedOut                       bool          `json:"timedOut,omitempty"`
	Error                          string        `json:"error,omitempty"`
	Valid                          bool          `json:"valid"`
	Noise                          []string      `json:"noise,omitempty"`
	PeakBackground                 float64       `json:"peakBackgroundCores"`
	MeanBackground                 float64       `json:"meanBackgroundCores"`
	TelemetrySamples               int           `json:"telemetrySamples"`
	Start                          *hostSnapshot `json:"start,omitempty"`
	StartIOWaiters                 []activity    `json:"startIOWaiters,omitempty"`
	StartKernelWaiters             []activity    `json:"startKernelBlockedTasks,omitempty"`
	PeakIOStallFraction            *float64      `json:"peakIOStallFraction,omitempty"`
	PeakUnexplainedIOStallFraction *float64      `json:"peakUnexplainedIOStallFraction,omitempty"`
	IOObservedIntervals            int           `json:"ioObservedIntervals"`
	IOUnavailableIntervals         int           `json:"ioUnavailableIntervals"`
	End                            *hostSnapshot `json:"end,omitempty"`
	Exit                           *hostSnapshot `json:"exit,omitempty"`
	ResultFile                     string        `json:"resultFile,omitempty"`
	Perf                           *perfRecord   `json:"perf,omitempty"`
}
type attemptRecord struct {
	Monitoring   *comparisonRecord `json:"monitoring,omitempty"`
	Group        string            `json:"group"`
	Mode         string            `json:"mode"`
	Attempt      int               `json:"attempt"`
	Status       string            `json:"status"`
	Error        string            `json:"error,omitempty"`
	ExpectedJobs int               `json:"expectedJobs"`
	Jobs         []string          `json:"jobs"`
}
type summary struct {
	Version           int       `json:"version"`
	Status            string    `json:"status"`
	ExpectedGroups    int       `json:"expectedGroups"`
	CompletedGroups   int       `json:"completedGroups"`
	AcceptedGroups    int       `json:"acceptedGroups"`
	FailedGroups      int       `json:"failedGroups"`
	DiscardedAttempts int       `json:"discardedAttempts"`
	Finished          time.Time `json:"finished"`
	Error             string    `json:"error,omitempty"`
}
type measureFunc func(context.Context, job, string) jobRecord

// Only environmental contamination permits a retry, and every member of the
// group is discarded together. A process/validation/timeout failure is terminal
// for that group: a later fast successful run must never hide it.
func executeSession(ctx context.Context, p plan, out string, measure measureFunc, events io.Writer, progress io.Writer, observers ...observer) (s summary, err error) {
	s = summary{Version: 1, Status: "incomplete", ExpectedGroups: len(p.Groups)}
	journal := json.NewEncoder(events)
	var active *comparisonMonitor
	defer func() {
		if active != nil {
			active.cancel()
			active.stop()
		}
	}()
	defer func() {
		s.Finished = time.Now().UTC()
		if err != nil {
			s.Error = err.Error()
		}
		if e := saveJSON(filepath.Join(out, "summary.json"), s); e != nil {
			err = fmt.Errorf("save summary: %w (session error: %v)", e, err)
		}
	}()
	for gi, g := range p.Groups {
		if e := ctx.Err(); e != nil {
			return s, e
		}
		fmt.Fprintf(progress, "group %d/%d %s (%s)\n", gi+1, len(p.Groups), g.Name, g.Mode)
		accepted := false
		for attempt := 1; attempt <= p.MaxAttempts; attempt++ {
			a := attemptRecord{Group: g.Name, Mode: g.Mode, Attempt: attempt, Status: "accepted", ExpectedJobs: len(g.Jobs), Jobs: []string{}}
			noisy := false
			attemptCtx := ctx
			if len(observers) > 0 {
				folder := filepath.Join(out, fmt.Sprintf("group-%04d-attempt-%02d-monitor", gi, attempt))
				var e error
				active, e = startComparison(ctx, p, folder, observers[0])
				if e != nil {
					a.Status = "failed"
					a.Error = e.Error()
				} else {
					attemptCtx = context.WithValue(active.ctx, comparisonContextKey{}, active)
				}
			}
			for ji, j := range g.Jobs {
				if a.Status == "failed" {
					break
				}
				if e := ctx.Err(); e != nil {
					a.Status = "failed"
					a.Error = e.Error()
					break
				}
				name := fmt.Sprintf("group-%04d-attempt-%02d-job-%03d", gi, attempt, ji)
				folder := filepath.Join(out, name)
				if e := os.Mkdir(folder, 0700); e != nil {
					return s, e
				}
				r := measure(attemptCtx, j, folder)
				if e := saveJSON(filepath.Join(folder, "job.json"), r); e != nil {
					return s, e
				}
				a.Jobs = append(a.Jobs, filepath.Join(name, "job.json"))
				if e := journal.Encode(map[string]any{"event": "job", "group": gi, "attempt": attempt, "job": ji, "record": filepath.Join(name, "job.json"), "valid": r.Valid, "noise": r.Noise, "error": r.Error}); e != nil {
					return s, e
				}
				if !r.Valid {
					a.Status = "failed"
					a.Error = r.Error
					if a.Error == "" {
						a.Error = "invalid job output"
					}
					break
				}
				noisy = noisy || len(r.Noise) > 0
			}
			if active != nil {
				a.Monitoring = active.stop()
				active = nil
				noisy = noisy || len(a.Monitoring.Noise) > 0
				if a.Monitoring.Error != "" {
					a.Status = "failed"
					a.Error = a.Monitoring.Error
				}
			}
			if a.Status == "accepted" && noisy {
				a.Status = "discarded"
				s.DiscardedAttempts++
				if attempt == p.MaxAttempts {
					a.Error = "environmental contamination attempt limit"
				}
			}
			recordName := fmt.Sprintf("group-%04d-attempt-%02d.json", gi, attempt)
			if e := saveJSON(filepath.Join(out, recordName), a); e != nil {
				return s, e
			}
			if e := journal.Encode(map[string]any{"event": "group", "record": recordName, "status": a.Status}); e != nil {
				return s, e
			}
			if a.Status == "accepted" {
				accepted = true
				s.AcceptedGroups++
				break
			}
			if a.Status == "failed" {
				break
			}
		}
		if !accepted {
			s.FailedGroups++
		}
		s.CompletedGroups++
		if e := saveJSON(filepath.Join(out, "progress.json"), s); e != nil {
			return s, e
		}
		if e := ctx.Err(); e != nil {
			return s, e
		}
	}
	if s.FailedGroups > 0 {
		return s, fmt.Errorf("%d of %d groups failed; inspect group records", s.FailedGroups, s.ExpectedGroups)
	}
	s.Status = "complete"
	return s, nil
}
