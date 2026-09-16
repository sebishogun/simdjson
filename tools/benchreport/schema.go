// Command benchreport validates and summarizes one benchsession evidence
// directory. It never runs benchmarks, recomputes timers, or merges sessions.
package main

import (
	"encoding/json"
	"time"
)

// These local wire types deliberately do not import another command package.
// Complete job metadata is also compared as JSON, so unmodeled future fields
// cannot silently differ between the normalized plan and a job record.
type plan struct {
	Version            int               `json:"version"`
	Root               string            `json:"root"`
	Runner             string            `json:"runner,omitempty"`
	Seed               uint64            `json:"seed"`
	WaitTimeout        string            `json:"waitTimeout"`
	SampleInterval     string            `json:"sampleInterval"`
	MaxAttempts        int               `json:"maxAttempts"`
	MaxBackgroundCores float64           `json:"maxBackgroundCores"`
	MaxIOStallFraction float64           `json:"maxIOStallFraction"`
	Perf               string            `json:"perf,omitempty"`
	SourceIDs          map[string]string `json:"sourceIDs,omitempty"`
	ExpectedArtifacts  map[string]string `json:"expectedArtifacts,omitempty"`
	Groups             []group           `json:"groups"`
}
type group struct {
	Name string            `json:"name"`
	Mode string            `json:"mode"`
	Jobs []json.RawMessage `json:"jobs"`
}
type job struct {
	Kind               string            `json:"kind"`
	Name               string            `json:"name"`
	Variant            string            `json:"variant"`
	Binary             string            `json:"binary"`
	Cwd                string            `json:"cwd"`
	Count              int               `json:"count"`
	Timeout            string            `json:"timeout"`
	Env                map[string]string `json:"env,omitempty"`
	Benchtime          string            `json:"benchtime,omitempty"`
	Args               []string          `json:"args,omitempty"`
	ExpectedIterations uint64            `json:"expectedIterations,omitempty"`
	ExpectedChecksum   string            `json:"expectedChecksum,omitempty"`
	ExpectedVersion    string            `json:"expectedVersion,omitempty"`
	Build              map[string]string `json:"build,omitempty"`
	Inputs             []string          `json:"inputs"`
	PerfEvents         []string          `json:"perfEvents,omitempty"`
}
type provenance struct {
	QuietPolicy      string              `json:"quietPolicy,omitempty"`
	MonitoringPolicy string              `json:"monitoringPolicy"`
	Version          int                 `json:"version"`
	PlanSHA256       string              `json:"planSHA256"`
	OriginalPlanPath string              `json:"originalPlanPath"`
	Plan             plan                `json:"plan"`
	PerfVersion      string              `json:"perfVersion"`
	Artifacts        map[string]artifact `json:"artifacts"`
}

// comparisonQuietPolicy is the controller's comparison-start-v1 quiet and
// monitoring protocol: one quiet check per complete comparison attempt, with
// one monitor record spanning preparation and every between-sample gap.
const comparisonQuietPolicy = "comparison-start-v1"

