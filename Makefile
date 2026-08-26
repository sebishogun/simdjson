# Everything that has to pass before a commit, and the lanes that are easy to
# forget.
#
# The cross lane is here because this package reads masks that assembly kernels
# wrote, and reads them with binary.LittleEndian regardless of what the machine
# is. That is correct — the kernels write a bit per byte in a fixed order — and
# it is exactly the kind of correct that stops being true after a refactor and
# is invisible on amd64. s390x is big-endian and takes 0.4 seconds to ask.

GO ?= go
DOCKER ?= docker

.PHONY: all verify test test-nested test-race test-tiers test-purego test-cross test-huge fuzz bench fmt fmt-check vet

all: verify ## The default

# vet-v2 is IN this list, and the reason is a shape found three rounds running:
# a target that exists, is .PHONY, and is documented, but that no gate list
# runs. It was `bench-vs-test` one round; it was `vet-v2` the next one over.
# Measured — a gofmt-clean undefined identifier planted in bench/jsonv2_test.go:
#
#	make vet-vs   RC=0    make vet        RC=0
#	make vet      RC=0    make fmt-check  RC=0
#	make test-nested RC=0    make vet-v2  RC=2
#
# so before this line the one file in the repository behind a GOEXPERIMENT
# build tag was compiled by nothing a committer runs. vet-v2 sits immediately
# after vet-vs so it fails in seconds rather than after the race and tier lanes.
verify: fmt-check vet vet-vs vet-v2 test test-nested test-race test-tiers test-purego ## Everything short of the cross lane and the gate

# -timeout on every one of these and -count=1 wherever the cache could answer
# for them. `make verify` was observed printing "(cached)"; the comment above
# test-nested has said since the round that added it that no test or build
# command in this repository is allowed to run unbounded, and four targets in
# this file then did.
TEST_TIMEOUT ?= 600s
RACE_TIMEOUT ?= 1200s

test: ## Run the suite
	$(GO) test -count=1 -timeout $(TEST_TIMEOUT) ./...

# bench/ and tools/ are separate modules, so `go test ./...` from the root
# reaches neither. The cross-library conformance fixtures (bench/crosslib_test.go
# and friends) and the chart mapper's gates (tools/benchchart) live there, and a
# test no target runs is a test that does not run — a sibling repo shipped a
# decoder with zero happy-path coverage exactly that way.
#
# -count=1 because a gate that can be served from the test cache is a gate
# that can pass without running: all three packages here came back "(cached)"
# on a tree whose tests had never been run in this checkout. -timeout because
# no test or build command in this repository is allowed to run unbounded.
NESTED_TIMEOUT ?= 600s

test-nested: ## Tests of the nested bench/ and tools/ modules
	cd bench && $(GO) test -count=1 -timeout $(NESTED_TIMEOUT) ./...
	cd tools && $(GO) test -count=1 -timeout $(NESTED_TIMEOUT) ./...

test-race: ## The suite under the race detector
	$(GO) test -race -count=1 -timeout $(RACE_TIMEOUT) ./...

test-tiers: ## Once per instruction-set tier simd.go can dispatch to
	@for t in scalar sse2 avx2 avx512; do \
		printf '%-10s ' "$$t"; \
		GOSIMD=$$t $(GO) test -count=1 -timeout $(TEST_TIMEOUT) ./... || exit 1; \
	done

test-purego: ## Against simd.go's portable reference
	$(GO) test -count=1 -timeout $(TEST_TIMEOUT) -tags purego ./...

# The tests skipped by -short are the ones that build nine megabyte documents
# or twenty thousand stream records. They are worth their seconds on a real
# machine and are minutes under emulation, which is the only place -short is
# passed.
test-cross: ## arm64, s390x and ppc64le under docker + qemu
	@for p in linux/arm64 linux/s390x linux/ppc64le; do \
		echo "--- $$p"; \
		$(DOCKER) run --rm --platform $$p -v "$(PWD)":/src -w /src \
			-e GOFLAGS=-buildvcs=false -e CGO_ENABLED=0 golang:1.26 \
			sh -c 'go test -short -vet=off -timeout 1200s ./...' || exit 1; \
	done

