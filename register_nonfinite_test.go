package simdjson

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unsafe"
)

type registeredFloatProbe struct {
	Leading string
	F       float64
	After   *atomic.Int32 `json:"-"`
}

type registeredPanicProbe struct{ Payload any }

type registeredGoexitProbe struct{}

type registeredReentrantFloat struct{ F float64 }

type registeredFloatWidthProbe struct {
	F    float64
	Bits int
}

func init() {
	RegisterEncoder[registeredFloatProbe](func(dst []byte, p unsafe.Pointer, opts Options) []byte {
		v := (*registeredFloatProbe)(p)
		dst = append(dst, `{"Leading":`...)
		dst = AppendString(dst, v.Leading, opts)
		dst = append(dst, `,"F":`...)
		dst = AppendFloat(dst, v.F, 64)
		if v.After != nil {
			v.After.Add(1)
		}
		return append(dst, '}')
	})
	RegisterEncoder[registeredPanicProbe](func(_ []byte, p unsafe.Pointer, _ Options) []byte {
		panic((*registeredPanicProbe)(p).Payload)
	})
	RegisterEncoder[registeredGoexitProbe](func(_ []byte, _ unsafe.Pointer, _ Options) []byte {
		runtime.Goexit()
		panic("unreachable after Goexit")
	})
	RegisterEncoder[registeredFloatWidthProbe](func(dst []byte, p unsafe.Pointer, _ Options) []byte {
		v := (*registeredFloatWidthProbe)(p)
		return AppendFloat(dst, v.F, v.Bits)
	})
	RegisterEncoder[registeredReentrantFloat](func(dst []byte, p unsafe.Pointer, opts Options) []byte {
		v := (*registeredReentrantFloat)(p)
		out, err := opts.Marshal(registeredFloatProbe{F: v.F})
		if err != nil {
			// A callback can handle a nested Marshal error itself. The
			// adapter must not retain that error in unrelated outer state.
			return AppendString(dst, "handled nested float error", opts)
		}
		return append(dst, out...)
	})
}

// Small records and batches expose the cost paid once per registered value.
// Both fixtures use ordinary JSON-compatible callbacks and finite floats.
func BenchmarkRegisteredFloat(b *testing.B) {
	rows := make([]registeredFloatProbe, 1024)
	for i := range rows {
		rows[i] = registeredFloatProbe{Leading: "sample", F: float64(i%31) + 0.25}
	}
	for _, tc := range []struct {
		name  string
		value any
	}{
		{"single", rows[0]},
		{"batch1024", rows},
	} {
		b.Run(tc.name, func(b *testing.B) {
			want, err := json.Marshal(tc.value)
			if err != nil {
				b.Fatal(err)
			}
			buf := make([]byte, 0, len(want))
			buf, err = MarshalTo(buf, tc.value)
			if err != nil || !bytes.Equal(buf, want) {
				b.Fatalf("finite registered fixture disagrees with encoding/json: %v", err)
			}
			b.SetBytes(int64(len(want)))
			b.ReportAllocs()
			for b.Loop() {
				buf, err = MarshalTo(buf[:0], tc.value)
				if err != nil {
					b.Fatal(err)
				}
			}
			if !bytes.Equal(buf, want) {
				b.Fatal("finite registered output changed during measurement")
			}
		})
	}
}

func TestRegisteredFloatStopsAtError(t *testing.T) {
	var reached atomic.Int32
	if _, err := Marshal(registeredFloatProbe{F: 1.5, After: &reached}); err != nil || reached.Load() != 1 {
		t.Fatalf("finite control did not reach registered callback: calls=%d, error=%v", reached.Load(), err)
	}
	for _, f := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		var after atomic.Int32
		v := registeredFloatProbe{Leading: "prefix", F: f, After: &after}
		_, want := json.Marshal(v)
		for _, api := range releaseAuditAPIs(0) {
			t.Run(api.name, func(t *testing.T) {
				got, err := api.marshal(v)
				if _, ok := err.(*json.UnsupportedValueError); !ok || err.Error() != want.Error() {
					t.Fatalf("error = %T %v, want %v", err, err, want)
				}
				if string(got) != api.prefix {
					t.Errorf("output on error = %q, want %q", got, api.prefix)
				}
				if after.Load() != 0 {
					t.Error("registered callback continued after invalid float")
				}
			})
		}
	}
}

