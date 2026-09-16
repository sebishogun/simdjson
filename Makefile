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
BENCH_WORK_DIR ?= $(CURDIR)/.bench
override BENCH_WORK_DIR := $(abspath $(BENCH_WORK_DIR))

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
		$(DOCKER) run --rm --platform $$p -v "$(CURDIR)":/src -w /src \
			-e GOFLAGS=-buildvcs=false -e CGO_ENABLED=0 golang:1.26 \
			sh -c 'go test -short -count=1 -vet=off -timeout 1200s ./...' || exit 1; \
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
HUGE_BYTES      ?= 1000000000

test-huge: ## Large-input lane with explicit memory/time caps. Never in verify.
	@echo "test-huge can exceed the default virtual-memory cap. cap: ulimit -v $(HUGE_MEM_KB) KiB, GOMEMLIMIT=$(HUGE_MEMLIMIT), timeout $(HUGE_WALL)s"
	( ulimit -v $(HUGE_MEM_KB) && \
	  SIMDJSON_HUGE=1 GOMEMLIMIT=$(HUGE_MEMLIMIT) timeout $(HUGE_WALL) \
	  $(GO) test -count=1 -timeout $(HUGE_GO_TIMEOUT) \
	    -run 'TestBracketStackOverflow|TestPositionAtMaxDocument|TestOverMaxDocument' . )
	cd bench && ( ulimit -v $(HUGE_MEM_KB) && \
	  GOMEMLIMIT=$(HUGE_MEMLIMIT) timeout $(HUGE_WALL) \
	  $(GO) test -v -count=1 -timeout $(HUGE_GO_TIMEOUT) -run 'TestHuge' . \
	    -huge -huge-bytes $(HUGE_BYTES) )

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
# without the competing libraries installed. They read the vendored corpora
# from testdata/bench/corpus and fail if those inputs are unavailable.

BENCH_BASELINE = testdata/bench/$(shell $(GO) env GOARCH).txt
# Eight, not six. The baseline is a minimum, and a minimum over fewer samples
# sits further above the true floor -- so recording at six and comparing against
# a baseline taken at eight makes every benchmark look slower than it is.
BENCH_COUNT   ?= 8
BENCH_OUT     ?= $(BENCH_WORK_DIR)/gate-$(shell $(GO) env GOARCH).txt

.PHONY: bench-run bench-check bench-update bench-agree bench-vs bench-vs-test bench-suite bench-charts bench-all vet-vs vet-v2

bench-run: ## Run the gate benchmarks and write the raw output
	@mkdir -p '$(dir $(BENCH_OUT))'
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
	@mkdir -p '$(dir $(BENCH_OUT))'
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
FUZZ_TIMEOUT ?= 150s
FUZZ_PROCESS_TIMEOUT ?= 180s
FUZZ_PARALLEL ?= 2
FUZZ_LOG_DIR ?= $(BENCH_WORK_DIR)/fuzz/$(shell date -u +%Y%m%dT%H%M%SZ)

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
	@mkdir -p '$(FUZZ_LOG_DIR)'; fail=0; \
	for f in $(FUZZ_LIST); do \
		printf '%s\n' "$$f"; log='$(FUZZ_LOG_DIR)'/"$$f.log"; \
		if timeout -k 20s $(FUZZ_PROCESS_TIMEOUT) $(GO) test -run '^$$' -timeout $(FUZZ_TIMEOUT) \
		    -parallel $(FUZZ_PARALLEL) -fuzz "^$$f$$" -fuzztime $(FUZZTIME) . > "$$log" 2>&1; then \
			cat "$$log"; \
		else \
			printf 'FAILED\n'; cat "$$log"; \
			fail=1; \
		fi; \
	done; \
	if [ $$fail -ne 0 ]; then echo "a fuzzer failed; full output retained in $(FUZZ_LOG_DIR)"; exit 1; fi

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
BENCH_BIN  ?= $(BENCH_WORK_DIR)/bin/comparison.test
BENCH_SNAP ?= docs/bench/compare-$(shell date +%F).json

bench-vs: ## Measure against sonic, goccy, gjson, fastjson, minio and the stdlib
	cd bench && $(GO) test -run '^$$' -bench '$(VS_BENCH)' -count $(VS_COUNT) .

