package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"html"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

func cell(s string) string {
	return strings.NewReplacer("|", "&#124;", "\n", " ", "\r", " ").Replace(html.EscapeString(s))
}
func renderMarkdown(w io.Writer, r report) {
	status := "COMPLETE"
	if !r.Complete {
		status = "PARTIAL — not certified"
	}
	fmt.Fprintf(w, "Benchmark session: **%s**\n\nSession: %s\n\nVerified accepted groups: %d/%d. Seed: %d. Plan SHA256: `%s`.\n\n", status, cell(r.Session), len(r.Groups), r.ExpectedGroups, r.Seed, r.PlanSHA256)
	fmt.Fprintln(w, "Only verified accepted attempts contribute samples. The comparison estimator is the minimum; median and maximum describe within-session spread. Measurement groups do not establish A/B equivalence.")
	if r.MonitoringPolicy == "full-interval-through-exit-v1" {
		fmt.Fprintln(w, "\nHost monitoring completes a full sampling interval through process exit. External CPU/I/O during the post-exit extension remains part of noise decisions; benchmark ns/op still comes solely from the benchmark timer. Process finish and monitoring bounds are retained per sample in JSON.")
	}
	if r.QuietPolicy == comparisonQuietPolicy {
		fmt.Fprintln(w, "\nQuiet-start proof is comparison-level: one below-one check before each complete comparison attempt, and one continuous monitor records the host across preparation, every sample, and the gaps between samples. Individual samples do not wait again; later benchmark-generated load is expected. Jobs outside the verified comparison span are rejected.")
		fmt.Fprintf(w, "\nExternal CPU: the %.3g-core limit applies to each accepted comparison's whole-attempt mean. The largest accepted mean was %.3g cores; the largest single-window peak recorded was %.3g cores. Peaks are disclosed evidence, not a disqualifier; sustained external CPU still discards an attempt. The benchmark's own orchestrator chain (agent, shell wrappers and terminal) is excluded from external CPU accounting and listed in the JSON report.\n", r.MaxBackgroundCores, r.MeanBackgroundCores, r.PeakBackgroundCores)
	}
	fmt.Fprintln(w, "\n| Group | Mode | Variant | Kind | Samples | Min ns/op | Median ns/op | Max ns/op | Median B/op | Median allocs/op | Raw samples |")
	fmt.Fprintln(w, "|---|---|---|---|---:|---:|---:|---:|---:|---:|---|")
	for _, g := range r.Groups {
		for _, v := range g.Variants {
			bop, allocs := "—", "—"
			if v.Bytes != nil {
				bop = fmt.Sprintf("%.9g", v.Bytes.Median)
			}
			if v.Allocs != nil {
				allocs = fmt.Sprintf("%.9g", v.Allocs.Median)
			}
			refs := []string{}
			for i, s := range v.Samples {
				path := url.URL{Path: filepath.ToSlash(filepath.Join(r.Session, s.Result))}
				refs = append(refs, fmt.Sprintf("[%d](%s)", i+1, path.String()))
			}
			kind := v.Kind
			if len(v.Samples) > 0 && v.Samples[0].Perf != nil {
				kind += " + perf"
			}
			fmt.Fprintf(w, "| %s | %s | %s | %s | %d/%d | %.9g | %.9g | %.9g | %s | %s | %s |\n", cell(g.Name), cell(g.Mode), cell(v.Variant), kind, v.Count, v.ExpectedSamples, v.Ns.Min, v.Ns.Median, v.Ns.Max, bop, allocs, strings.Join(refs, " "))
		}
	}
	if r.PerfVersion != "" {
		fmt.Fprintf(w, "\nCounters (%s) include the whole command, descendants, startup/setup and warmup. Counts use perf scaling; raw running percentages and runtimes remain in the linked CSV and JSON report. Instrumented timings must be kept separate from ordinary timing samples.\n\n", cell(r.PerfVersion))
		fmt.Fprintln(w, "| Group | Variant | Minimum instructions | Minimum cycles | Lowest running % | Counter samples |\n|---|---|---:|---:|---:|---|")
		for _, g := range r.Groups {
			for _, v := range g.Variants {
				ins, cycles := []float64{}, []float64{}
				percent := 100.0
				refs := []string{}
				for i, s := range v.Samples {
					if s.Perf == nil {
						continue
					}
					ins = append(ins, s.Perf.Events["instructions:u"].Count)
					cycles = append(cycles, s.Perf.Events["cycles:u"].Count)
					for _, event := range s.Perf.Events {
						if event.RunningPercent < percent {
							percent = event.RunningPercent
						}
					}
					path := url.URL{Path: filepath.ToSlash(filepath.Join(r.Session, s.Perf.File))}
					refs = append(refs, fmt.Sprintf("[%d](%s)", i+1, path.String()))
				}
				if len(ins) > 0 {
					fmt.Fprintf(w, "| %s | %s | %.9g | %.9g | %.9g | %s |\n", cell(g.Name), cell(v.Variant), summarize(ins).Min, summarize(cycles).Min, percent, strings.Join(refs, " "))
				}
			}
		}
	}
	if len(r.Excluded) > 0 {
		fmt.Fprintln(w, "\nExcluded attempts (never included in the tables):\n\n| Group | Attempt | Status | Reasons |\n|---|---:|---|---|")
		for _, a := range r.Excluded {
			fmt.Fprintf(w, "| %s | %d | %s | %s |\n", cell(a.Group), a.Attempt, cell(a.Status), cell(strings.Join(a.Reasons, "; ")))
		}
	}
	if len(r.Problems) > 0 {
		fmt.Fprintln(w, "\nCertification problems:")
		for _, p := range r.Problems {
			fmt.Fprintf(w, "\n- %s\n", cell(p))
		}
	}
}