func TestAppendFloatRejectsNonfinite(t *testing.T) {
	for _, bits := range []int{32, 64} {
		values := []float64{math.NaN(), math.Inf(1), math.Inf(-1)}
		if bits == 32 {
			values = append(values, math.MaxFloat64, -math.MaxFloat64)
		}
		for _, f := range values {
			t.Run(fmt.Sprintf("bits%d/%g", bits, f), func(t *testing.T) {
				var scalar any = f
				if bits == 32 {
					scalar = float32(f)
				}
				_, want := json.Marshal(scalar)
				backing := bytes.Repeat([]byte{'x'}, 128)
				panicked, value := catchRegisteredPanic(func() {
					_ = AppendFloat(backing[:7], f, bits)
				})
				if !panicked {
					t.Fatal("AppendFloat returned nonfinite JSON without a panic")
				}
				if err, ok := value.(error); !ok || err.Error() != want.Error() {
					t.Fatalf("helper failure = %T %v, want %v", value, value, want)
				}
				if !bytes.Equal(backing, bytes.Repeat([]byte{'x'}, len(backing))) {
					t.Error("rejected AppendFloat wrote through the destination")
				}
				got, err := Marshal(registeredFloatWidthProbe{F: f, Bits: bits})
				if uve, ok := err.(*json.UnsupportedValueError); !ok || uve.Error() != want.Error() {
					t.Fatalf("registered helper error = %T %v, want %v", err, err, want)
				}
				if got != nil {
					t.Errorf("registered helper returned %q with an error", got)
				}
			})
		}
	}
}

func TestAppendFloatRoundsToRequestedWidth(t *testing.T) {
	for _, bits := range []int{32, 64} {
		for _, f := range []float64{
			0, math.Copysign(0, -1), 1.00000001, -1.00000001, 16777217,
			1e-7, 1e21, math.SmallestNonzeroFloat64, math.MaxFloat32,
			math.Nextafter(float64(math.MaxFloat32), math.Inf(1)),
		} {
			var scalar any = f
			if bits == 32 {
				scalar = float32(f)
			}
			want, err := json.Marshal(scalar)
			if err != nil {
				t.Fatal(err)
			}
			got := AppendFloat([]byte("prefix:"), f, bits)
			if string(got) != "prefix:"+string(want) {
				t.Errorf("AppendFloat(%g, %d) = %q, want prefix:%s", f, bits, got, want)
			}
		}
	}
}

func TestRegisteredEncoderPreservesUserPanics(t *testing.T) {
	for _, tc := range []struct {
		name    string
		payload any
	}{
		{"string", "callback panic"},
		{"error", errors.New("callback error")},
		{"publicJSONError", &json.UnsupportedValueError{Str: "callback-supplied error"}},
		{"nil", nil},
	} {
		for _, api := range releaseAuditAPIs(0) {
			t.Run(tc.name+"/"+api.name, func(t *testing.T) {
				panicked, value := catchRegisteredPanic(func() {
					_, _ = api.marshal(registeredPanicProbe{Payload: tc.payload})
				})
				if !panicked {
					t.Fatal("registered callback panic was swallowed")
				}
				if tc.payload == nil {
					// Compare with an ordinary panic in this runtime mode.
					// GODEBUG=panicnil=1 recovers nil; the default returns a
					// *runtime.PanicNilError. Both must remain panics.
					_, direct := catchRegisteredPanic(func() { panic(nil) })
					if direct == nil {
						if value != nil {
							t.Errorf("legacy nil panic became %T %v", value, value)
						}
					} else if _, ok := value.(*runtime.PanicNilError); !ok {
						t.Errorf("default nil panic became %T %v", value, value)
					}
				} else if value != tc.payload {
					t.Errorf("panic = %T %v, want original %T %v", value, value, tc.payload, tc.payload)
				}
			})
		}
	}
}