# The runner behind bench-suite: one process per benchmark, shuffled order,
# minima of $(VS_COUNT) samples, slow rows skipped past the discovery
# threshold. This is the beyond-reproach measurement; bench-vs is its quick,
# in-process ancestor.
bench-suite: ## Build the comparison harness, run one process per benchmark
	@mkdir -p '$(dir $(BENCH_BIN))'
	cd bench && $(GO) test -c -o $(BENCH_BIN) .
	cd tools && $(GO) run ./benchrunner -bench-bin $(BENCH_BIN) -cwd ../bench -benchtime 250ms -count $(VS_COUNT) -out ../$(BENCH_SNAP)

.PHONY: bench-session
bench-session: ## Run an explicit interleaved plan; BENCH_SESSION_ARGS may include -dry-run
	@test -n "$(BENCH_SESSION_PLAN)" || { echo 'set BENCH_SESSION_PLAN to a version 1 JSON plan'; exit 1; }
	cd tools && $(GO) run -mod=readonly ./benchsession -plan "$(abspath $(BENCH_SESSION_PLAN))" $(BENCH_SESSION_ARGS)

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
	@out=$$(find . \( -path './.git' -o -path './.bench' \) -prune -o -type f -name '*.go' -exec gofmt -l {} +) || exit $$?; \
	if [ -n "$$out" ]; then echo "not gofmt-clean:"; echo "$$out"; exit 1; fi

vet: ## go vet
	$(GO) vet ./...

# Repeatable benchmark sessions. Preparation builds and checks inputs before
# benchsession waits for quiet and starts recording performance measurements.
BENCH_PREP_TIMEOUT ?= 300s
BENCH_SAMPLES ?= 8
BENCH_PLAN_ARGS ?=
CPP_PLAN_ARGS ?= -cpus 1

.PHONY: bench-tools bench-root-prepare bench-go-prepare bench-cpp-prepare bench-jsonv2-prepare bench-root bench-go bench-cpp-suite bench-jsonv2 bench-repeat bench-cpp bench-report
.NOTPARALLEL: bench-repeat
.PHONY: bench-generated bench-generated-prepare

bench-tools:
	@mkdir -p '$(BENCH_WORK_DIR)/bin'
	cd tools && timeout $(BENCH_PREP_TIMEOUT) $(GO) build -mod=readonly -o '$(BENCH_WORK_DIR)/bin/benchrunner' ./benchrunner
	cd tools && timeout $(BENCH_PREP_TIMEOUT) $(GO) build -mod=readonly -o '$(BENCH_WORK_DIR)/bin/benchsession' ./benchsession
	cd tools && timeout $(BENCH_PREP_TIMEOUT) $(GO) build -mod=readonly -o '$(BENCH_WORK_DIR)/bin/benchplan' ./benchplan
	cd tools && timeout $(BENCH_PREP_TIMEOUT) $(GO) build -mod=readonly -o '$(BENCH_WORK_DIR)/bin/benchinventory' ./benchinventory
	cd tools && timeout $(BENCH_PREP_TIMEOUT) $(GO) build -mod=readonly -o '$(BENCH_WORK_DIR)/bin/benchreport' ./benchreport

bench-report: bench-tools ## Validate a saved session and print result tables
	@test -n "$(BENCH_REPORT_SESSION)" || { echo 'set BENCH_REPORT_SESSION to a saved session directory'; exit 1; }
	'$(BENCH_WORK_DIR)/bin/benchreport' -session '$(abspath $(BENCH_REPORT_SESSION))' $(BENCH_REPORT_ARGS)

bench-root-prepare: bench-tools
	'$(BENCH_WORK_DIR)/bin/benchinventory' -root '$(CURDIR)' -suite root -out '$(BENCH_WORK_DIR)/inventory/root'
	timeout $(BENCH_PREP_TIMEOUT) $(GO) test -mod=readonly -c -o '$(BENCH_WORK_DIR)/bin/root.test' .
	'$(BENCH_WORK_DIR)/bin/benchplan' -root '$(CURDIR)' -work '$(BENCH_WORK_DIR)' -suite root -binary '$(BENCH_WORK_DIR)/bin/root.test' -runner '$(BENCH_WORK_DIR)/bin/benchrunner' -out '$(BENCH_WORK_DIR)/plans/root.json' -samples $(BENCH_SAMPLES) $(BENCH_PLAN_ARGS)

