package simdjson

// Registration for encoders written out per type rather than compiled from
// reflection at run time.
//
// The compiled struct encoder walks a table of fields, and the disassembly of
// that loop shows why generated code can beat it: the loop keeps six to eight
// values live across the call that writes each field -- the index, the buffer,
// the base pointer, the option flags -- and the register allocator spills them,
// while straight-line code with the offsets and key bytes as constants keeps
// two. Measured on twitter.json decoded into a struct, straight-line code using
// this package's own primitives is 43,354 ns against the compiled loop's
// 52,409.
//
// This is the seam that lets that code be used. It is deliberately small: a
// function per type, and one adapter. Whether the function is written by hand
// or emitted by a generator is not this file's concern.
//
// It is NOT a JIT. Nothing is assembled or compiled at run time; a registered
// encoder is ordinary Go, compiled by the ordinary toolchain and readable in
// the repository that owns it.

import (
	"encoding/json"
	"reflect"
	"strconv"
	"sync"
	"sync/atomic"
	"unsafe"
)

// AppendFunc writes v as JSON to the end of dst and returns the extended
// buffer. p points at a value of the registered type.
//
// The contract is exact and unforgiving, because nothing checks it at run time:
// the bytes written must be the bytes [Marshal] would have written for the same
// value under the same [Options], including the escaping and the field order.
// A registered encoder that disagrees produces wrong output with no error, so
// whatever writes one owes a differential test against [Marshal].
// [AppendFloat] rejects NaN and infinities; when fn is invoked through a
// registered encoder, that failure is returned by the encoding API. Other
// panics from fn propagate to its caller.
type AppendFunc func(dst []byte, p unsafe.Pointer, opts Options) []byte

// registeredEncoders holds what RegisterEncoder was given, keyed by type
// alone, SEPARATELY FROM THE COMPILE CACHE.
//
// It used to be written straight into encoderCache. That is where two defects
// came from and both are recorded in docs/wrong.md:
//
//   - keyed by the bare reflect.Type while encoderFor looked up
//     encKey{type, addressable}, so for eight days every generated encoder in
//     the tree was stored under a key nothing formed (entry 88 §1); and
//   - once the key was fixed, a late registration overwrote the cache for the
//     positions that re-read it (top level, map value, interface) and could
//     not touch the ones that had frozen a func value into a compiled encoder
//     (struct field, slice element, pointer target). One type, two
//     serialisations, in one program (entry 89 §2).
//
// A separate map fixes the shape rather than the symptom: this is INPUT to
// compilation, not a cache entry. compileEncoder reads it, so every position
// that resolves an encoder gets the same answer, and a registration that
// arrives after the first compile can reach nothing — which is why the one
// that arrives late panics rather than half-working.
var registeredEncoders sync.Map // reflect.Type -> encodeFn

// registeredInline is set when a registered type's kind is one that a fast
// path writes WITHOUT asking for an encoder — the fifteen scalar kinds the
// compiled interface encoder writes straight off the reflect.Value. It is read
// once, when an interface encoder is compiled, and decides whether that
// encoder has to look at the element's type at all. False in a program with no
// such registration, which is every program that registers structs, and the
// interface encoder is then exactly the one that shipped.
//
// Written under registryMu together with the registry entry itself, and only
// by a registration that completes: true here means a matching entry is in the
// map, not that one was on its way in when a panic overtook it.
var registeredInline atomic.Bool

// registeredAny marks a registration for the static element type of []any
// and map[string]any. Those containers then use compiled encoders, which keep
// the interface type intact, instead of dispatching straight on each element's
// dynamic type. Checked once per container, never through a per-element map
// lookup, and published under registryMu with the registration itself.
var registeredAny atomic.Bool

// anyEncoderCompiled freezes registrations at the first encode or compile.
// The encode boundary also covers values written entirely by encodeAny, where
// no encoder is compiled. Once true it never changes, so later encodes need
// only the atomic load in freezeRegistry.
var anyEncoderCompiled atomic.Bool

// registryMu orders a registration against the first encode and every compile.
// RegisterEncoder takes it for writing; freezeRegistry and freezeRegistryFor
// take it for reading before setting the flag above.
//
// The atomics alone close the window in ONE DIRECTION. docs/wrong.md entry 90
// §3 argued that direction and only that one: with the store ahead of the
// second load, either the compile sees the registration or the registration
// panics. BOTH can happen. The store lands, a concurrent compile reads the
// registry and builds the registered encoder into encoderCache, and the second
// load then panics -- and putting the registry back cannot un-cache what that
// compile already built, nor un-freeze the func value a struct or slice
// encoder closed over. The caller is told the registration did not take and
// one type has two serialisations in one program, which is the defect entry 89
// §2 closed, reopened by the error path of entry 90 §3's own fix.
//
// Under the lock the panic path never stores anything, so there is nothing to
// put back: a registration either completes before encoding starts, or it
// panics having touched neither the registry nor either registration flag.
//
// The read lock is taken at startup and once per (type, addressability)
// compilation. Subsequent encodes do not take it.
var registryMu sync.RWMutex