func runCLI(args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("benchreport", flag.ContinueOnError)
	flags.SetOutput(stderr)
	session := flags.String("session", "", "one benchsession evidence directory (required)")
	format := flags.String("format", "markdown", "markdown or json")
	output := flags.String("out", "", "new output file outside the session (default stdout; never overwrite)")
	partial := flags.Bool("partial", false, "emit incomplete diagnostic report, still exit nonzero")
	if e := flags.Parse(args); e != nil {
		if e == flag.ErrHelp {
			return nil
		}
		return e
	}
	if *session == "" || flags.NArg() != 0 || (*format != "markdown" && *format != "json") {
		return fmt.Errorf("use -session DIR -format markdown|json; no positional arguments")
	}
	r, e := buildReport(*session)
	if e != nil {
		return e
	}
	if !r.Complete && !*partial {
		return fmt.Errorf("session incomplete: %s (use -partial for diagnosis)", strings.Join(r.Problems, "; "))
	}
	var data bytes.Buffer
	if *format == "json" {
		encoder := json.NewEncoder(&data)
		encoder.SetIndent("", "  ")
		if e = encoder.Encode(r); e != nil {
			return e
		}
	} else {
		renderMarkdown(&data, r)
	}
	if *output != "" {
		absolute, e := filepath.Abs(*output)
		if e != nil {
			return e
		}
		parent, e := filepath.EvalSymlinks(filepath.Dir(absolute))
		if e != nil {
			return e
		}
		absolute = filepath.Join(parent, filepath.Base(absolute))
		rel, e := filepath.Rel(r.Session, absolute)
		if e != nil || filepath.IsLocal(rel) {
			return fmt.Errorf("output must be outside the input session")
		}
		file, e := os.OpenFile(absolute, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if e != nil {
			return e
		}
		_, writeErr := file.Write(data.Bytes())
		closeErr := file.Close()
		if writeErr != nil {
			return writeErr
		}
		if closeErr != nil {
			return closeErr
		}
	} else if _, e = stdout.Write(data.Bytes()); e != nil {
		return e
	}
	if !r.Complete {
		return fmt.Errorf("partial report written; session is not certified")
	}
	return nil
}
func main() {
	if e := runCLI(os.Args[1:], os.Stdout, os.Stderr); e != nil {
		fmt.Fprintln(os.Stderr, "benchreport:", e)
		os.Exit(1)
	}
}