# THE MULTI-GIGABYTE LANE. Maintainer-only, run by hand, and NEVER a
# prerequisite of `verify` or of anything `verify` reaches.
#
# `huge_test.go`'s three SIMDJSON_HUGE tests and `bench/huge_test.go`'s four
# `-huge` tests were reachable only by someone who read docs/verification.md
# and reconstructed the flags. That is not safety, it is obscurity: the person
# who eventually wants them types a `go test` by hand, and a bare `go test` on
# a lane that allocates about 16 GiB is exactly how this machine's OOM killer
# came to take the desktop (CLAUDE.md, docs/wrong.md).
#
# So the flags are written down once, with the cap attached. GOMEMLIMIT makes
# the Go GC fight rather than grow; `ulimit -v` is the hard backstop that kills
# the test binary instead of the session; `timeout` bounds the wall clock. Read
# HUGE_MEM_KB against the machine's RAM before running it -- the default is
# 24 GiB of address space, which is a cap, not a recommendation.
HUGE_MEM_KB     ?= 25165824
HUGE_MEMLIMIT   ?= 18GiB
HUGE_WALL       ?= 3600
HUGE_GO_TIMEOUT ?= 3300s
HUGE_BYTES      ?= 1e9

test-huge: ## The 16 GiB lane, by hand, capped. Never in verify. Read HUGE_MEM_KB first.
	@echo "test-huge allocates about 16 GiB. cap: ulimit -v $(HUGE_MEM_KB) KiB, GOMEMLIMIT=$(HUGE_MEMLIMIT), timeout $(HUGE_WALL)s"
	( ulimit -v $(HUGE_MEM_KB); \
	  SIMDJSON_HUGE=1 GOMEMLIMIT=$(HUGE_MEMLIMIT) timeout $(HUGE_WALL) \
	  $(GO) test -count=1 -timeout $(HUGE_GO_TIMEOUT) \
	    -run 'TestBracketStackOverflow|TestPositionAtMaxDocument|TestOverMaxDocument' . )
	cd bench && ( ulimit -v $(HUGE_MEM_KB); \
	  GOMEMLIMIT=$(HUGE_MEMLIMIT) timeout $(HUGE_WALL) \
	  $(GO) test -count=1 -timeout $(HUGE_GO_TIMEOUT) -run 'TestHuge' \
	    -huge -huge-bytes $(HUGE_BYTES) . )

# ---------------------------------------------------------------- performance
#
# Every number in the README was measured once by hand, which is how they were
# arrived at and also how they rot: a change that costs 10% looks exactly like
# one that costs nothing until somebody re-runs the benchmark and remembers what
# it used to say. A 10% regression in canada's parse shipped and sat there for
# four commits before it was noticed by accident. This makes the remembering the
# machine's job.
#
# The benchmarks are in bench_gate_test.go, in this package, so the gate runs
# without the competing libraries installed. They need the corpora in /tmp and
# skip without them.

BENCH_BASELINE = testdata/bench/$(shell $(GO) env GOARCH).txt
# Eight, not six. The baseline is a minimum, and a minimum over fewer samples
# sits further above the true floor -- so recording at six and comparing against
# a baseline taken at eight makes every benchmark look slower than it is.
BENCH_COUNT   ?= 8
BENCH_OUT     ?= /tmp/simdjson-bench-$(shell $(GO) env GOARCH).txt

.PHONY: bench-run bench-check bench-update bench-agree bench-vs bench-vs-test bench-suite bench-charts bench-all vet-vs vet-v2

bench-run: ## Run the gate benchmarks and write the raw output
	$(GO) test -run '^$$' -bench 'BenchmarkGate' -count $(BENCH_COUNT) -shuffle=on . > $(BENCH_OUT)

bench-v2: ## The stdlib rows under GOEXPERIMENT=jsonv2, the engine Go 1.27 makes default
	cd bench && GOEXPERIMENT=jsonv2 go test -run '^$$' -bench 'JSONv2Native|/stdlib' -benchtime 30x -count=3 .

easyjson-gen: ## Regenerate the easyjson mirror types (stale codegen skews rows silently)
	cd bench && go run github.com/mailru/easyjson/easyjson -all easyjson_types.go

bench-check: bench-run ## Benchmark and fail on anything slower than the baseline
	cd tools && $(GO) run ./benchcheck -baseline ../$(BENCH_BASELINE) $(BENCH_OUT)

