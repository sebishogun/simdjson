package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strings"
	"time"
)

func summarize(values []float64) stats {
	values = append([]float64(nil), values...)
	sort.Float64s(values)
	n := len(values)
	median := values[n/2]
	if n%2 == 0 {
		median = values[n/2-1]/2 + values[n/2]/2
	}
	return stats{Min: values[0], Median: median, Max: values[n-1]}
}
func summarizeVariant(v *variantReport) {
	ns, mbps, bop, allocs := []float64{}, []float64{}, []float64{}, []float64{}
	for _, s := range v.Samples {
		ns = append(ns, s.Ns)
		if s.Mbps != nil {
			mbps = append(mbps, *s.Mbps)
		}
		if s.Bytes != nil {
			bop = append(bop, *s.Bytes)
		}
		if s.Allocs != nil {
			allocs = append(allocs, *s.Allocs)
		}
	}
	v.Count = len(ns)
	v.Ns = summarize(ns)
	if len(mbps) == len(ns) {
		s := summarize(mbps)
		v.Mbps = &s
	}
	if len(bop) == len(ns) {
		s := summarize(bop)
		v.Bytes = &s
	}
	if len(allocs) == len(ns) {
		s := summarize(allocs)
		v.Allocs = &s
	}
}
func validatePlan(p plan) error {
	if p.Version != 1 || p.Seed == 0 || p.MaxAttempts < 1 || p.MaxAttempts > 10 || len(p.Groups) == 0 || !finite(p.MaxBackgroundCores) || p.MaxBackgroundCores <= 0 || p.MaxBackgroundCores > 1 {
		return fmt.Errorf("invalid normalized session plan")
	}
	if p.MaxIOStallFraction != 0 && (!finite(p.MaxIOStallFraction) || p.MaxIOStallFraction <= 0 || p.MaxIOStallFraction > 1) {
		return fmt.Errorf("invalid I/O policy")
	}
	groups := map[string]bool{}
	for _, g := range p.Groups {
		if strings.TrimSpace(g.Name) == "" || groups[g.Name] || (g.Mode != "measure" && g.Mode != "compare") || len(g.Jobs) == 0 {
			return fmt.Errorf("invalid/duplicate group")
		}
		groups[g.Name] = true
		counts := map[string]int{}
		protocols := map[string]json.RawMessage{}
		var events []string
		for i, raw := range g.Jobs {
			var j job
			if e := decode(raw, &j); e != nil {
				return e
			}
			if (j.Kind != "go" && j.Kind != "cpp") || j.Name == "" || j.Variant == "" || j.Binary == "" || j.Count < 1 || j.Count > 1000 {
				return fmt.Errorf("invalid job metadata")
			}
			if j.Kind == "go" && (!strings.HasPrefix(j.Name, "Benchmark") || j.Benchtime == "") {
				return fmt.Errorf("invalid Go job")
			}
			if strings.HasPrefix(j.Name, "BenchmarkCPPPeer/") && !isChecksum(j.ExpectedChecksum) {
				return fmt.Errorf("missing peer checksum")
			}
			if j.ExpectedChecksum != "" && !isChecksum(j.ExpectedChecksum) {
				return fmt.Errorf("invalid expected checksum")
			}
			if i == 0 {
				events = j.PerfEvents
			} else if !reflect.DeepEqual(events, j.PerfEvents) {
				return fmt.Errorf("mixed instrumentation in group")
			}
			if len(j.PerfEvents) > 0 && (j.Count != 1 || (j.Kind == "go" && !strings.HasSuffix(j.Benchtime, "x"))) {
				return fmt.Errorf("invalid perf workload")
			}
			// One variant must represent one protocol; raw metadata comparison
			// includes its binary, environment, workload and input pins.
			if old, ok := protocols[j.Variant]; ok && !equalJSON(old, raw) {
				return fmt.Errorf("variant %s mixes job protocols", j.Variant)
			}
			protocols[j.Variant] = raw
			counts[j.Variant] += j.Count
		}
		if g.Mode == "compare" {
			total := 0
			if len(counts) < 2 {
				return fmt.Errorf("unpaired comparison group")
			}
			for _, n := range counts {
				if total != 0 && total != n {
					return fmt.Errorf("unbalanced comparison")
				}
				total = n
			}
		}
	}
	return nil
}