// freezeRegistry orders the first encode against registration even when the
// value is nil or follows a decoder-shape fast path without compiling a type.
func freezeRegistry() {
	if anyEncoderCompiled.Load() {
		return
	}
	registryMu.RLock()
	anyEncoderCompiled.Store(true)
	registryMu.RUnlock()
}

// freezeRegistryFor records that an encoder for t is being compiled and reads
// t's registration under the same lock, so no registration can land between
// the two. Called once per (type, addressability), from compileEncoder.
//
// The three operations under the lock are leaves. compileEncoder recurses into
// encoderFor for element types, and a recursive RLock deadlocks against a
// writer already waiting for the Lock, so the lock is released before any of
// that runs.
func freezeRegistryFor(t reflect.Type) (encodeFn, bool) {
	registryMu.RLock()
	anyEncoderCompiled.Store(true)
	f, ok := registeredEncoderFor(t)
	registryMu.RUnlock()
	return f, ok
}

// registeredEncoderFor returns the encoder registered for t.
func registeredEncoderFor(t reflect.Type) (encodeFn, bool) {
	f, ok := registeredEncoders.Load(t)
	if !ok {
		return nil, false
	}
	return f.(encodeFn), true
}

// inlineWrittenKind reports whether a value of this kind is written by a path
// that never asks for an encoder: encLeafOf's leaf fields and leaf slices, and
// the scalar arm of the compiled interface encoder. It is the union of the
// kinds those three write, not a subset of any one of them.
func inlineWrittenKind(k reflect.Kind) bool {
	switch k {
	case reflect.String, reflect.Bool, reflect.Float32, reflect.Float64,
		reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32,
		reflect.Uint64, reflect.Uintptr:
		return true
	}
	return false
}

// decoderShapeTypes are the exact types encodeAny writes from a type switch,
// before any encoder is consulted and without reflect. See encode_any.go: that
// path exists because going through the compiled encoders for a decoded
// document is an allocation per key and per value, and putting a registry
// lookup in front of it would put that cost on every element of every decoded
// document to serve a registration nobody makes.
//
// So they cannot be registered at all. The alternative is what the tree did
// until entry 89: registering int64 was honoured as a map value and ignored at
// the top level, in one program, with nothing saying so.
var decoderShapeTypes = map[reflect.Type]bool{
	reflect.TypeOf(""):                  true,
	reflect.TypeOf(false):               true,
	reflect.TypeOf(float64(0)):          true,
	reflect.TypeOf(int(0)):              true,
	reflect.TypeOf(int64(0)):            true,
	reflect.TypeOf(json.Number("")):     true,
	reflect.TypeOf([]any(nil)):          true,
	reflect.TypeOf(map[string]any(nil)): true,
}

// RegisterEncoder installs fn as the encoder for T, for [Marshal] and
// everything built on it. It is used wherever a value of type T is written
// from its type: on its own, as a struct field, a slice element, an array
// element, a map value, the target of a pointer, and inside an interface.
//
// Those seven are not "every position T can appear", which is what this said
// until docs/wrong.md entry 90 §7. A map KEY is a position T can appear in and
// is not one of them: a key is written by the map encoder as a string, out of
// the key's own text, and no encoder for T is consulted for it. Nor is T's
// appearance as a field of another registered type -- that type's own
// AppendFunc writes the whole of it.
//
// It must be called before ANYTHING is encoded ANYWHERE IN THE PROCESS,
// package-level `var` initialisers included: Go runs those before the init
// functions of the same package, so a `var x = simdjson.Marshal(...)` beside a
// registering init() has already encoded something by the time init() runs.
// Encoders are compiled once per type and a registration is read only when one
// is compiled, so a registration made later could reach some positions and not
// others. It panics rather than doing that.
//
// It also panics for the eight types a JSON decode produces -- string, bool,
// float64, int, int64, [encoding/json.Number], []any and map[string]any --
// which are written by a type switch ahead of every encoder and cannot be
// overridden at all.
//
// Registering the same type twice, both times before the first encode,
// replaces the earlier registration.
func RegisterEncoder[T any](fn AppendFunc) {
	if fn == nil {
		panic("simdjson: RegisterEncoder called with a nil function")
	}
	var zero T
	t := reflect.TypeOf(&zero).Elem()
	if decoderShapeTypes[t] {
		panic("simdjson: RegisterEncoder[" + t.String() + "]: the types a JSON " +
			"decode produces are written by a type switch ahead of every " +
			"encoder, so this registration would be used at some positions and " +
			"ignored at others; it is refused instead")
	}
	enc := encodeFn(func(e *encodeState, p unsafe.Pointer, rv reflect.Value) error {
		// AppendFunc has no error result. Convert only the private failure
		// emitted by AppendFloat; a user's panic, including a public JSON
		// error, must keep its ordinary panic behavior.
		completed := false
		var caught any
		func() {
			defer func() {
				if !completed {
					caught = recover()
				}
			}()
			// The buffer goes out and comes back rather than being appended
			// to through e, so a registered encoder needs no knowledge of the
			// encoder state and cannot get it wrong.
			e.buf = fn(e.buf, p, e.opts)
			completed = true
		}()
		if completed {
			return nil
		}
		// A nil payload can still be a panic with GODEBUG=panicnil=1.
		// Checking after the inner call also preserves runtime.Goexit: it
		// continues unwinding the goroutine and never reaches this code.
		failure, ok := caught.(appendFloatFailure)
		if !ok {
			panic(caught)
		}
		return failure.unsupportedValueError()
	})
	// ONE CHECK, UNDER THE LOCK, AHEAD OF BOTH STORES. Check-then-store on the
	// bare atomic left a window in which a compile read an empty registry, set
	// the flag, and this call then stored into a registry nothing would read
	// again -- no panic and no registered encoder. Store-then-check closed
	// that one and opened its mirror: the store lands, a compile reads it and
	// caches the registered encoder, and the check panics anyway, leaving the
	// caller told the registration did not take and the cache saying otherwise.
	// -race is silent on both, because a sync.Map and an atomic.Bool are
	// race-free at the memory model whatever they are used for.
	//
	// registryMu removes the window rather than moving it. freezeRegistryFor
	// sets the flag and reads the registry while holding the read lock, so
	// this call is either wholly before it -- the registration is in the map
	// the compile reads -- or wholly after it, and then the flag is already set
	// and this panics with the registry untouched.
	//
	// The flag ahead of the entry within the critical section, for the same
	// reason the order used to matter outside it: a compile that sees the flag
	// and not yet the entry pays one wasted lookup, one that sees the entry and
	// not the flag would write the value inline. Neither is reachable now, and
	// the order costs nothing to keep.
	registryMu.Lock()
	if anyEncoderCompiled.Load() {
		registryMu.Unlock()
		panic(lateRegistrationMessage(t))
	}
	if inlineWrittenKind(t.Kind()) {
		registeredInline.Store(true)
	}
	if t == reflect.TypeFor[any]() {
		registeredAny.Store(true)
	}
	registeredEncoders.Store(t, enc)
	registryMu.Unlock()
}

