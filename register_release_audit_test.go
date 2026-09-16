package simdjson

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"reflect"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unsafe"
)

const releaseAuditChildEnv = "SIMDJSON_RELEASE_AUDIT_CHILD"

var releaseAuditAnyCalls atomic.Int32
var releaseAuditSliceCalls atomic.Int32

type releaseAuditSlice []int

func (releaseAuditSlice) MarshalJSON() ([]byte, error) {
	return []byte(`"slice-value"`), nil
}

type releaseAuditJSONSlice []int

func (releaseAuditJSONSlice) MarshalJSON() ([]byte, error) {
	return []byte(`{"whole":true}`), nil
}

type releaseAuditTextSlice []int

func (releaseAuditTextSlice) MarshalText() ([]byte, error) {
	return []byte("text-slice"), nil
}

type releaseAuditPointerSlice []int

func (*releaseAuditPointerSlice) MarshalJSON() ([]byte, error) {
	return []byte(`"pointer-only"`), nil
}

type releaseAuditLate int

// Each registration lives only in the corresponding child process, before
// any encoding. Registering any must not change unrelated test encoders.
func init() {
	switch os.Getenv(releaseAuditChildEnv) {
	case "any":
		RegisterEncoder[any](func(dst []byte, p unsafe.Pointer, opts Options) []byte {
			releaseAuditAnyCalls.Add(1)
			out, err := opts.Marshal(*(*any)(p))
			if err != nil {
				panic(err)
			}
			return append(dst, out...)
		})
	case "slice":
		RegisterEncoder[releaseAuditSlice](func(dst []byte, _ unsafe.Pointer, opts Options) []byte {
			releaseAuditSliceCalls.Add(1)
			return AppendString(dst, "slice-value", opts)
		})
		RegisterEncoder[[]int](func(dst []byte, p unsafe.Pointer, _ Options) []byte {
			releaseAuditSliceCalls.Add(1)
			// Integers have no option-dependent representation.
			out, err := json.Marshal(*(*[]int)(p))
			if err != nil {
				panic(err)
			}
			return append(dst, out...)
		})
	}
}

func runReleaseAuditChild(t *testing.T, scenario string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	parts := strings.Split(t.Name(), "/")
	for i := range parts {
		parts[i] = "^" + regexp.QuoteMeta(parts[i]) + "$"
	}
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run", strings.Join(parts, "/"), "-test.count", "1", "-test.timeout", "10s")
	cmd.Env = append(os.Environ(), releaseAuditChildEnv+"="+scenario)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("isolated %s registration check: %v\n%s", scenario, err, out)
	}
}

type releaseAuditAPI struct {
	name           string
	marshal        func(any) ([]byte, error)
	prefix, suffix string
	indent         bool
}

func releaseAuditAPIs(hint int) []releaseAuditAPI {
	return []releaseAuditAPI{
		{name: "Marshal", marshal: Marshal},
		{name: "MarshalTo", prefix: "prefix:", marshal: func(v any) ([]byte, error) {
			return MarshalTo([]byte("prefix:"), v)
		}},
		{name: "MarshalWrite", marshal: func(v any) ([]byte, error) {
			var b bytes.Buffer
			err := MarshalWrite(&b, v)
			return b.Bytes(), err
		}},
		{name: "OptionsMarshal", marshal: Std.Marshal},
		{name: "OptionsMarshalTo", prefix: "prefix:", marshal: func(v any) ([]byte, error) {
			return Std.MarshalTo([]byte("prefix:"), v)
		}},
		{name: "OptionsMarshalWrite", marshal: func(v any) ([]byte, error) {
			var b bytes.Buffer
			err := Std.MarshalWrite(&b, v)
			return b.Bytes(), err
		}},
		{name: "FastMarshal", marshal: Fast.Marshal},
		{name: "Encoder", suffix: "\n", marshal: func(v any) ([]byte, error) {
			var b bytes.Buffer
			enc := NewEncoder(&b)
			enc.es.hint = hint
			err := enc.Encode(v)
			return b.Bytes(), err
		}},
		{name: "MarshalIndent", indent: true, marshal: func(v any) ([]byte, error) {
			return MarshalIndent(v, "", "  ")
		}},
	}
}