func acceptedJob(f *sessionFiles, prov provenance, j job, r jobRecord, jobPath string, comparison *comparisonSpan) ([]sample, error) {
	if a, ok := prov.Artifacts[j.Binary]; !ok || !isSHA(a.SHA256) || a.Bytes <= 0 {
		return nil, fmt.Errorf("benchmark binary provenance missing")
	}
	if !r.Valid || r.Error != "" || len(r.Noise) > 0 || r.ExitCode == nil || *r.ExitCode != 0 || r.TimedOut || len(r.StartIOWaiters) > 0 {
		return nil, fmt.Errorf("claimed accepted job has failure/noise")
	}
	p := prov.Plan
	// The CPU limit applies to the job's whole-process mean; the sampled peak
	// is retained in the record and disclosed by the report.
	if !finite(r.PeakBackground) || r.PeakBackground < 0 || !finite(r.MeanBackground) || r.MeanBackground < 0 || r.MeanBackground > p.MaxBackgroundCores {
		return nil, fmt.Errorf("accepted job has CPU contamination")
	}
	limit := p.MaxIOStallFraction
	if limit == 0 {
		limit = .05
	}
	if r.PeakUnexplainedIO != nil && (!finite(*r.PeakUnexplainedIO) || *r.PeakUnexplainedIO < 0 || *r.PeakUnexplainedIO > limit) {
		return nil, fmt.Errorf("accepted job has I/O contamination")
	}
	if r.Start == nil || r.End == nil || r.Start.UTC.IsZero() || !r.End.UTC.After(r.Start.UTC) || r.Start.Affinity == "" || r.Start.Affinity != r.End.Affinity || !reflect.DeepEqual(r.Start.Governor, r.End.Governor) || r.TelemetrySamples < 1 {
		return nil, fmt.Errorf("missing/changed accepted-job host observations")
	}
	monitoring, minimumInterval, e := validateMonitorSpan(prov, r)
	if e != nil {
		return nil, e
	}
	folder := filepath.Dir(jobPath)
	if comparison == nil {
		wait, e := f.read(filepath.Join(folder, "wait.jsonl"))
		if e != nil {
			return nil, e
		}
		if _, e = validateQuietStart(wait, r.Start.UTC); e != nil {
			return nil, e
		}
	} else if r.Exit == nil || r.Start.UTC.Before(comparison.Start.UTC) || r.Exit.UTC.After(comparison.End.UTC) || r.End.UTC.After(comparison.End.UTC) || r.MonitoringFinished.After(comparison.End.UTC) {
		return nil, fmt.Errorf("job window outside the comparison monitoring span")
	}
	data, e := f.read(filepath.Join(folder, "telemetry.jsonl"))
	if e != nil {
		return nil, e
	}
	interval, e := time.ParseDuration(prov.Plan.SampleInterval)
	if e != nil || interval <= 0 {
		return nil, fmt.Errorf("invalid monitoring interval")
	}
	maxWindow := 10 * interval
	scanner := bufio.NewScanner(bytes.NewReader(data))
	scanner.Buffer(make([]byte, 4096), 4<<20)
	n := 0
	previous := r.Start.UTC
	for scanner.Scan() {
		var t struct {
			WindowStarted time.Time         `json:"windowStarted"`
			PostExit      bool              `json:"postExit"`
			Host          host              `json:"host"`
			Background    float64           `json:"backgroundCores"`
			External      []json.RawMessage `json:"externalIOWaiters"`
			Owned         []json.RawMessage `json:"ownedBlockedTasks"`
			IOUnavailable bool              `json:"ioUnavailable"`
			IO            *struct {
				Some            float64   `json:"someFraction"`
				Full            float64   `json:"fullFraction"`
				Owned           bool      `json:"ownedBlocked"`
				LowerBound      bool      `json:"lowerBound"`
				ObservedFrom    time.Time `json:"observedFrom"`
				ObservedThrough time.Time `json:"observedThrough"`
			} `json:"ioStall"`
		}
		if e = decode(scanner.Bytes(), &t); e != nil {
			return nil, e
		}
		n++
		if !t.Host.UTC.After(previous) || t.Host.UTC.After(r.End.UTC) || t.Host.UTC.Sub(previous) > maxWindow {
			return nil, fmt.Errorf("invalid telemetry timestamp order")
		}
		if monitoring != nil && (!t.WindowStarted.Equal(previous) || t.Host.UTC.Sub(previous) < minimumInterval || t.PostExit != (n == r.TelemetrySamples)) {
			return nil, fmt.Errorf("incomplete/mislabeled CPU monitoring window")
		}
		if t.IO != nil && t.IO.LowerBound && (!t.IOUnavailable || t.IO.ObservedFrom.Before(previous) || !t.IO.ObservedThrough.After(t.IO.ObservedFrom) || t.IO.ObservedThrough.After(t.Host.UTC)) {
			return nil, fmt.Errorf("I/O lower bound has inconsistent unavailable coverage")
		}
		previous = t.Host.UTC
		if !finite(t.Background) || t.Background < 0 || len(t.External) > 0 || t.Host.Affinity != r.Start.Affinity || !reflect.DeepEqual(t.Host.Governor, r.Start.Governor) {
			return nil, fmt.Errorf("accepted job telemetry contains noise")
		}
		if t.IO == nil && !t.IOUnavailable {
			return nil, fmt.Errorf("job telemetry lacks I/O availability evidence")
		}
		if t.IO != nil && t.IO.Owned && len(t.Owned) == 0 {
			return nil, fmt.Errorf("owned I/O stall lacks owned blocked task evidence")
		}
		if t.IO != nil && (!finite(t.IO.Some) || !finite(t.IO.Full) || t.IO.Some < 0 || t.IO.Full < 0 || (!t.IO.Owned && t.IO.Some > limit)) {
			return nil, fmt.Errorf("accepted job telemetry contains I/O contention")
		}
	}
	if e = scanner.Err(); e != nil {
		return nil, e
	}
	if n != r.TelemetrySamples || n != r.IOObservedIntervals+r.IOUnavailableIntervals || !previous.Equal(r.End.UTC) {
		return nil, fmt.Errorf("telemetry count mismatch")
	}
	resultPath := filepath.Join(folder, "result.json")
	if j.Kind == "cpp" {
		resultPath = filepath.Join(folder, "samples.jsonl")
	}
	if e = f.recordedPath(r.ResultFile, resultPath); e != nil {
		return nil, e
	}
	data, e = f.read(resultPath)
	if e != nil {
		return nil, e
	}
	var samples []sample
	if j.Kind == "go" {
		samples, e = goSamples(j, data)
	} else {
		samples, e = cppSamples(j, data, prov.Artifacts)
	}
	if e != nil {
		return nil, e
	}
	if len(j.PerfEvents) > 0 {
		a, ok := prov.Artifacts[p.Perf]
		if !ok || !isSHA(a.SHA256) || !strings.HasPrefix(prov.PerfVersion, "perf version ") || r.Perf == nil {
			return nil, fmt.Errorf("perf identity/record missing")
		}
		perfPath := filepath.Join(folder, "perf.csv")
		if e = f.recordedPath(r.Perf.File, perfPath); e != nil {
			return nil, e
		}
		data, e = f.read(perfPath)
		if e != nil {
			return nil, e
		}
		if e = checkPerf(data, r.Perf, j.PerfEvents); e != nil {
			return nil, e
		}
		r.Perf.File = perfPath
	} else if r.Perf != nil {
		return nil, fmt.Errorf("unexpected counter instrumentation")
	}
	for i := range samples {
		samples[i].Result = resultPath
		samples[i].JobRecord = jobPath
		samples[i].Perf = r.Perf
		samples[i].Monitoring = monitoring
	}
	return samples, nil
}