type comparisonRecord struct {
	Policy                 string    `json:"policy"`
	WaitFile               string    `json:"waitFile"`
	TraceFile              string    `json:"traceFile"`
	Start                  *host     `json:"start"`
	End                    *host     `json:"end"`
	Finished               time.Time `json:"finished"`
	Noise                  []string  `json:"noise"`
	Error                  string    `json:"error"`
	PeakBackground         float64   `json:"peakBackgroundCores"`
	MeanBackground         float64   `json:"meanBackgroundCores"`
	PeakUnexplainedIO      *float64  `json:"peakUnexplainedIOStallFraction"`
	TelemetrySamples       int       `json:"telemetrySamples"`
	IOObservedIntervals    int       `json:"ioObservedIntervals"`
	IOUnavailableIntervals int       `json:"ioUnavailableIntervals"`
	ExcludedProcesses      []string  `json:"excludedProcesses,omitempty"`
}
type artifact struct {
	SHA256 string `json:"sha256"`
	Bytes  int64  `json:"bytes"`
}
type summary struct {
	Version           int    `json:"version"`
	Status            string `json:"status"`
	ExpectedGroups    int    `json:"expectedGroups"`
	CompletedGroups   int    `json:"completedGroups"`
	AcceptedGroups    int    `json:"acceptedGroups"`
	FailedGroups      int    `json:"failedGroups"`
	DiscardedAttempts int    `json:"discardedAttempts"`
	Error             string `json:"error"`
}
type attempt struct {
	Monitoring   *comparisonRecord `json:"monitoring,omitempty"`
	Group        string            `json:"group"`
	Mode         string            `json:"mode"`
	Attempt      int               `json:"attempt"`
	Status       string            `json:"status"`
	Error        string            `json:"error"`
	ExpectedJobs int               `json:"expectedJobs"`
	Jobs         []string          `json:"jobs"`
}
type comparisonSpan struct{ Start, End host }
type host struct {
	UTC      time.Time         `json:"utc"`
	Affinity string            `json:"affinity"`
	Governor map[string]string `json:"governor"`
}
type jobRecord struct {
	Finished               time.Time         `json:"finished"`
	MonitoringFinished     time.Time         `json:"monitoringFinished"`
	PostExitMonitorNs      int64             `json:"postExitMonitorNs"`
	Exit                   *host             `json:"exit"`
	Job                    json.RawMessage   `json:"job"`
	Valid                  bool              `json:"valid"`
	Error                  string            `json:"error"`
	Noise                  []string          `json:"noise"`
	ExitCode               *int              `json:"exitCode"`
	TimedOut               bool              `json:"timedOut"`
	PeakBackground         float64           `json:"peakBackgroundCores"`
	MeanBackground         float64           `json:"meanBackgroundCores"`
	PeakUnexplainedIO      *float64          `json:"peakUnexplainedIOStallFraction"`
	StartIOWaiters         []json.RawMessage `json:"startIOWaiters"`
	TelemetrySamples       int               `json:"telemetrySamples"`
	IOObservedIntervals    int               `json:"ioObservedIntervals"`
	IOUnavailableIntervals int               `json:"ioUnavailableIntervals"`
	Start                  *host             `json:"start"`
	End                    *host             `json:"end"`
	ResultFile             string            `json:"resultFile"`
	Perf                   *perfRecord       `json:"perf"`
}
type perfEvent struct {
	Count          float64 `json:"count"`
	RuntimeNs      float64 `json:"runtimeNs"`
	RunningPercent float64 `json:"runningPercent"`
	Raw            string  `json:"raw"`
}
type perfRecord struct {
	File   string               `json:"file"`
	Scope  string               `json:"scope"`
	Events map[string]perfEvent `json:"events"`
}

type stats struct {
	Min    float64 `json:"min"`
	Median float64 `json:"median"`
	Max    float64 `json:"max"`
}
type sample struct {
	Monitoring *monitorSpan `json:"monitoring,omitempty"`
	Result     string       `json:"result"`
	JobRecord  string       `json:"jobRecord"`
	Index      int          `json:"index"`
	Iterations uint64       `json:"iterations"`
	Ns         float64      `json:"ns"`
	Mbps       *float64     `json:"mbps,omitempty"`
	Bytes      *float64     `json:"bytesPerOp,omitempty"`
	Allocs     *float64     `json:"allocsPerOp,omitempty"`
	Perf       *perfRecord  `json:"perf,omitempty"`
}
type variantReport struct {
	Variant         string   `json:"variant"`
	Kind            string   `json:"kind"`
	Benchmark       string   `json:"benchmark"`
	ExpectedSamples int      `json:"expectedSamples"`
	Count           int      `json:"count"`
	Ns              stats    `json:"ns"`
	Mbps            *stats   `json:"mbps,omitempty"`
	Bytes           *stats   `json:"bytesPerOp,omitempty"`
	Allocs          *stats   `json:"allocsPerOp,omitempty"`
	Samples         []sample `json:"samples"`
}
type groupReport struct {
	Name     string          `json:"name"`
	Mode     string          `json:"mode"`
	Record   string          `json:"record"`
	Variants []variantReport `json:"variants"`
}
type excluded struct {
	Group   string   `json:"group"`
	Attempt int      `json:"attempt"`
	Status  string   `json:"status"`
	Record  string   `json:"record"`
	Reasons []string `json:"reasons"`
	Jobs    []string `json:"jobs"`
}
type report struct {
	QuietPolicy         string            `json:"quietPolicy,omitempty"`
	MonitoringPolicy    string            `json:"monitoringPolicy,omitempty"`
	MaxBackgroundCores  float64           `json:"maxBackgroundCores,omitempty"`
	PeakBackgroundCores float64           `json:"peakBackgroundCores,omitempty"`
	MeanBackgroundCores float64           `json:"meanBackgroundCores,omitempty"`
	ExcludedProcesses   []string          `json:"excludedProcesses,omitempty"`
	Version             int               `json:"version"`
	Session             string            `json:"session"`
	Complete            bool              `json:"complete"`
	PlanSHA256          string            `json:"planSHA256"`
	ProvenanceSHA256    string            `json:"provenanceSHA256"`
	Seed                uint64            `json:"seed"`
	SourceIDs           map[string]string `json:"sourceIDs,omitempty"`
	PerfVersion         string            `json:"perfVersion,omitempty"`
	ExpectedGroups      int               `json:"expectedGroups"`
	Groups              []groupReport     `json:"acceptedGroups"`
	Excluded            []excluded        `json:"excludedAttempts"`
	Problems            []string          `json:"problems"`
}