# Two independent runs, and they have to agree before either is a baseline.
#
# The usual control -- re-measure something the change cannot touch -- is not
# always available: a change to the number scanner is on Parse, Scan and Valid
# for every corpus and leaves nothing untouched. Two runs agreeing is the check
# that is always available. See docs/wrong.md entries 21 and 23; both times a
# baseline was nearly recorded from a run something else was using.
bench-agree: ## Record twice and fail unless the two runs agree
	$(GO) test -run '^$$' -bench 'BenchmarkGate' -count $(BENCH_COUNT) -shuffle=on . > $(BENCH_OUT).1
	$(GO) test -run '^$$' -bench 'BenchmarkGate' -count $(BENCH_COUNT) -shuffle=on . > $(BENCH_OUT).2
	cd tools && $(GO) run ./benchcheck -agree -threshold 5 -baseline $(BENCH_OUT).1 $(BENCH_OUT).2
	@cat $(BENCH_OUT).1 > $(BENCH_OUT)
	@grep '^Benchmark' $(BENCH_OUT).2 >> $(BENCH_OUT)
	@echo "the two runs agree; $(BENCH_OUT) holds both, $(shell expr $(BENCH_COUNT) \* 2) samples each"

bench-update: bench-run ## Re-record the baseline. Say why in the commit message.
	cd tools && $(GO) run ./benchcheck -update -baseline ../$(BENCH_BASELINE) $(BENCH_OUT)
	@echo "baseline updated: $(BENCH_BASELINE)"

FUZZTIME ?= 60s

# Every one of these compares against encoding/json and demands the same bytes
# and the same error-or-not, which is the only standard worth holding a JSON
# library to.
#
# The output is captured rather than piped to tail, because `go test | tail -1`
# reports tail's exit status and tail always succeeds. This target could not
# fail: it printed whatever the last line said -- including the word FAIL -- and
# carried on to the next fuzzer and then exited 0. A found crasher would not
# have stopped it either.
#
# FUZZ_LIST so a single fuzzer can be run at length: make fuzz FUZZ_LIST=FuzzSetPath FUZZTIME=10m
# Fourteen, not ten. FuzzAppendIntMatchesStrconv, FuzzRenderMatchesStdlib,
# FuzzSchubfachAgainstStrconv and FuzzSetPath exist in the tree and were in no
# list -- FuzzSetPath is named in this file's own example line below. A fuzz
# target nothing runs is a fuzz target that does not exist.
# TestEveryFuzzTargetIsInTheFuzzList holds the two sides together.
FUZZ_LIST ?= FuzzAgainstStdlib FuzzUnmarshalAgainstStdlib FuzzMarshalAgainstStdlib \
             FuzzTextOpsAgainstStdlib FuzzDecoderAgainstStdlib FuzzTokenAgainstStdlib \
             FuzzWindowElements FuzzWindowObject FuzzValidUTF8Gate FuzzParseFloatFast \
             FuzzAppendIntMatchesStrconv FuzzRenderMatchesStdlib \
             FuzzSchubfachAgainstStrconv FuzzSetPath

fuzz: ## Fuzz each differential against encoding/json for FUZZTIME each
	@fail=0; \
	for f in $(FUZZ_LIST); do \
		printf '%-32s ' "$$f"; \
		if out=$$($(GO) test -run '^$$' -fuzz $$f -fuzztime $(FUZZTIME) . 2>&1); then \
			printf '%s\n' "$$out" | tail -1; \
		else \
			printf 'FAILED\n'; \
			printf '%s\n' "$$out" | tail -30; \
			fail=1; \
		fi; \
	done; \
	if [ $$fail -ne 0 ]; then echo; echo "a fuzzer failed; the output above is its last 30 lines"; exit 1; fi

bench: ## Every benchmark once
	$(GO) test -run '^$$' -bench . -benchmem ./...

# The comparison against the other Go JSON libraries. A separate module, so
# `go get` of this one does not pull sonic, goccy, gjson and the rest, and so
# their versions move independently of ours.
#
# This is where docs/competition.md's numbers come from. It used to live in a
# temporary directory on one machine, read its corpora from /tmp and skip when
# they were missing -- so the table was reproducible by nobody, including on the
# machine that produced it once the files aged out.
VS_COUNT ?= 8
VS_BENCH ?= .
BENCH_BIN  ?= /tmp/simdjson-bench.test
BENCH_SNAP ?= docs/bench/compare-$(shell date +%F).json

