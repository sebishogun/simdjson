// Command benchsession executes an explicit benchmark plan, preserving raw
// evidence and rejecting incomplete or environmentally contaminated groups.
// It measures no operations itself: Go testing.B (via benchrunner) and the C++
// peer executable own their timers. Only this command's child process groups
// can receive signals. Linux /proc is required for actual execution.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
)

func runCLI(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("benchsession", flag.ContinueOnError)
	flags.SetOutput(stderr)
	path := flags.String("plan", "", "version 1 JSON plan (required; relative root is resolved against this file)")
	output := flags.String("out", "", "new output directory, relative to plan root (default .bench/sessions/UTC-seed)")
	dry := flags.Bool("dry-run", false, "validate, hash artifacts, and print seeded order without benchmark jobs or waiting (optional perf version probe)")
	flags.Usage = func() {
		fmt.Fprintln(stderr, "Usage: benchsession -plan PLAN.json [-out DIR] [-dry-run]\n\nGroups use mode compare (default, balanced variant counts) or measure.\nEach complete comparison attempt waits once for one-minute load < 1.\nNo load waits occur between its samples; later benchmark-generated load is allowed.\nA continuous group monitor includes preparation and all between-sample gaps.\nThe whole-comparison mean external CPU above maxBackgroundCores discards the\ncomplete group within maxAttempts; single-window peaks are recorded and\ndisclosed but do not discard. Failed processes are never retried. SIGINT/TERM\nand timeouts stop only owned children. Exit zero requires every planned group\naccepted; raw files survive failures.\nRelative binaries, cwd, and C++ inputs resolve against the plan root.")
		flags.PrintDefaults()
		fmt.Fprintln(stderr, "I/O policy: kernel D-state tasks are diagnostics, not proof of disk I/O.\nExternal userspace D-state tasks contaminate. System PSI some-stall above\nmaxIOStallFraction (default 0.05) contaminates when no observation in the\nmonitored window shows an owned blocked task; short owned I/O between\nobservations can be missed. Unavailable PSI is recorded explicitly; valid\ncounters must be monotonic.")
		fmt.Fprintln(stderr, "Monitoring completes the current full sampleInterval after successful process\nexit. Exit/Finished retain the immediate observation and process finish time;\nEnd/monitoringFinished include this conservative extension, whose external\nCPU/I/O still counts. Surviving owned descendants fail and are killed before\nthe extension. Cancellation aborts it. CPU thresholds and load < 1 are unchanged.")
		fmt.Fprintln(stderr, "Optional job.perfEvents: [instructions:u, cycles:u] requires count 1 and fixed\niterations. plan.perf selects the executable (default resolved PATH perf).\nCounters include the entire command, descendants, startup/setup and warmup;\nuse enough fixed work to dominate that overhead. Raw perf.csv, scaled counts,\nruntime and running percentage are retained; unavailable counters fail the job.\nInstrumented and ordinary timing jobs must use separate groups. Perf runs use\nLC_ALL=C and PERF_CONFIG=/dev/null. Dry-run probes only perf version (5s cap).")
	}
	if e := flags.Parse(args); e != nil {
		if e == flag.ErrHelp {
			return nil
		}
		return e
	}
	if *path == "" || flags.NArg() != 0 {
		return fmt.Errorf("-plan is required; positional arguments are not accepted")
	}
	p, h, e := loadPlan(*path)
	if e != nil {
		return e
	}
	originalPlan, e := os.ReadFile(*path)
	if e != nil {
		return e
	}
	if hashBytes(originalPlan) != h {
		return fmt.Errorf("original plan changed during preparation")
	}
	p = ordered(p)
	if !*dry {
		release, e := lockSession()
		if e != nil {
			return e
		}
		defer release()
	}
	prov, e := collectProvenance(p, h)
	if e != nil {
		return e
	}
	prov.OriginalPlanPath, e = filepath.Abs(*path)
	if e != nil {
		return e
	}
	if e = preparePerf(ctx, p, &prov); e != nil {
		return e
	}
	if *dry {
		type dryJob struct {
			Group   string   `json:"group"`
			Mode    string   `json:"mode"`
			Job     job      `json:"job"`
			Command []string `json:"command"`
		}
		jobs := []dryJob{}
		for _, g := range p.Groups {
			for _, j := range g.Jobs {
				jobs = append(jobs, dryJob{g.Name, g.Mode, j, commandFor(p, j, "<job-output>")})
			}
		}
		encoder := json.NewEncoder(stdout)
		encoder.SetIndent("", "  ")
		return encoder.Encode(struct {
			Provenance provenance `json:"provenance"`
			Order      []dryJob   `json:"order"`
		}{prov, jobs})
	}
	obs, e := newObserver()
	if e != nil {
		return e
	}
	out, e := makeOutput(p.Root, *output, p.Seed)
	if e != nil {
		return e
	}
	fmt.Fprintln(stdout, "evidence:", out)
	if e = os.WriteFile(filepath.Join(out, "plan-original.json"), originalPlan, 0600); e != nil {
		return e
	}
	if e = saveJSON(filepath.Join(out, "provenance.json"), prov); e != nil {
		return e
	}
	events, e := os.OpenFile(filepath.Join(out, "events.jsonl"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return e
	}
	defer events.Close()
	_, e = executeSession(ctx, p, out, func(ctx context.Context, j job, folder string) jobRecord {
		return measureJob(ctx, p, j, folder, obs, prov.Artifacts)
	}, events, stdout, obs)
	return e
}
func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), terminationSignals()...)
	defer cancel()
	if e := runCLI(ctx, os.Args[1:], os.Stdout, os.Stderr); e != nil {
		fmt.Fprintln(os.Stderr, "benchsession:", e)
		os.Exit(1)
	}
}