func checkReleaseAuditEncoding(t *testing.T, api releaseAuditAPI, value any) {
	t.Helper()
	want, wantErr := json.Marshal(value)
	if api.indent {
		want, wantErr = json.MarshalIndent(value, "", "  ")
	}
	got, err := api.marshal(value)
	if wantErr != nil {
		if err == nil || err.Error() != wantErr.Error() {
			t.Errorf("error = %v, want %v (output %q)", err, wantErr, got)
		}
		if string(got) != api.prefix {
			t.Errorf("failed encode changed output: got %q, want %q", got, api.prefix)
		}
		return
	}
	want = append(append([]byte(api.prefix), want...), api.suffix...)
	if err != nil || !bytes.Equal(got, want) {
		t.Errorf("got %s, error %v, want %s", got, err, want)
	}
}

func TestReleaseAuditRegisteredAnyPositions(t *testing.T) {
	if os.Getenv(releaseAuditChildEnv) != "any" {
		runReleaseAuditChild(t, "any")
		return
	}
	var value any = 7
	for _, tc := range []struct {
		name  string
		value any
		calls int32
	}{
		{"structField", struct{ F any }{value}, 1},
		{"sliceElement", []any{value}, 1},
		{"arrayElement", [1]any{value}, 1},
		{"stringMapValue", map[string]any{"k": value}, 1},
		{"intMapValue", map[int]any{1: value}, 1},
		{"pointerTarget", &value, 1},
		{"nestedSlice", map[string]any{"k": []any{value}}, 2},
		{"nestedMap", []any{map[string]any{"k": value}}, 2},
		{"nilSliceElement", []any{nil}, 1},
		{"nilMapValue", map[string]any{"k": nil}, 1},
		{"nilSlice", []any(nil), 0},
		{"nilMap", map[string]any(nil), 0},
		{"topDynamicType", value, 0},
		{"topNil", nil, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, api := range releaseAuditAPIs(0) {
				t.Run(api.name, func(t *testing.T) {
					releaseAuditAnyCalls.Store(0)
					checkReleaseAuditEncoding(t, api, tc.value)
					if calls := releaseAuditAnyCalls.Load(); calls != tc.calls {
						t.Errorf("registered any encoder called %d times, want %d", calls, tc.calls)
					}
				})
			}
		})
	}
}

func TestReleaseAuditRegisteredSliceWarmMarshal(t *testing.T) {
	if os.Getenv(releaseAuditChildEnv) != "slice" {
		runReleaseAuditChild(t, "slice")
		return
	}
	oldProcs := runtime.GOMAXPROCS(2)
	defer runtime.GOMAXPROCS(oldProcs)
	for _, tc := range []struct {
		name  string
		value any
		calls int32
	}{
		{"registeredNamed", make(releaseAuditSlice, 8), 1},
		{"registeredUnnamed", make([]int, 8), 1},
		{"marshalJSON", make(releaseAuditJSONSlice, 8), 0},
		{"marshalText", make(releaseAuditTextSlice, 8), 0},
		{"pointerReceiverUnreachable", make(releaseAuditPointerSlice, 8), 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, api := range releaseAuditAPIs(parallelMarshalMin) {
				t.Run(api.name, func(t *testing.T) {
					// Model the hint a prior large Marshal leaves in the pool;
					// a fresh pool makes this independent of GC and test order.
					encoderPool = sync.Pool{New: func() any {
						return &encodeState{hint: parallelMarshalMin}
					}}
					releaseAuditSliceCalls.Store(0)
					checkReleaseAuditEncoding(t, api, tc.value)
					if calls := releaseAuditSliceCalls.Load(); calls != tc.calls {
						t.Errorf("whole-slice registered encoder called %d times, want %d", calls, tc.calls)
					}
				})
			}
		})
	}
}

func TestReleaseAuditRegisteredAnyParallel(t *testing.T) {
	if os.Getenv(releaseAuditChildEnv) != "any" {
		runReleaseAuditChild(t, "any")
		return
	}
	runtime.GOMAXPROCS(2)
	parallelMarshalMin, parallelMarshalPerWork = 1, 1
	value := []any{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12}
	for _, api := range releaseAuditAPIs(1) {
		t.Run(api.name, func(t *testing.T) {
			encoderPool = sync.Pool{New: func() any { return &encodeState{hint: 1} }}
			releaseAuditAnyCalls.Store(0)
			checkReleaseAuditEncoding(t, api, value)
			if calls := releaseAuditAnyCalls.Load(); calls != int32(len(value)) {
				t.Errorf("registered any encoder called %d times across workers, want %d", calls, len(value))
			}
		})
	}
}