bench-go-prepare: bench-tools
	'$(BENCH_WORK_DIR)/bin/benchinventory' -root '$(CURDIR)' -suite go -out '$(BENCH_WORK_DIR)/inventory/go'
	cd bench && timeout $(BENCH_PREP_TIMEOUT) $(GO) test -mod=readonly -c -o '$(BENCH_WORK_DIR)/bin/comparison.test' .
	'$(BENCH_WORK_DIR)/bin/benchplan' -root '$(CURDIR)' -work '$(BENCH_WORK_DIR)' -suite go -binary '$(BENCH_WORK_DIR)/bin/comparison.test' -runner '$(BENCH_WORK_DIR)/bin/benchrunner' -out '$(BENCH_WORK_DIR)/plans/go.json' -samples $(BENCH_SAMPLES) $(BENCH_PLAN_ARGS)

bench-generated-prepare: bench-tools
	'$(BENCH_WORK_DIR)/bin/benchinventory' -root '$(CURDIR)' -suite generated -out '$(BENCH_WORK_DIR)/inventory/generated'
	timeout $(BENCH_PREP_TIMEOUT) $(GO) test -mod=readonly -c -o '$(BENCH_WORK_DIR)/bin/generated.test' ./internal/gentest
	'$(BENCH_WORK_DIR)/bin/benchplan' -root '$(CURDIR)' -work '$(BENCH_WORK_DIR)' -suite generated -binary '$(BENCH_WORK_DIR)/bin/generated.test' -runner '$(BENCH_WORK_DIR)/bin/benchrunner' -out '$(BENCH_WORK_DIR)/plans/generated.json' -samples $(BENCH_SAMPLES) $(BENCH_PLAN_ARGS)

bench-cpp-prepare: bench-go-prepare bench-cpp
	'$(BENCH_WORK_DIR)/bin/benchplan' -root '$(CURDIR)' -work '$(BENCH_WORK_DIR)' -suite cpp -binary '$(BENCH_WORK_DIR)/bin/comparison.test' -runner '$(BENCH_WORK_DIR)/bin/benchrunner' -out '$(BENCH_WORK_DIR)/plans/cpp.json' -cpp-bin '$(CPP_BIN)' -cpp-version '$(CPP_VERSION)' -cpp-compiler '$(CPP_CXX)' -cpp-flags '$(CPP_CXXFLAGS)' -samples $(BENCH_SAMPLES) $(CPP_PLAN_ARGS) $(BENCH_PLAN_ARGS)

bench-jsonv2-prepare: bench-tools
	'$(BENCH_WORK_DIR)/bin/benchinventory' -root '$(CURDIR)' -suite jsonv2 -out '$(BENCH_WORK_DIR)/inventory/jsonv2'
	cd bench && GOEXPERIMENT=jsonv2 timeout $(BENCH_PREP_TIMEOUT) $(GO) test -mod=readonly -c -o '$(BENCH_WORK_DIR)/bin/jsonv2.test' .
	'$(BENCH_WORK_DIR)/bin/benchplan' -root '$(CURDIR)' -work '$(BENCH_WORK_DIR)' -suite go -binary '$(BENCH_WORK_DIR)/bin/jsonv2.test' -runner '$(BENCH_WORK_DIR)/bin/benchrunner' -manifest testdata/bench/jsonv2-manifest.txt -out '$(BENCH_WORK_DIR)/plans/jsonv2.json' -samples $(BENCH_SAMPLES) $(BENCH_PLAN_ARGS)

bench-root: bench-root-prepare ## Root benchmarks, with raw samples and background monitoring
	'$(BENCH_WORK_DIR)/bin/benchsession' -plan '$(BENCH_WORK_DIR)/plans/root.json' $(BENCH_SESSION_ARGS)

bench-go: bench-go-prepare ## All inventoried Go comparison cases
	'$(BENCH_WORK_DIR)/bin/benchsession' -plan '$(BENCH_WORK_DIR)/plans/go.json' $(BENCH_SESSION_ARGS)