// lateRegistrationMessage names the boundary the caller crossed. It says
// "before anything is encoded" rather than "from an init function" because
// init() is not early enough on its own: package-level variable initialisers
// in the SAME package run before it, so
//
//	var warm = func() string { b, _ := simdjson.Marshal(v); return string(b) }()
//	func init()              { simdjson.RegisterEncoder[T](enc) }
//
// panics at program start, and the advice to register from an init function is
// advice to do what the author already did.
func lateRegistrationMessage(t reflect.Type) string {
	return "simdjson: RegisterEncoder[" + t.String() + "] called after " +
		"something was already encoded: encoders are compiled once, and this " +
		"registration can no longer reach the ones already built. Register " +
		"before the first encode anywhere in the process — from an init " +
		"function, and note that package-level `var` initialisers in the same " +
		"package run BEFORE init(), so a var whose initialiser marshals is " +
		"already too early"
}

// AppendString writes s as a quoted JSON string under opts, which is what a
// generated encoder needs for a string field. It is the same code [Marshal]
// uses, exported so that generated code cannot drift from it.
func AppendString(dst []byte, s string, opts Options) []byte {
	return appendQuotedOpts(dst, s, opts)
}

// AppendInt, AppendUint, AppendFloat and AppendBool are the rest of what a
// generated encoder needs for scalar fields, and are the same code [Marshal]
// uses for them.
func AppendInt(dst []byte, v int64) []byte { return appendInt(dst, v) }

// AppendUint appends v in decimal.
func AppendUint(dst []byte, v uint64) []byte { return appendUint(dst, v) }

// AppendFloat appends v in the shortest form that round-trips, as JSON
// requires. bits is 32 or 64; 32 rounds v to float32 first. It panics for NaN
// or an infinity, including overflow while rounding to float32. When called
// by a registered [AppendFunc], the encoding API returns that failure as an
// [encoding/json.UnsupportedValueError].
//
// The wrapper stays small enough to inline: the all-ones-exponent guard lives
// in the formatter, so the registered and generated hot paths pay one call per
// float, not two.
func AppendFloat(dst []byte, v float64, bits int) []byte {
	if bits == 32 {
		v = float64(float32(v))
	}
	return appendFloat(dst, v, bits)
}

// appendFloatFailure is private so registered encoders cannot accidentally
// turn their own error panics into Marshal errors. It carries only the value;
// no state or buffer from the interrupted callback escapes in the error.
type appendFloatFailure struct {
	v    float64
	bits int
}

func (f appendFloatFailure) unsupportedValueError() *json.UnsupportedValueError {
	v := reflect.ValueOf(f.v)
	if f.bits == 32 {
		v = reflect.ValueOf(float32(f.v))
	}
	return &json.UnsupportedValueError{Value: v, Str: strconv.FormatFloat(f.v, 'g', -1, f.bits)}
}

func (f appendFloatFailure) Error() string { return f.unsupportedValueError().Error() }

// AppendBool appends "true" or "false".
func AppendBool(dst []byte, v bool) []byte {
	if v {
		return append(dst, "true"...)
	}
	return append(dst, "false"...)
}