func TestReleaseAuditDecoderShapeNilMap(t *testing.T) {
	for _, value := range []any{
		map[string]any(nil),
		[]any{map[string]any(nil)},
		map[string]any{"k": map[string]any(nil)},
	} {
		for _, api := range releaseAuditAPIs(0) {
			t.Run(api.name, func(t *testing.T) { checkReleaseAuditEncoding(t, api, value) })
		}
	}
}

func TestReleaseAuditDecoderShapeNumber(t *testing.T) {
	for _, literal := range []string{"invalid", "01", "+1", "1.", "1e", "NaN", "null", "", "0", "-0", "1.25e+4"} {
		t.Run(literal, func(t *testing.T) {
			for _, value := range []any{
				json.Number(literal),
				[]any{json.Number(literal)},
				map[string]any{"k": json.Number(literal)},
			} {
				for _, api := range releaseAuditAPIs(0) {
					t.Run(api.name, func(t *testing.T) { checkReleaseAuditEncoding(t, api, value) })
				}
			}
		})
	}
}

func TestReleaseAuditFirstFastEncodeFreezesRegistration(t *testing.T) {
	for _, api := range releaseAuditAPIs(0) {
		t.Run(api.name, func(t *testing.T) {
			for _, value := range []struct {
				name string
				v    any
			}{{"int", 7}, {"string", "x"}, {"nil", nil}} {
				t.Run(value.name, func(t *testing.T) {
					scenario := "first-encode/" + api.name + "/" + value.name
					if os.Getenv(releaseAuditChildEnv) != scenario {
						runReleaseAuditChild(t, scenario)
						return
					}
					if anyEncoderCompiled.Load() {
						t.Fatal("child encoded a value before the API under test")
					}
					checkReleaseAuditEncoding(t, api, value.v)
					var caught any
					func() {
						defer func() { caught = recover() }()
						RegisterEncoder[releaseAuditLate](func(dst []byte, p unsafe.Pointer, _ Options) []byte {
							return AppendInt(dst, int64(*(*releaseAuditLate)(p)))
						})
					}()
					if msg, ok := caught.(string); !ok || !strings.Contains(msg, "called after") {
						t.Errorf("registration after first fast encode: panic %v, want late-registration panic", caught)
					}
					if _, ok := registeredEncoderFor(reflect.TypeFor[releaseAuditLate]()); ok {
						t.Error("late registration changed the registry")
					}
				})
			}
		})
	}
}

func TestReleaseAuditRegistrationStartup(t *testing.T) {
	if os.Getenv(releaseAuditChildEnv) != "startup" {
		runReleaseAuditChild(t, "startup")
		return
	}
	if anyEncoderCompiled.Load() {
		t.Fatal("child encoded a value before the startup check")
	}
	var first, replacement int
	RegisterEncoder[releaseAuditLate](func(dst []byte, p unsafe.Pointer, _ Options) []byte {
		first++
		return AppendInt(dst, int64(*(*releaseAuditLate)(p)))
	})
	RegisterEncoder[releaseAuditLate](func(dst []byte, p unsafe.Pointer, _ Options) []byte {
		replacement++
		return AppendInt(dst, int64(*(*releaseAuditLate)(p)))
	})
	var caught any
	func() {
		defer func() { caught = recover() }()
		RegisterEncoder[releaseAuditLate](nil)
	}()
	if caught == nil {
		t.Fatal("nil callback did not panic")
	}
	checkReleaseAuditEncoding(t, releaseAuditAPI{marshal: Marshal}, releaseAuditLate(7))
	if first != 0 || replacement != 1 {
		t.Errorf("startup callback calls: first %d, replacement %d; want 0, 1", first, replacement)
	}
}

func TestReleaseAuditFirstFastEncodeWaitsForRegistration(t *testing.T) {
	if os.Getenv(releaseAuditChildEnv) != "first-lock" {
		runReleaseAuditChild(t, "first-lock")
		return
	}
	if anyEncoderCompiled.Load() {
		t.Fatal("child encoded a value before the lock check")
	}
	registryMu.Lock()
	locked := true
	defer func() {
		if locked {
			registryMu.Unlock()
		}
	}()
	started := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		close(started)
		_, err := Marshal(nil)
		done <- err
	}()
	<-started
	select {
	case err := <-done:
		t.Fatalf("first encode completed while registration held the lock: %v", err)
	case <-time.After(regWindowHold):
	}
	if anyEncoderCompiled.Load() {
		t.Error("first encode froze registration while its writer held the lock")
	}
	registryMu.Unlock()
	locked = false
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("first encode did not finish after the registry lock was released")
	}
	if !anyEncoderCompiled.Load() {
		t.Error("first nil encode did not freeze registration")
	}
}