func readAttempt(f *sessionFiles, prov provenance, g group, gi, number int, a attempt, path string) (groupReport, []string, error) {
	gr := groupReport{Name: g.Name, Mode: g.Mode, Record: path}
	reasons := []string{}
	if a.Group != g.Name || a.Mode != g.Mode || a.Attempt != number || a.ExpectedJobs != len(g.Jobs) || len(a.Jobs) > len(g.Jobs) {
		return gr, reasons, fmt.Errorf("group record metadata mismatch")
	}
	if a.Status != "accepted" && a.Status != "discarded" && a.Status != "failed" {
		return gr, reasons, fmt.Errorf("invalid attempt status")
	}
	if a.Status != "failed" && len(a.Jobs) != len(g.Jobs) {
		return gr, reasons, fmt.Errorf("missing jobs in %s group", a.Status)
	}
	if a.Status == "accepted" && a.Error != "" {
		return gr, reasons, fmt.Errorf("accepted attempt carries an error")
	}
	if a.Error != "" {
		reasons = append(reasons, a.Error)
	}
	var comparison *comparisonSpan
	if prov.QuietPolicy == comparisonQuietPolicy {
		if a.Monitoring == nil && a.Status == "accepted" {
			return gr, reasons, fmt.Errorf("accepted attempt lacks comparison monitoring evidence")
		}
		if a.Monitoring != nil {
			span, e := validateComparisonEvidence(f, prov, a, gi, number, a.Status == "accepted")
			if e != nil {
				// A discarded/failed attempt's monitor contributes no timing.
				// A structural anomaly there is listed as a reason instead of
				// refusing the whole session, whose samples come from the
				// accepted attempt.
				if a.Status == "accepted" {
					return gr, reasons, e
				}
				reasons = append(reasons, "comparison monitor: "+e.Error())
			} else {
				comparison = span
			}
			for _, reason := range a.Monitoring.Noise {
				reasons = append(reasons, "comparison monitor: "+reason)
			}
		}
	}
	variants := map[string]*variantReport{}
	order := []string{}
	for ji, jobPath := range a.Jobs {
		want := filepath.Join(fmt.Sprintf("group-%04d-attempt-%02d-job-%03d", gi, number, ji), "job.json")
		if jobPath != want {
			return gr, reasons, fmt.Errorf("missing/duplicate/misordered job reference")
		}
		var r jobRecord
		if e := f.json(jobPath, &r); e != nil {
			return gr, reasons, e
		}
		if !equalJSON(r.Job, g.Jobs[ji]) {
			return gr, reasons, fmt.Errorf("job metadata differs from execution plan")
		}
		if r.Error != "" {
			reasons = append(reasons, jobPath+": "+r.Error)
		}
		for _, noise := range r.Noise {
			reasons = append(reasons, jobPath+": "+noise)
		}
		if a.Status != "accepted" {
			continue
		}
		var j job
		if e := decode(g.Jobs[ji], &j); e != nil {
			return gr, reasons, e
		}
		samples, e := acceptedJob(f, prov, j, r, jobPath, comparison)
		if e != nil {
			return gr, reasons, fmt.Errorf("%s: %w", jobPath, e)
		}
		v := variants[j.Variant]
		if v == nil {
			v = &variantReport{Variant: j.Variant, Kind: j.Kind, Benchmark: j.Name}
			variants[j.Variant] = v
			order = append(order, j.Variant)
		}
		v.ExpectedSamples += j.Count
		v.Samples = append(v.Samples, samples...)
	}
	if a.Status == "accepted" {
		for _, name := range order {
			v := variants[name]
			summarizeVariant(v)
			gr.Variants = append(gr.Variants, *v)
		}
	}
	return gr, reasons, nil
}

