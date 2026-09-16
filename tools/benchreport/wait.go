package main

import (
	"bufio"
	"bytes"
	"fmt"
	"time"
)

// validateQuietStart verifies a below-one load observation immediately before
// the process or comparison start and returns the final (quiet) row's time so
// callers can bound how stale the proof may be.
func validateQuietStart(data []byte, start time.Time) (time.Time, error) {
	scanner := bufio.NewScanner(bytes.NewReader(data))
	scanner.Buffer(make([]byte, 4096), 4<<20)
	previous := time.Time{}
	lastLoad := 0.0
	n := 0
	for scanner.Scan() {
		var row struct {
			UTC  time.Time `json:"utc"`
			Load []float64 `json:"load"`
		}
		if e := decode(scanner.Bytes(), &row); e != nil {
			return time.Time{}, fmt.Errorf("invalid quiet-start record: %w", e)
		}
		if row.UTC.IsZero() || !row.UTC.After(previous) || !row.UTC.Before(start) || len(row.Load) != 3 {
			return time.Time{}, fmt.Errorf("invalid quiet-start timestamp/load")
		}
		for _, v := range row.Load {
			if !finite(v) || v < 0 {
				return time.Time{}, fmt.Errorf("invalid quiet-start load")
			}
		}
		// waitQuiet stops on its first load below one; later wait records would
		// contradict the observed control flow rather than document a wait.
		if n > 0 && lastLoad < 1 {
			return time.Time{}, fmt.Errorf("wait records continue after quiet start")
		}
		previous = row.UTC
		lastLoad = row.Load[0]
		n++
	}
	if e := scanner.Err(); e != nil {
		return time.Time{}, e
	}
	if n == 0 || lastLoad >= 1 {
		return time.Time{}, fmt.Errorf("missing final quiet-start load below one")
	}
	return previous, nil
}