bench-generated: bench-generated-prepare ## Generated encoders and their reference comparisons
	'$(BENCH_WORK_DIR)/bin/benchsession' -plan '$(BENCH_WORK_DIR)/plans/generated.json' $(BENCH_SESSION_ARGS)

bench-cpp-suite: bench-cpp-prepare ## Matched Go/C++ comparisons on twelve corpora
	'$(BENCH_WORK_DIR)/bin/benchsession' -plan '$(BENCH_WORK_DIR)/plans/cpp.json' $(BENCH_SESSION_ARGS)

bench-jsonv2: bench-jsonv2-prepare ## Experimental encoding/json/v2 and stdlib compatibility rows
	'$(BENCH_WORK_DIR)/bin/benchsession' -plan '$(BENCH_WORK_DIR)/plans/jsonv2.json' $(BENCH_SESSION_ARGS)

bench-repeat: bench-root bench-generated bench-go bench-cpp-suite bench-jsonv2 ## Run the five timing suites sequentially

CPP_VERSION ?= 4.6.11
CPP_CXX ?= clang++
CPP_CXXFLAGS ?= -O3 -std=c++20 -march=native
CPP_WORK_DIR ?= $(BENCH_WORK_DIR)/cpp
CPP_SOURCE_DIR ?= $(CPP_WORK_DIR)/$(CPP_VERSION)
CPP_BIN ?= $(CPP_WORK_DIR)/baseline-$(CPP_VERSION)
CPP_BUILD_TIMEOUT ?= 180s
CPP_TIMEOUT ?= 120s
# With no CPP_ARGS this target prepares the executable only. Select one case
# explicitly; expected values come from bench's TestCPPPeerReference output.
# For interleaving use --samples 1 and invoke each peer eight times externally.
CPP_ARGS ?=

bench-cpp: ## Build latest-pinned C++ peer; run one bounded case when CPP_ARGS is supplied
	@set -eu; src='$(CPP_SOURCE_DIR)'; mkdir -p "$$src"; \
	  if test -f "$$src/version" && test "$$(cat "$$src/version")" = '$(CPP_VERSION)'; then \
	    mv "$$src/version" "$$src/.source-version"; \
	  fi; \
	  if ! (test -s "$$src/simdjson.h" && test -s "$$src/simdjson.cpp" && \
	        test -f "$$src/.source-version" && test "$$(cat "$$src/.source-version")" = '$(CPP_VERSION)' && \
	        cd "$$src" && sha256sum -c SHA256SUMS >/dev/null 2>&1); then \
	    base='https://github.com/simdjson/simdjson/releases/download/v$(CPP_VERSION)'; \
	    curl --fail --location --silent --show-error --connect-timeout 15 --max-time 120 -o "$$src/simdjson.h.tmp" "$$base/simdjson.h"; \
	    curl --fail --location --silent --show-error --connect-timeout 15 --max-time 120 -o "$$src/simdjson.cpp.tmp" "$$base/simdjson.cpp"; \
	    test -s "$$src/simdjson.h.tmp"; test -s "$$src/simdjson.cpp.tmp"; \
	    grep -Fq '#define SIMDJSON_VERSION "$(CPP_VERSION)"' "$$src/simdjson.h.tmp"; \
	    mv "$$src/simdjson.h.tmp" "$$src/simdjson.h"; mv "$$src/simdjson.cpp.tmp" "$$src/simdjson.cpp"; \
	    (cd "$$src" && sha256sum simdjson.h simdjson.cpp > SHA256SUMS); \
	    printf '%s\n' '$(CPP_VERSION)' > "$$src/.source-version"; \
	  fi
	@mkdir -p '$(dir $(CPP_BIN))'
	timeout $(CPP_BUILD_TIMEOUT) $(CPP_CXX) $(CPP_CXXFLAGS) -I'$(CPP_SOURCE_DIR)' \
	  -o '$(CPP_BIN)' bench/cpp/baseline.cpp '$(CPP_SOURCE_DIR)/simdjson.cpp'
	@if test -n '$(CPP_ARGS)'; then \
	  timeout $(CPP_TIMEOUT) '$(CPP_BIN)' $(CPP_ARGS); \
	else \
	  printf 'built %s; pass CPP_ARGS with --operation, --file, --iterations and independent expected values\n' '$(CPP_BIN)'; \
	fi