func buildReport(directory string) (report, error) {
	abs, e := filepath.Abs(directory)
	if e != nil {
		return report{}, e
	}
	root, e := filepath.EvalSymlinks(abs)
	if e != nil {
		return report{}, e
	}
	f := &sessionFiles{root: root}
	r := report{Version: 1, Session: root, Groups: []groupReport{}, Excluded: []excluded{}, Problems: []string{}}
	var prov provenance
	data, e := f.read("provenance.json")
	if e != nil {
		return r, e
	}
	if e = decode(data, &prov); e != nil {
		return r, e
	}
	if prov.Version != 1 || !isSHA(prov.PlanSHA256) {
		return r, fmt.Errorf("invalid provenance version/hash")
	}
	if e = validatePlan(prov.Plan); e != nil {
		return r, e
	}
	r.PlanSHA256 = prov.PlanSHA256
	r.QuietPolicy = prov.QuietPolicy
	r.MonitoringPolicy = prov.MonitoringPolicy
	r.MaxBackgroundCores = prov.Plan.MaxBackgroundCores
	r.ProvenanceSHA256 = hash(data)
	r.Seed = prov.Plan.Seed
	r.SourceIDs = prov.Plan.SourceIDs
	r.PerfVersion = prov.PerfVersion
	r.ExpectedGroups = len(prov.Plan.Groups)
	problem := func(e error) { r.Problems = append(r.Problems, e.Error()) }
	if prov.QuietPolicy != "" && prov.QuietPolicy != comparisonQuietPolicy {
		problem(fmt.Errorf("unsupported quiet policy %q", prov.QuietPolicy))
	}
	original, e := f.read("plan-original.json")
	if e != nil {
		problem(e)
	} else if hash(original) != prov.PlanSHA256 || !filepath.IsAbs(prov.OriginalPlanPath) || decode(original, new(any)) != nil {
		problem(fmt.Errorf("original plan hash/path cannot be verified"))
	} else if e = bindOriginalPlan(original, prov.OriginalPlanPath, prov.Plan); e != nil {
		problem(e)
	}
	known := map[string]bool{}
	completed, failed, discarded := 0, 0, 0
	for gi, g := range prov.Plan.Groups {
		terminal, accepted := false, false
		for number := 1; number <= prov.Plan.MaxAttempts; number++ {
			path := fmt.Sprintf("group-%04d-attempt-%02d.json", gi, number)
			var a attempt
			e := f.json(path, &a)
			if os.IsNotExist(e) {
				break
			}
			if e != nil {
				problem(e)
				break
			}
			known[path] = true
			if a.Monitoring != nil {
				known[fmt.Sprintf("group-%04d-attempt-%02d-monitor", gi, number)] = true
			}
			for _, jobPath := range a.Jobs {
				known[filepath.Dir(jobPath)] = true
			}
			if terminal {
				problem(fmt.Errorf("%s: attempt after terminal outcome", path))
				continue
			}
			gr, reasons, e := readAttempt(f, prov, g, gi, number, a, path)
			if e != nil {
				problem(fmt.Errorf("%s: %w", path, e))
				r.Excluded = append(r.Excluded, excluded{Group: g.Name, Attempt: number, Status: "invalid", Record: path, Reasons: append(reasons, e.Error()), Jobs: a.Jobs})
				terminal = true
				continue
			}
			switch a.Status {
			case "accepted":
				r.Groups = append(r.Groups, gr)
				if a.Monitoring != nil {
					r.PeakBackgroundCores = max(r.PeakBackgroundCores, a.Monitoring.PeakBackground)
					r.MeanBackgroundCores = max(r.MeanBackgroundCores, a.Monitoring.MeanBackground)
					for _, name := range a.Monitoring.ExcludedProcesses {
						if !slices.Contains(r.ExcludedProcesses, name) {
							r.ExcludedProcesses = append(r.ExcludedProcesses, name)
						}
					}
				}
				accepted = true
				terminal = true
			case "failed":
				terminal = true
			case "discarded":
				discarded++
				terminal = number == prov.Plan.MaxAttempts
			}
			if a.Status != "accepted" {
				r.Excluded = append(r.Excluded, excluded{Group: g.Name, Attempt: number, Status: a.Status, Record: path, Reasons: reasons, Jobs: a.Jobs})
			}
		}
		if terminal {
			completed++
		}
		if terminal && !accepted {
			failed++
		}
		if !accepted {
			problem(fmt.Errorf("group %q has no verified accepted attempt", g.Name))
		}
	}
	entries, e := os.ReadDir(root)
	if e != nil {
		return r, e
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), "group-") && !known[entry.Name()] {
			problem(fmt.Errorf("unreferenced/incomplete evidence %s", entry.Name()))
		}
	}
	var s summary
	if e = f.json("summary.json", &s); e != nil {
		problem(e)
	} else if s.Version != 1 || s.Status != "complete" || s.Error != "" || s.ExpectedGroups != r.ExpectedGroups || s.CompletedGroups != completed || s.AcceptedGroups != len(r.Groups) || s.FailedGroups != failed || s.DiscardedAttempts != discarded || completed != r.ExpectedGroups || failed != 0 {
		problem(fmt.Errorf("summary does not certify the verified inventory"))
	}
	r.Complete = len(r.Problems) == 0 && len(r.Groups) == r.ExpectedGroups
	return r, nil
}