func TestRegisteredEncoderPanicRuntimeModes(t *testing.T) {
	for _, mode := range []string{"0", "1"} {
		t.Run("panicnil="+mode, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, os.Args[0],
				"-test.run", "^(TestRegisteredEncoderPreservesUserPanics|TestRegisteredEncoderPreservesGoexit|TestRegisteredFloatStopsAtError|TestAppendFloatRejectsNonfinite)$",
				"-test.count=1", "-test.timeout=10s")
			debug := os.Getenv("GODEBUG")
			if debug != "" {
				debug += ","
			}
			cmd.Env = append(os.Environ(), "GODEBUG="+debug+"panicnil="+mode)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("panicnil=%s checks: %v\n%s", mode, err, out)
			}
		})
	}
}

func TestRegisteredEncoderPreservesGoexit(t *testing.T) {
	for _, api := range releaseAuditAPIs(0) {
		t.Run(api.name, func(t *testing.T) {
			done := make(chan bool, 1)
			go func() {
				continued := false
				defer func() { done <- continued }()
				func() {
					// Any panic, including a legacy nil panic, returns here
					// after recovery. Goexit continues unwinding the entire
					// goroutine instead and cannot reach continued=true.
					defer func() { _ = recover() }()
					_, _ = api.marshal(registeredGoexitProbe{})
				}()
				continued = true
			}()
			select {
			case continued := <-done:
				if continued {
					t.Error("registered callback Goexit became a return or panic")
				}
			case <-time.After(5 * time.Second):
				t.Fatal("registered callback Goexit did not finish its goroutine")
			}
		})
	}
}

func catchRegisteredPanic(fn func()) (panicked bool, value any) {
	panicked = true
	defer func() { value = recover() }()
	fn()
	panicked = false
	return
}

func TestRegisteredEncoderHandlesReentrantFloatError(t *testing.T) {
	for _, f := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		got, err := Marshal(registeredReentrantFloat{F: f})
		if err != nil || string(got) != `"handled nested float error"` {
			t.Fatalf("callback-handled error: got %q, %v", got, err)
		}
	}
	got, err := Marshal(registeredReentrantFloat{F: 1.5})
	want, wantErr := json.Marshal(registeredFloatProbe{F: 1.5})
	if err != nil || wantErr != nil || !bytes.Equal(got, want) {
		t.Fatalf("finite value after errors: got %q (%v), want %q (%v)", got, err, want, wantErr)
	}
}

func TestRegisteredFloatErrorAcrossWorkers(t *testing.T) {
	oldProcs := runtime.GOMAXPROCS(2)
	oldMin, oldPerWork := parallelMarshalMin, parallelMarshalPerWork
	defer func() {
		runtime.GOMAXPROCS(oldProcs)
		parallelMarshalMin, parallelMarshalPerWork = oldMin, oldPerWork
		encoderPool = sync.Pool{New: func() any { return &encodeState{} }}
	}()
	parallelMarshalMin, parallelMarshalPerWork = 1, 1
	v := make([]registeredFloatProbe, 16)
	for i := range v {
		v[i] = registeredFloatProbe{Leading: "a finite element", F: float64(i)}
	}
	// The first four elements establish the estimate. The invalid float is
	// beyond them, so a worker must turn the private failure into an error.
	v[8].F = math.Inf(1)
	v[14].F = math.Inf(-1)
	_, want := json.Marshal(v)
	for _, api := range releaseAuditAPIs(1) {
		t.Run(api.name, func(t *testing.T) {
			encoderPool = sync.Pool{New: func() any { return &encodeState{hint: 1} }}
			got, err := api.marshal(v)
			if _, ok := err.(*json.UnsupportedValueError); !ok || err.Error() != want.Error() {
				t.Fatalf("worker error = %T %v, want %v", err, err, want)
			}
			if string(got) != api.prefix {
				t.Errorf("worker error changed output to %q, want %q", got, api.prefix)
			}
		})
	}
}