bench-vs: ## Measure against sonic, goccy, gjson, fastjson, minio and the stdlib
	cd bench && $(GO) test -run '^$$' -bench '$(VS_BENCH)' -count $(VS_COUNT) .

# The runner behind bench-suite: one process per benchmark, shuffled order,
# minima of $(VS_COUNT) samples, slow rows skipped past the discovery
# threshold. This is the beyond-reproach measurement; bench-vs is its quick,
# in-process ancestor.
bench-suite: ## Build the comparison harness, run one process per benchmark
	cd bench && $(GO) test -c -o $(BENCH_BIN) .
	cd tools && $(GO) run ./benchrunner -bench-bin $(BENCH_BIN) -cwd ../bench -benchtime 250ms -count $(VS_COUNT) -out ../$(BENCH_SNAP)

# The figures are derived data: committed so the README renders, regenerated
# by bench-charts, and only meaningful together with the snapshot that made
# them. The snapshot names its machine, tier and date in its own fields.
bench-charts: ## Render the figures from the latest snapshot
	cd tools && $(GO) run ./benchchart -in ../$(BENCH_SNAP) -out ../docs/figures

bench-all: bench-suite bench-charts ## Full measurement plus render

# The agreement checks that live in bench/. This was a byte-identical copy of
# test-nested's first line and appeared in no gate list, which is how the
# cross-library conformance fixture came to run under a target nobody ran.
# `make verify` reaches these tests through test-nested; this target is the
# hand-run shortcut for the bench module alone, and carries the same flags so
# the two cannot drift into meaning different things.
bench-vs-test: ## The agreement checks in bench/ alone (verify runs them via test-nested)
	cd bench && $(GO) test -count=1 -timeout $(NESTED_TIMEOUT) ./...

# bench/jsonv2_test.go is behind //go:build goexperiment.jsonv2, so no ordinary
# gate COMPILES it: an API drift in encoding/json/v2 shows up whenever somebody
# next runs bench-v2, which may be months. This vets it for the cost of a vet.
vet-v2: ## Vet the bench module with the jsonv2 experiment on
	cd bench && GOEXPERIMENT=jsonv2 $(GO) vet ./...

vet-vs: ## go vet the comparison module
	cd bench && $(GO) vet ./...
	@out=$$(cd bench && gofmt -l .); if [ -n "$$out" ]; then echo "not gofmt-clean:"; echo "$$out"; exit 1; fi

fmt: ## Format
	$(GO) fmt ./...

fmt-check: ## Fail if anything is not gofmt-clean
	@out=$$(gofmt -l .); if [ -n "$$out" ]; then echo "not gofmt-clean:"; echo "$$out"; exit 1; fi

vet: ## go vet
	$(GO) vet ./...

bench-cpp: ## The C++ simdjson baseline on the same corpora (fetches the amalgamation)
	@test -f bench/cpp/simdjson.cpp || (cd bench/cpp && \
	  curl -sL -o simdjson.h https://github.com/simdjson/simdjson/releases/download/v4.6.4/simdjson.h && \
	  curl -sL -o simdjson.cpp https://github.com/simdjson/simdjson/releases/download/v4.6.4/simdjson.cpp)
	@mkdir -p /tmp/simdjson-cpp && for c in twitter citm canada numbers github_events apache_builds gsoc-2018 instruments update-center mesh mesh.pretty marine_ik; do \
	  zcat testdata/bench/corpus/$$c.json.gz > /tmp/simdjson-cpp/$$c.json; done
	cd bench/cpp && clang++ -O3 -std=c++20 -march=native -o /tmp/simdjson-cpp/baseline baseline.cpp simdjson.cpp
	/tmp/simdjson-cpp/baseline /tmp/simdjson-cpp/twitter.json /tmp/simdjson-cpp/citm.json /tmp/simdjson-cpp/canada.json \
	  /tmp/simdjson-cpp/numbers.json /tmp/simdjson-cpp/github_events.json /tmp/simdjson-cpp/apache_builds.json \
	  /tmp/simdjson-cpp/gsoc-2018.json /tmp/simdjson-cpp/instruments.json /tmp/simdjson-cpp/update-center.json \
	  /tmp/simdjson-cpp/mesh.json /tmp/simdjson-cpp/mesh.pretty.json /tmp/simdjson-cpp/marine_ik.json
