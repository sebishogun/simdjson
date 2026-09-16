package simdjson

import (
	"bytes"
	"encoding"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"strconv"
	"sync"
	"unsafe"

	"github.com/sebishogun/simd"
)

// Marshal returns the JSON encoding of v.
//
// It is [encoding/json.Marshal]'s contract — the same escaping, the same tag
// handling, the same sorted map keys, the same treatment of nil — produced by an
// encoder compiled once per type rather than by walking reflect for every
// field. Where the two could differ they are held together by a differential
// fuzz test rather than by inspection.
func Marshal(v any) ([]byte, error) {
	e := encoderPool.Get().(*encodeState)
	// Encoded straight into the buffer that gets handed back, rather than into
	// the pooled one and then copied out of it. The copy was the whole output,
	// once per call: 600 KB on a document of tweets, and a quarter of what
	// Marshal cost.
	//
	// The pooled buffer cannot be handed out — it goes back to the pool and the
	// next caller would overwrite the last one's result — so what the pool
	// carries instead is the size the last encode needed. A fresh buffer of
	// that size grows no more than the first one did.
	saved := e.buf
	e.buf, e.opts = make([]byte, 0, e.hint), Std
	err := e.marshal(v)
	out := e.buf
	if len(out) > e.hint {
		e.hint = len(out)
	}
	e.buf = saved
	encoderPool.Put(e)
	if err != nil {
		return nil, err
	}
	return out, nil
}

// MarshalTo appends the JSON encoding of v to dst and returns the extended
// slice.
//
// The shape a server wants: one buffer, reused across responses, so encoding a
// stream of payloads does not allocate a new one for each.
func MarshalTo(dst []byte, v any) ([]byte, error) {
	e := encoderPool.Get().(*encodeState)
	e.buf, e.opts = e.buf[:0], Std
	err := e.marshal(v)
	if err != nil {
		encoderPool.Put(e)
		return dst, err
	}
	dst = append(dst, e.buf...)
	encoderPool.Put(e)
	return dst, nil
}

type encodeState struct {
	buf     []byte
	opts    Options
	scratch [64]byte

	// Cycle detection, encoding/json's exact scheme: free until the
	// pointer/map/slice nesting depth passes startDetectingCyclesAfter,
	// then every revisited address is an UnsupportedValueError instead of
	// a stack overflow. ptrSeen is lazily allocated -- a document a
	// thousand pointers deep is already not the fast path.
	ptrLevel uint
	ptrSeen  map[any]struct{}

	// addrTyp and addrVal give the top-level value somewhere to live that has
	// an address. A value taken out of an interface has none, and the compiled
	// encoders work from pointers, so one copy is unavoidable — but allocating
	// somewhere to put it is not. Held on the pooled encoder, it is one
	// allocation per type rather than one per call, which on a stream is one
	// per type rather than one per record.
	addrTyp reflect.Type
	addrVal reflect.Value
	addrFn  encodeFn

	// mapKeyTyp/mapKeyV and mapValsTyp/mapVals are the map encoder's two pieces
	// of reflect scaffolding, held here for the reason addrVal above is: one
	// allocation per type rather than one per call. A four-entry map cost four
	// allocations, and three of them were these -- reflect.New for the key
	// cell, and MakeSlice's header and backing array for the values.
	//
	// mapValsBusy guards against a map nested inside a map of the SAME type.
	// The values slice is read during the write loop, so an inner encode
	// reusing it would overwrite the outer one's values and produce an object
	// whose names all had the wrong values under them. The inner encode
	// allocates instead. The key cell needs no such guard: it is consumed
	// immediately after SetIterKey, and the walk that uses it has finished
	// before any value encoder runs.
	mapKeyTyp   reflect.Type
	mapKeyV     reflect.Value
	mapValsTyp  reflect.Type
	mapVals     reflect.Value
	mapValsBusy bool

	// hint is how many bytes the last encode through this state produced, so
	// the next Marshal can size its buffer without growing into it.
	hint int

	// noParallel marks a state doing one worker's share of a parallel encode,
	// so the range it is given cannot shard again -- the goroutine count would
	// otherwise grow with nesting.
	noParallel bool

	// lastTyp and lastFn remember the encoder used for the previous value
	// reached through an interface.
	//
	// A map[string]any or a []any looks up an encoder per element, and that
	// lookup hashes an interface -- HashTrieMap.Load plus nilinterhash were 14%
	// of marshalling a decoded document. Real documents are homogeneous: every
	// element of an array is the same shape, and the values of a map mostly
	// are, so the previous answer is usually this answer.
	//
	// One entry, not a map. A second map lookup to avoid a map lookup would be
	// no better, and a one-entry cache costs a comparison.
	lastTyp reflect.Type
	lastFn  encodeFn

	// kvbuf is where every map encoder in this encode collects its keys.
	//
	// One growing buffer with stack discipline -- a nested map takes a slice
	// from the end and gives it back on the way out -- instead of two fresh
	// slices per map, which is what MapKeys plus a pairs slice cost. A decoded
	// twitter.json is thousands of nested maps, and this package allocated
	// 44,960 times to marshal it against goccy's 1,870.
	kvbuf []kv

	// anybuf is where encodeStringMap collects its entries, with the same
	// stack discipline as kvbuf: a nested map takes the space after this one's
	// and gives it back. Plain strings and interfaces, not reflect.Values,
	// which is the whole point -- see encode_any.go.
	anybuf []kvAny
}

// encoderForCached is encoderFor with the previous answer checked first.
//
// Only for values reached through an interface, where the type is not known
// until it is in hand. The compiled paths resolve their encoders once at
// compile time and must not pay this comparison.
func (e *encodeState) encoderForCached(t reflect.Type) encodeFn {
	if e.lastTyp == t {
		return e.lastFn
	}
	f := encoderFor(t, false)
	e.lastTyp, e.lastFn = t, f
	return f
}

// addressable returns a pointer to rv's data, reusing this encoder's scratch
// when rv has no address of its own. marshal is the only caller and is never
// re-entered, so the scratch cannot be in use by an outer frame.
func (e *encodeState) addressable(rv reflect.Value) unsafe.Pointer {
	if rv.CanAddr() {
		return unsafe.Pointer(rv.UnsafeAddr())
	}
	if t := rv.Type(); e.addrTyp != t {
		e.addrVal, e.addrTyp, e.addrFn = reflect.New(t).Elem(), t, encoderFor(t, false)
	}
	e.addrVal.Set(rv)
	return unsafe.Pointer(e.addrVal.UnsafeAddr())
}

var encoderPool = sync.Pool{New: func() any { return &encodeState{buf: make([]byte, 0, 512)} }}

func (e *encodeState) marshal(v any) error {
	freezeRegistry()
	if v == nil {
		e.buf = append(e.buf, "null"...)
		return nil
	}
	rv := reflect.ValueOf(v)
	// A large top-level slice encodes across workers; see encode_parallel.go.
	// Before encodeAny, because []any -- what a decoded document is -- is
	// exactly the shape the parallel arm exists for. []byte is base64, not a
	// sequence, and stays serial whatever its size.
	if rv.Kind() == reflect.Slice && rv.Type().Elem().Kind() != reflect.Uint8 && !e.noParallel {
		if ok, err := e.marshalParallelSlice(rv); ok {
			return err
		}
	}
	// The value out of an interface is not addressable, and the compiled
	// encoders work from a pointer. One copy, at the top level only.
	//
	// The encoder for the type is looked up alongside the scratch and cached
	// with it. encoderFor is a sync.Map keyed by reflect.Type, so it hashes an
	// interface and walks a trie -- fine once, and 15% of a stream when it is
	// once per value.
	// The shapes a JSON decode produces, written without reflect. See
	// encode_any.go: going through the compiled encoders for these means an
	// allocation per key and per value, because every reflect operation on a
	// map boxes its result.
	if ok, err := e.encodeAny(v); ok {
		return err
	}
	p := e.addressable(rv)
	if e.addrFn != nil && e.addrTyp == rv.Type() {
		return e.addrFn(e, p, rv)
	}
	// false: the scratch copy above has an address, but the value the caller
	// handed to Marshal does not, and the language decides by the latter.
	return encoderFor(rv.Type(), false)(e, p, rv)
}

// encodeFn writes one value.
//
// It takes both a pointer and a reflect.Value because the compiled path uses
// the pointer — a field's address is its parent's plus a fixed offset — while
// the cases that still need reflection (interfaces, maps, anything with its own
// MarshalJSON) need the Value. Whichever a given encoder uses, the other is
// cheap to carry.
type encodeFn func(e *encodeState, p unsafe.Pointer, rv reflect.Value) error

var encoderCache sync.Map // reflect.Type -> encodeFn

// encWaiter is a type's cache entry while its encoder is being compiled. A
// lookup during compilation gets a function that waits for ready and then
// runs the real encoder -- which serves both recursion in the type graph (the
// same goroutine embedding a reference to the encoder it is mid-way through
// compiling; nothing WAITS until the encode actually runs, by which time the
// compile has finished) and concurrent first use of one type from several
// goroutines.
//
// The previous shape was a stub that resolved itself from the cache through a
// sync.Once. Under concurrent first use, a second goroutine could run the
// stub while the cache still held the stub, and the Once then pinned self to
// the stub itself -- infinite recursion, permanently, on that path. Serial
// code could never arrange that; the parallel Marshal arm arranged it on its
// first day. The waiter has no such state: it waits until the compiling
// goroutine has published the real function, however early it is called.
type encWaiter struct {
	fn    encodeFn
	ready chan struct{}
}

func (w *encWaiter) wait(e *encodeState, p unsafe.Pointer, rv reflect.Value) error {
	<-w.ready
	return w.fn(e, p, rv)
}

// encKey is the compile key. The same type needs two encoders -- one for
// positions where a pointer-receiver marshaler is reachable and one for
// positions where the language says it is not -- so addressability is part of
// the key rather than a runtime check on every value.
type encKey struct {
	t    reflect.Type
	addr bool
}

// encoderFor returns the encoder for t in a position whose addressability is
// addr. Slice elements and the target of a pointer are addressable; map
// values, values inside an interface, and anything reached through a
// non-addressable value are not.
func encoderFor(t reflect.Type, addr bool) encodeFn {
	k := encKey{t, addr}
	if f, ok := encoderCache.Load(k); ok {
		switch v := f.(type) {
		case encodeFn:
			return v
		case *encWaiter:
			return v.wait
		}
	}
	w := &encWaiter{ready: make(chan struct{})}
	if prev, loaded := encoderCache.LoadOrStore(k, w); loaded {
		// Someone else got here first; use whatever they published.
		switch v := prev.(type) {
		case encodeFn:
			return v
		case *encWaiter:
			return v.wait
		}
	}
	f := compileEncoder(t, addr)
	w.fn = f
	close(w.ready)
	encoderCache.Store(k, f)
	return f
}

var (
	marshalerType     = reflect.TypeOf((*json.Marshaler)(nil)).Elem()
	textMarshalerType = reflect.TypeOf((*encoding.TextMarshaler)(nil)).Elem()
)

func compileEncoder(t reflect.Type, addr bool) encodeFn {
	// Compilation freezes registrations too, so direct encoder lookups have
	// the same boundary as marshal. Once an encoder exists, a registration
	// made later cannot reach it. One store per type, never per element.
	//
	// The record and the read are ONE operation under registryMu, so a
	// registration cannot land between them and be both stored and refused --
	// see the comment on registryMu.
	//
	// A registration outranks everything below it, MarshalJSON included: it is
	// an explicit statement about how T is written. It is also the encoder for
	// T at both addressability keys, because an AppendFunc over an
	// unsafe.Pointer knows nothing about addressability.
	if f, ok := freezeRegistryFor(t); ok {
		return f
	}
	// A marshaler on the value receiver is reachable from any position. One on
	// the pointer receiver needs an address, and Go does not give a copy one:
	// a map value, an array element reached through a value, or a value inside
	// an interface encodes plainly, however available its storage looks from
	// here. Taking the address of a copy is exactly the mistake that made this
	// package disagree with encoding/json on eight shapes (docs/wrong.md).
	if t.Implements(marshalerType) || t.Implements(textMarshalerType) ||
		(addr && (reflect.PointerTo(t).Implements(marshalerType) ||
			reflect.PointerTo(t).Implements(textMarshalerType))) {
		return encodeViaStdlib(t, addr)
	}
	switch t.Kind() {
	case reflect.String:
		if t == numberRType {
			return func(e *encodeState, p unsafe.Pointer, rv reflect.Value) error {
				return e.writeNumberLiteral(*(*string)(p))
			}
		}
		return func(e *encodeState, p unsafe.Pointer, rv reflect.Value) error {
			e.writeString(*(*string)(p))
			return nil
		}
	case reflect.Bool:
		return func(e *encodeState, p unsafe.Pointer, rv reflect.Value) error {
			if *(*bool)(p) {
				e.buf = append(e.buf, "true"...)
			} else {
				e.buf = append(e.buf, "false"...)
			}
			return nil
		}
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return encodeIntFn(t)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return encodeUintFn(t)
	case reflect.Float32, reflect.Float64:
		return encodeFloatFn(t)
	case reflect.Struct:
		return compileStructEncoder(t, addr)
	case reflect.Pointer:
		return compilePointerEncoder(t)
	case reflect.Slice:
		return compileSliceEncoder(t)
	case reflect.Array:
		return compileArrayEncoder(t, addr)
	case reflect.Map:
		return compileMapEncoder(t)
	case reflect.Interface:
		plain := compileInterfaceEncoder(t)
		// The scalar arm below writes a value of a registered type without
		// ever asking for its encoder. Whether any registered type has such a
		// kind is settled before the first compile -- RegisterEncoder panics
		// after it -- so the question is asked once, here, and a program with
		// no such registration compiles exactly the encoder that shipped.
		if registeredInline.Load() {
			return withRegisteredInterfaceElems(t, plain)
		}
		return plain
	}
	return func(e *encodeState, p unsafe.Pointer, rv reflect.Value) error {
		return &json.UnsupportedTypeError{Type: t}
	}
}

// withRegisteredInterfaceElems is compileInterfaceEncoder's encoder with the
// element's type tested first, for the build where some registered type is of
// a kind the scalar arm writes inline. It is paid only by programs that made
// such a registration, and only for values reached through an interface.
//
// The test is a KIND MASK and then a linear scan of a FROZEN LIST, both
// captured in the closure at compile time, and neither is the sync.Map load
// this used to do. Measured on 2,000 rows x 3 interface fields, one
// registration, minimum of nine interleaved runs -- the numbers are in
// docs/wrong.md entry 90 §5. The registry cannot change under the closure:
// compileEncoder sets anyEncoderCompiled before it gets here and
// RegisterEncoder panics after that flag is set, so the list this reads is
// final.
func withRegisteredInterfaceElems(t reflect.Type, plain encodeFn) encodeFn {
	mask, regs := frozenInlineRegistrations()
	if len(regs) == 0 {
		// Unreachable since registryMu: registeredInline is written under the
		// lock beside the registry entry and only by a registration that
		// completes, so true here means the entry is in the map. It used to be
		// reachable, by a registration that stored and then panicked. Kept
		// because a closure over an empty list is correct but slower, and this
		// is the compile, not the encode.
		return plain
	}
	return func(e *encodeState, p unsafe.Pointer, rv reflect.Value) error {
		if !rv.IsValid() {
			rv = reflect.NewAt(t, p).Elem()
		}
		if !rv.IsNil() {
			el := rv.Elem()
			// The mask answers for every element whose kind nobody registered
			// -- every string, float and bool in a decoded document when the
			// registration was for a named int64 -- without one type compare.
			if mask&(uint32(1)<<uint(el.Kind())) != 0 {
				et := el.Type()
				for i := range regs {
					if regs[i].typ == et {
						// Through encoderForCached, not the registered
						// function directly: whichever encoder for this type
						// is in the cache is the one every other position
						// uses, and this position must not be the one that
						// disagrees.
						return e.encoderForCached(et)(e, ptrOf(el), el)
					}
				}
			}
		}
		return plain(e, p, rv)
	}
}

// inlineReg is one registered type whose kind a fast path writes inline. The
// encoder is not held here -- the dispatch goes through encoderForCached, so
// this list only has to answer "is this type registered".
type inlineReg struct{ typ reflect.Type }

// frozenInlineRegistrations reads registeredEncoders once and returns a plain
// slice plus a bitmask of the kinds in it. Called at compile time only.
func frozenInlineRegistrations() (uint32, []inlineReg) {
	var mask uint32
	var out []inlineReg
	registeredEncoders.Range(func(k, _ any) bool {
		rt := k.(reflect.Type)
		if inlineWrittenKind(rt.Kind()) {
			mask |= uint32(1) << uint(rt.Kind())
			out = append(out, inlineReg{rt})
		}
		return true
	})
	return mask, out
}

// compileInterfaceEncoder writes a value out of an interface.
func compileInterfaceEncoder(t reflect.Type) encodeFn {
	return func(e *encodeState, p unsafe.Pointer, rv reflect.Value) error {
		// Rebuilt from the pointer when the caller had no Value to give.
		// The compiled struct path passes only a pointer, so without this
		// every interface-typed field encoded as null.
		if !rv.IsValid() {
			rv = reflect.NewAt(t, p).Elem()
		}
		if rv.IsNil() {
			e.buf = append(e.buf, "null"...)
			return nil
		}
		el := rv.Elem()
		// A type that decides its own representation decides it here too. The
		// scalar arm below writes fifteen kinds straight off the reflect.Value
		// without ever asking for an encoder, and that meant a MarshalJSON or
		// a MarshalText on a named string, int or bool was honoured at every
		// position EXCEPT inside an interface -- so a []any field printed
		// ["x"] where encoding/json printed ["MJ"] (docs/wrong.md entry 90 §1).
		//
		// NumMethod first: a type with no methods cannot implement a
		// one-method interface, and that is every type a decoded document is
		// made of -- string, float64, bool, json.Number, []any and
		// map[string]any all answer 0 -- so the method-table walk Implements
		// does is not done on the path that matters.
		//
		// The dispatch goes through encoderForCached, which keys on addr=false,
		// and that is what an interface element is: a pointer-receiver-only
		// marshaler is NOT called for it, matching encoding/json, because Go
		// gives a value pulled out of an interface no address.
		// et once. It was scoped inside the `if` below, and the two later
		// users -- the numberRType compare in the String arm and the fallback
		// lookup at the bottom -- each called el.Type() again, so a string-kind
		// interface value paid for two calls and a json.Number for three.
		// reflect.Value.Type is a call the compiler cannot common up.
		et := el.Type()
		// A type that decides its own representation decides it here too.
		if et.NumMethod() != 0 &&
			(et.Implements(marshalerType) || et.Implements(textMarshalerType)) {
			return e.encoderForCached(et)(e, ptrOf(el), el)
		}
		// The scalars are written straight from the reflect.Value.
		//
		// The compiled encoders work from a pointer, and a value pulled out
		// of an interface has no address, so reaching one means ptrOf --
		// which is a reflect.New and an allocation per value. On a decoded
		// document that is an allocation for every string, number and bool
		// in it, and malloc was 17% of marshalling one.
		//
		// reflect.Value can read a scalar without an address. Only the
		// composites, which need a pointer to walk, still pay.
		switch el.Kind() {
		case reflect.String:
			if et == numberRType {
				return e.writeNumberLiteral(el.String())
			}
			e.buf = appendQuotedOpts(e.buf, el.String(), e.opts)
			return nil
		case reflect.Bool:
			if el.Bool() {
				e.buf = append(e.buf, "true"...)
			} else {
				e.buf = append(e.buf, "false"...)
			}
			return nil
		case reflect.Float64, reflect.Float32:
			f := el.Float()
			if math.IsInf(f, 0) || math.IsNaN(f) {
				return &json.UnsupportedValueError{Str: strconv.FormatFloat(f, 'g', -1, 64)}
			}
			bits := 64
			if el.Kind() == reflect.Float32 {
				bits = 32
			}
			e.buf = appendFloat(e.buf, f, bits)
			return nil
		case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
			e.buf = appendInt(e.buf, el.Int())
			return nil
		case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
			e.buf = appendUint(e.buf, el.Uint())
			return nil
		}
		return e.encoderForCached(et)(e, ptrOf(el), el)
	}
}

// ptrOf returns an addressable pointer to rv's data, copying to the heap when
// rv is not addressable — which is the case for a value pulled out of an
// interface.
func ptrOf(rv reflect.Value) unsafe.Pointer {
	if rv.CanAddr() {
		return unsafe.Pointer(rv.UnsafeAddr())
	}
	c := reflect.New(rv.Type()).Elem()
	c.Set(rv)
	return unsafe.Pointer(c.UnsafeAddr())
}

// marshalerError is encoding/json's own error for a failed MarshalJSON or
// MarshalText, with the METHOD NAME it prints set correctly.
//
// json.MarshalerError takes the name out of an unexported field and a zero one
// reads "MarshalJSON" whichever method failed, so every composite literal built
// outside encoding/json says MarshalJSON. This package built five of them, and
// two are on the MarshalText path: a failing MarshalText was reported as
// "json: error calling MarshalJSON for type T", at every position and with or
// without `,string` (docs/wrong.md entry 91 §5).
//
// The field is set through reflect rather than by returning a different error
// type, because the TYPE is part of the v1 surface: compat.go aliases
// MarshalerError and callers type-assert and unwrap it. If a future Go renames
// or drops the field, the guards leave the error exactly as it reads today.
func marshalerError(t reflect.Type, err error, srcFunc string) error {
	me := &json.MarshalerError{Type: t, Err: err}
	f := reflect.ValueOf(me).Elem().FieldByName("sourceFunc")
	if f.IsValid() && f.Kind() == reflect.String && f.CanAddr() {
		reflect.NewAt(f.Type(), unsafe.Pointer(f.UnsafeAddr())).Elem().SetString(srcFunc)
	}
	return me
}

// encodeViaStdlib defers to encoding/json for the types that decide their own
// representation.
//
// A type with MarshalJSON can return anything, including something that needs
// compacting or HTML-escaping, and reproducing that faithfully is work with no
// speed to gain: these types are rare and their own method dominates whatever
// wraps it.
func encodeViaStdlib(t reflect.Type, addr bool) encodeFn {
	if t.Kind() == reflect.Interface {
		// An interface type that itself implements the marshaler: assert on
		// the interface value, do not unwrap it. Unwrapping loses the static
		// type, and stdlib would re-dispatch on the dynamic one -- where a
		// typed nil pointer becomes null instead of a call into a marshaler
		// that accepts its nil receiver ("0zenil0" in stdlib's own tests).
		asJSON := t.Implements(marshalerType)
		return func(e *encodeState, p unsafe.Pointer, rv reflect.Value) error {
			if !rv.IsValid() {
				rv = reflect.NewAt(t, p).Elem()
			}
			if rv.IsNil() {
				e.buf = append(e.buf, "null"...)
				return nil
			}
			if asJSON {
				b, err := rv.Interface().(json.Marshaler).MarshalJSON()
				if err != nil {
					return marshalerError(t, err, "MarshalJSON")
				}
				return e.writeRawCompact(b, t)
			}
			b, err := rv.Interface().(encoding.TextMarshaler).MarshalText()
			if err != nil {
				return marshalerError(t, err, "MarshalText")
			}
			e.writeString(string(b))
			return nil
		}
	}
	// A marshaler on the pointer receiver only exists through the address;
	// marshalling the value copy would silently fall back to the plain
	// representation, which is what stdlib does only when no address exists.
	// ptrOnly means the method lives on the pointer receiver. compileEncoder
	// only routes here when that is reachable, so addr is true whenever this
	// matters; the conjunction states the invariant rather than trusting it.
	ptrOnly := addr && !t.Implements(marshalerType) && !t.Implements(textMarshalerType)
	asJSON := t.Implements(marshalerType) || reflect.PointerTo(t).Implements(marshalerType)
	return func(e *encodeState, p unsafe.Pointer, rv reflect.Value) error {
		var iv any
		if ptrOnly && p != nil {
			iv = reflect.NewAt(t, p).Interface()
		} else {
			if !rv.IsValid() {
				rv = reflect.NewAt(t, p).Elem()
			}
			iv = rv.Interface()
		}
		// The marshaler is called directly and its raw bytes compacted with
		// this encoder's own escape setting. Routing through json.Marshal
		// re-escaped HTML unconditionally, so SetEscapeHTML(false) never
		// reached anything a MarshalJSON produced.
		if asJSON {
			if m, ok := iv.(json.Marshaler); ok {
				if mv := reflect.ValueOf(iv); mv.Kind() == reflect.Pointer && mv.IsNil() {
					e.buf = append(e.buf, "null"...)
					return nil
				}
				b, err := m.MarshalJSON()
				if err != nil {
					return marshalerError(t, err, "MarshalJSON")
				}
				return e.writeRawCompact(b, t)
			}
		}
		if tm, ok := iv.(encoding.TextMarshaler); ok {
			if mv := reflect.ValueOf(iv); mv.Kind() == reflect.Pointer && mv.IsNil() {
				e.buf = append(e.buf, "null"...)
				return nil
			}
			b, err := tm.MarshalText()
			if err != nil {
				return marshalerError(t, err, "MarshalText")
			}
			e.writeString(string(b))
			return nil
		}
		// Neither assertion held, so the marshaler is unreachable from this
		// value and the plain representation is what stdlib would write. It is
		// written here rather than delegated: routing through json.Marshal
		// linked encoding/json's whole encoder into every binary that used
		// this package, to produce output this package can produce itself.
		//
		// Looked up at run time rather than compiled into the closure: doing
		// it eagerly would recurse through encodeViaStdlib for this same type.
		// addr false is what makes compileEncoder pick the kind-based encoder,
		// which is the whole point of coming here.
		return encoderFor(t, false)(e, p, rv)
	}
}

// writeRawCompact appends a marshaler's output compacted, escaping HTML only
// when this encoder's options say to -- stdlib's appendCompact contract.
func (e *encodeState) writeRawCompact(b []byte, t reflect.Type) error {
	var cb bytes.Buffer
	if e.opts.EscapeHTML {
		json.HTMLEscape(&cb, b)
		b = cb.Bytes()
		cb = bytes.Buffer{}
	}
	if err := json.Compact(&cb, b); err != nil {
		// MarshalJSON, not Compact: stdlib reports a compact failure against
		// the method that produced the bytes.
		return marshalerError(t, err, "MarshalJSON")
	}
	e.buf = append(e.buf, cb.Bytes()...)
	return nil
}

func encodeIntFn(t reflect.Type) encodeFn {
	switch t.Kind() {
	case reflect.Int:
		return func(e *encodeState, p unsafe.Pointer, rv reflect.Value) error {
			e.buf = appendInt(e.buf, int64(*(*int)(p)))
			return nil
		}
	case reflect.Int8:
		return func(e *encodeState, p unsafe.Pointer, rv reflect.Value) error {
			e.buf = appendInt(e.buf, int64(*(*int8)(p)))
			return nil
		}
	case reflect.Int16:
		return func(e *encodeState, p unsafe.Pointer, rv reflect.Value) error {
			e.buf = appendInt(e.buf, int64(*(*int16)(p)))
			return nil
		}
	case reflect.Int32:
		return func(e *encodeState, p unsafe.Pointer, rv reflect.Value) error {
			e.buf = appendInt(e.buf, int64(*(*int32)(p)))
			return nil
		}
	}
	return func(e *encodeState, p unsafe.Pointer, rv reflect.Value) error {
		e.buf = appendInt(e.buf, *(*int64)(p))
		return nil
	}
}

func encodeUintFn(t reflect.Type) encodeFn {
	switch t.Kind() {
	case reflect.Uint:
		return func(e *encodeState, p unsafe.Pointer, rv reflect.Value) error {
			e.buf = appendUint(e.buf, uint64(*(*uint)(p)))
			return nil
		}
	case reflect.Uint8:
		return func(e *encodeState, p unsafe.Pointer, rv reflect.Value) error {
			e.buf = appendUint(e.buf, uint64(*(*uint8)(p)))
			return nil
		}
	case reflect.Uint16:
		return func(e *encodeState, p unsafe.Pointer, rv reflect.Value) error {
			e.buf = appendUint(e.buf, uint64(*(*uint16)(p)))
			return nil
		}
	case reflect.Uint32:
		return func(e *encodeState, p unsafe.Pointer, rv reflect.Value) error {
			e.buf = appendUint(e.buf, uint64(*(*uint32)(p)))
			return nil
		}
	case reflect.Uintptr:
		// Read as a uintptr, not through the uint64 fallback below.
		//
		// A uintptr is the WORD size, so on a 64-bit build the fallback happens
		// to be right and on a 32-bit one it reads four bytes past the end of
		// the field -- emitting whatever follows it in the struct as part of
		// the number. Not a truncation or a wrong sign: an out-of-bounds read
		// whose output changes run to run.
		//
		// It was invisible because the package could not be COMPILED for a
		// 32-bit target at all (an untyped math.MaxUint32 overflowed int), so
		// the lane that would have caught it did not exist. The stdlib-derived
		// roundtrip test found it within minutes of the lane building:
		// UintptrStr held 44 and marshaled as 599487055524790316.
		return func(e *encodeState, p unsafe.Pointer, rv reflect.Value) error {
			e.buf = appendUint(e.buf, uint64(*(*uintptr)(p)))
			return nil
		}
	}
	// Uint64 only. Every other width is handled above, and this read is
	// correct for it on every platform.
	return func(e *encodeState, p unsafe.Pointer, rv reflect.Value) error {
		e.buf = appendUint(e.buf, *(*uint64)(p))
		return nil
	}
}

func encodeFloatFn(t reflect.Type) encodeFn {
	bits := t.Bits()
	return func(e *encodeState, p unsafe.Pointer, rv reflect.Value) error {
		var f float64
		if bits == 32 {
			f = float64(*(*float32)(p))
		} else {
			f = *(*float64)(p)
		}
		if math.IsInf(f, 0) || math.IsNaN(f) {
			return &json.UnsupportedValueError{Str: strconv.FormatFloat(f, 'g', -1, bits)}
		}
		e.buf = appendFloat(e.buf, f, bits)
		return nil
	}
}

// appendFloat writes a float the way encoding/json does.
//
// Not simply AppendFloat with 'g': the standard library uses 'f' unless the
// exponent is extreme, and then rewrites e+07 as e+7. Byte-identical output is
// the whole point of a drop-in encoder, so the shape is copied exactly.
// unsupportedNonfinite is encoding/json's rejection of a float with no JSON
// representation. The compiled float leaves check before appending and return
// it; generated and registered encoders reach the same decision through
// AppendFloat's panic, which their adapter converts to this error.
func unsupportedNonfinite(f float64, bits int) error {
	return &json.UnsupportedValueError{Str: strconv.FormatFloat(f, 'g', -1, bits)}
}

func appendFloat(b []byte, f float64, bits int) []byte {
	// NaN and infinities have no JSON representation. Generated and registered
	// encoders reach this guard through the thin AppendFloat wrapper; their
	// adapter turns the panic into encoding/json's UnsupportedValueError.
	// Internal callers check first and return that error themselves, so here
	// it is a last-resort net.
	if math.Float64bits(f)&0x7ff0000000000000 == 0x7ff0000000000000 {
		panic(appendFloatFailure{f, bits})
	}
	// A float that is a whole number prints as that whole number, and printing
	// an integer is far cheaper than the shortest-representation search a float
	// needs. `f` is the format this always uses below 1e21, and `f` with a
	// precision of -1 gives "3" for 3.0, which is what appendInt gives too.
	//
	// Worth having because whole numbers are most of the floats in real JSON:
	// counts, ids, prices in whole units, anything that was an integer before
	// it was put in a float64 field.
	//
	// The bound is what makes the exact integer also the *shortest* decimal that
	// round-trips, which is what a precision of -1 asks for. Below 2^53 every
	// integer is exactly representable as a float64 and no two share a value,
	// so no shorter decimal can round-trip to the same float — 1e15 leaves room
	// under that and is well inside the 1e21 where the format changes to 'e'.
	//
	// A float32 is checked for round-tripping as a float32, where only integers
	// below 2^24 are distinct. Above that the shortest decimal is not the exact
	// value: float32(123456792) prints as 123456790, and using the exact
	// integer would disagree with the standard library.
	//
	// Negative zero has to be excluded by hand: it is a whole number, and
	// int64(-0.0) is 0, which would print "0" where the standard library
	// prints "-0".
	abs := math.Abs(f)
	lim := 1e15
	if bits == 32 {
		lim = 1 << 24
	}
	if abs < lim && f == math.Trunc(f) && !(f == 0 && math.Signbit(f)) {
		return appendInt(b, int64(f))
	}
	// Not `if i := int64(f); float64(i) == f`, which looks cheaper and is 2-3%
	// slower: math.Trunc is one ROUNDSD, and a conversion out to an integer and
	// back is two conversions with worse latency plus a range test to make the
	// first one defined. Measured, twice, on both Marshal and MarshalTo.

	// A float32 goes to strconv, which finds the shortest decimal that
	// round-trips as a float32. Schubfach here is the float64 algorithm and its
	// answer is the shortest for a float64, which is a different and longer
	// string for the same value.
	if bits == 32 {
		return appendFloatStrconv(b, f, 32)
	}
	// The rest -- zero of either sign, the format rule, Schubfach itself and
	// the render -- is one kernel call: simd v1.17.0's FormatFloat64 is the
	// same transliteration this package carried in Go, 1.65x faster as C.
	// The Go copy above (schubfach.go) stays as the differential's oracle.
	if n := len(b); cap(b)-n >= 25 {
		return b[:n+simd.FormatFloat64(b[n:n+25], f)]
	}
	var tmp [25]byte
	return append(b, tmp[:simd.FormatFloat64(tmp[:], f)]...)
}

// appendFloatStrconv is the path this used to take everywhere, kept for
// float32 and as the thing the tests compare against.
func appendFloatStrconv(b []byte, f float64, bits int) []byte {
	abs := math.Abs(f)
	fmtc := byte('f')
	if abs != 0 {
		if bits == 64 && (abs < 1e-6 || abs >= 1e21) ||
			bits == 32 && (float32(abs) < 1e-6 || float32(abs) >= 1e21) {
			fmtc = 'e'
		}
	}
	b = strconv.AppendFloat(b, f, fmtc, -1, bits)
	if fmtc == 'e' {
		n := len(b)
		if n >= 4 && b[n-4] == 'e' && b[n-3] == '-' && b[n-2] == '0' {
			b[n-2] = b[n-1]
			b = b[:n-1]
		}
	}
	return b
}

func compilePointerEncoder(t reflect.Type) encodeFn {
	elem := t.Elem()
	inner := encoderFor(elem, true) // the target of a pointer is addressable
	return func(e *encodeState, p unsafe.Pointer, rv reflect.Value) error {
		ep := *(*unsafe.Pointer)(p)
		if ep == nil {
			e.buf = append(e.buf, "null"...)
			return nil
		}
		if e.ptrLevel++; e.ptrLevel > startDetectingCyclesAfter {
			if err := e.enterCycle(ep, t); err != nil {
				e.ptrLevel--
				return err
			}
			defer delete(e.ptrSeen, ep)
		}
		var erv reflect.Value
		if rv.IsValid() {
			erv = rv.Elem()
		}
		err := inner(e, ep, erv)
		e.ptrLevel--
		return err
	}
}

// startDetectingCyclesAfter is encoding/json's threshold: below it cycle
// tracking costs nothing, beyond it every pointer, map and slice address is
// remembered for the descent.
const startDetectingCyclesAfter = 1000

// enterCycle records an address about to be descended into, or reports the
// cycle if it is already on the path.
func (e *encodeState) enterCycle(p any, t reflect.Type) error {
	if _, ok := e.ptrSeen[p]; ok {
		return &json.UnsupportedValueError{Str: fmt.Sprintf("encountered a cycle via %s", t)}
	}
	if e.ptrSeen == nil {
		e.ptrSeen = make(map[any]struct{})
	}
	e.ptrSeen[p] = struct{}{}
	return nil
}

func compileSliceEncoder(t reflect.Type) encodeFn {
	elem := t.Elem()
	// The registry check is here and not only in encLeafOf: base64 is a THIRD
	// route around encoderFor, and a registered `type b byte` in a []b was
	// written as base64 with nothing to say so.
	if _, ok := registeredEncoderFor(elem); ok {
		return compileGeneralSliceEncoder(t)
	}
	if elem.Kind() == reflect.Uint8 && !elem.Implements(marshalerType) &&
		!reflect.PointerTo(elem).Implements(marshalerType) &&
		!elem.Implements(textMarshalerType) &&
		!reflect.PointerTo(elem).Implements(textMarshalerType) {
		return func(e *encodeState, p unsafe.Pointer, rv reflect.Value) error {
			b := *(*[]byte)(p)
			if b == nil {
				e.buf = append(e.buf, "null"...)
				return nil
			}
			e.buf = append(e.buf, '"')
			n := base64.StdEncoding.EncodedLen(len(b))
			for cap(e.buf)-len(e.buf) < n {
				e.buf = append(e.buf[:cap(e.buf)], 0)[:len(e.buf)]
			}
			out := e.buf[len(e.buf) : len(e.buf)+n]
			base64.StdEncoding.Encode(out, b)
			e.buf = e.buf[:len(e.buf)+n]
			e.buf = append(e.buf, '"')
			return nil
		}
	}
	// A slice of a leaf kind is written element by element without a call, for
	// the same reason a struct field of one is: the call is more than the work.
	// A slice pays it per element, so the shape that gains most is the one that
	// turns up most -- a []string of tags, a []int of ids.
	if leaf := encLeafOf(elem); leaf != leafNone {
		return compileLeafSliceEncoder(leaf, elem.Size())
	}
	return compileGeneralSliceEncoder(t)
}

// compileGeneralSliceEncoder writes a slice one element at a time through the
// element's own encoder. It is the arm every slice that is neither []byte nor
// a slice of a leaf kind takes, and it is also the arm a slice whose element
// type has a REGISTERED encoder takes, whatever that element's kind is.
func compileGeneralSliceEncoder(t reflect.Type) encodeFn {
	elem := t.Elem()
	inner := encoderFor(elem, true) // slice elements are addressable
	esize := elem.Size()
	return func(e *encodeState, p unsafe.Pointer, rv reflect.Value) error {
		h := (*sliceHeader)(p)
		if h.data == nil {
			e.buf = append(e.buf, "null"...)
			return nil
		}
		if e.ptrLevel++; e.ptrLevel > startDetectingCyclesAfter {
			// The same struct stdlib keys its slice tracking with: base
			// pointer and length, since a zero-length view of shared
			// backing is not the same walk.
			sp := struct {
				p unsafe.Pointer
				n int
			}{h.data, h.len}
			if err := e.enterCycle(sp, t); err != nil {
				e.ptrLevel--
				return err
			}
			defer delete(e.ptrSeen, sp)
		}
		defer func() { e.ptrLevel-- }()
		e.buf = append(e.buf, '[')
		for i := 0; i < h.len; i++ {
			if i > 0 {
				e.buf = append(e.buf, ',')
			}
			var erv reflect.Value
			if rv.IsValid() {
				erv = rv.Index(i)
			}
			if err := inner(e, unsafe.Add(h.data, uintptr(i)*esize), erv); err != nil {
				return err
			}
		}
		e.buf = append(e.buf, ']')
		return nil
	}
}

// compileLeafSliceEncoder writes a slice whose elements the loop can write
// itself. The kind is decided once, outside the loop, so the switch costs one
// well-predicted branch per element rather than an indirect call.
func compileLeafSliceEncoder(leaf encLeaf, esize uintptr) encodeFn {
	return func(e *encodeState, p unsafe.Pointer, _ reflect.Value) error {
		h := (*sliceHeader)(p)
		if h.data == nil {
			e.buf = append(e.buf, "null"...)
			return nil
		}
		e.buf = append(e.buf, '[')
		for i := 0; i < h.len; i++ {
			if i > 0 {
				e.buf = append(e.buf, ',')
			}
			ep := unsafe.Add(h.data, uintptr(i)*esize)
			switch leaf {
			case leafString:
				e.writeString(*(*string)(ep))
			case leafInt:
				e.buf = appendInt(e.buf, *(*int64)(ep))
			case leafUint:
				e.buf = appendUint(e.buf, *(*uint64)(ep))
			case leafBool:
				if *(*bool)(ep) {
					e.buf = append(e.buf, "true"...)
				} else {
					e.buf = append(e.buf, "false"...)
				}
			case leafFloat64:
				v := *(*float64)(ep)
				if math.IsInf(v, 0) || math.IsNaN(v) {
					return unsupportedNonfinite(v, 64)
				}
				e.buf = appendFloat(e.buf, v, 64)
			}
		}
		e.buf = append(e.buf, ']')
		return nil
	}
}

type sliceHeader struct {
	data unsafe.Pointer
	len  int
	cap  int
}

func compileArrayEncoder(t reflect.Type, addr bool) encodeFn {
	elem := t.Elem()
	inner := encoderFor(elem, addr) // array elements inherit the array
	esize := elem.Size()
	n := t.Len()
	return func(e *encodeState, p unsafe.Pointer, rv reflect.Value) error {
		e.buf = append(e.buf, '[')
		for i := 0; i < n; i++ {
			if i > 0 {
				e.buf = append(e.buf, ',')
			}
			var erv reflect.Value
			if rv.IsValid() {
				erv = rv.Index(i)
			}
			if err := inner(e, unsafe.Add(p, uintptr(i)*esize), erv); err != nil {
				return err
			}
		}
		e.buf = append(e.buf, ']')
		return nil
	}
}

// compileMapEncoder writes a map with its keys sorted, which is what
// encoding/json does and what makes its output reproducible.
// kv is a map key as it will be written and as it must be looked up.
// kv is one entry of a map being encoded through reflect. The sort is shared
// with the map[string]any path; see sortmap.go for why it is generic.
// kv is a key and the index of its value in the slice built for this map.
//
// An index, not the reflect.Value itself, for two reasons. The values live in
// one slice rather than one box each -- see compileMapEncoder -- so there is
// something to index. And it makes the sort's element eight bytes instead of
// twenty-four, so every swap in the radix partition moves a third as much.
type kv = pair[int]

func compileMapEncoder(t reflect.Type) encodeFn {
	// Three things decided once for the type, which were being decided once per
	// entry. All of them are properties of the map's key or value type, and a
	// map's key and value types do not vary between its entries.
	//
	//   - whether the key needs MarshalText. mapKeyString asked by calling
	//     k.Interface() and asserting, and k.Interface() boxes -- an allocation
	//     per key to learn something the type already answered.
	//   - whether the key is a plain string, so its text is k.String() and not a
	//     conversion.
	//   - which encoder writes the value. encoderForCached was called per entry
	//     on el.Type(), and el.Type() is t.Elem() every time unless the value
	//     type is an interface, where the dynamic type is the point.
	kt, et := t.Key(), t.Elem()
	// The slice type, once for the map type rather than once per encode.
	valsTyp := reflect.SliceOf(et)
	// THE STRING KIND WINS OVER MarshalText, WHICH IS BACKWARDS FROM EVERY
	// OTHER POSITION. encoding/json's resolveKeyName tests k.Kind() ==
	// reflect.String FIRST and only then asks for a TextMarshaler, so a named
	// string type with a MarshalText method is written as its own text when it
	// is a map KEY and through the method everywhere else. This tested the
	// method first and wrote {"TMV":1} where encoding/json writes {"s":1}
	// (docs/wrong.md entry 90 §8).
	keyIsString := kt.Kind() == reflect.String
	elemIsIface := et.Kind() == reflect.Interface
	// A KEY KIND NOTHING CAN WRITE IS REFUSED HERE, NOT AT THE FIRST ENTRY.
	// encoding/json's newMapEncoder returns unsupportedTypeEncoder for the
	// whole map type, so the error names the MAP -- "json: unsupported type:
	// map[T]int" -- and an EMPTY map of that type is refused too. This asked
	// mapKeyString per entry instead and returned UnsupportedTypeError against
	// the KEY type, so the same refusal named a different type, and a map with
	// no entries wrote {} where encoding/json refuses. Thirty-four cells of the
	// differential matrix say so, and none of them could say it until the
	// harness compared the two refusals rather than counting them as agreement
	// (docs/wrong.md entry 91 §4).
	if !keyIsString && !kt.Implements(textMarshalerType) &&
		!isIntKind(kt.Kind()) && !isUintKind(kt.Kind()) {
		return func(e *encodeState, p unsafe.Pointer, rv reflect.Value) error {
			return &json.UnsupportedTypeError{Type: t}
		}
	}

	return func(e *encodeState, p unsafe.Pointer, rv reflect.Value) error {
		if !rv.IsValid() {
			rv = reflect.NewAt(t, p).Elem()
		}
		if rv.IsNil() {
			e.buf = append(e.buf, "null"...)
			return nil
		}
		if e.ptrLevel++; e.ptrLevel > startDetectingCyclesAfter {
			mp := rv.UnsafePointer()
			if err := e.enterCycle(mp, t); err != nil {
				e.ptrLevel--
				return err
			}
			defer delete(e.ptrSeen, mp)
		}
		defer func() { e.ptrLevel-- }()
		// MapRange rather than MapKeys: MapKeys builds a slice of every key
		// before anything is written, and the keys are wanted one at a time.
		// Every value in one slice, not one box each.
		//
		// MapIter.Value allocates a fresh Value per entry, and then ptrOf
		// allocates a SECOND time and copies: a Value from MapIter.Value is not
		// addressable, because reflect's copyVal does not set flagAddr, so
		// ptrOf falls to its reflect.New-and-Set path. Two allocations and a
		// copy for every value in the map.
		//
		// A slice of the element type costs one allocation for all of them, and
		// its elements ARE addressable, so ptrOf takes the UnsafeAddr fast path
		// and copies nothing. rv.Len() gives the count before the walk starts,
		// so it is sized once and never grown.
		n := rv.Len()
		// Reused from the pooled state when it is free and big enough. See the
		// fields on encodeState for why, and for why nesting needs the flag.
		var vals reflect.Value
		reusing := false
		if !e.mapValsBusy && e.mapValsTyp == valsTyp && e.mapVals.Len() >= n {
			vals, reusing, e.mapValsBusy = e.mapVals, true, true
		} else {
			sz := n
			if sz < 8 {
				sz = 8
			}
			vals = reflect.MakeSlice(valsTyp, sz, sz)
			if !e.mapValsBusy {
				e.mapValsTyp, e.mapVals, e.mapValsBusy = valsTyp, vals, true
				reusing = true
			}
		}

		mark := len(e.kvbuf)
		it := rv.MapRange()
		// One Value for the key, filled in place. MapIter.Key allocates a fresh
		// one per entry; SetIterKey writes into this one and does not, which is
		// what reflect documents it for. The string is taken out immediately, so
		// nothing needs the Value to survive the next iteration.
		if e.mapKeyTyp != kt {
			e.mapKeyTyp, e.mapKeyV = kt, reflect.New(kt).Elem()
		}
		keyV := e.mapKeyV
		for it.Next() {
			keyV.SetIterKey(it)
			var s string
			if keyIsString {
				s = keyV.String()
			} else {
				var err error
				if s, err = mapKeyString(keyV); err != nil {
					e.kvbuf = e.kvbuf[:mark]
					// stdlib's mapEncoder wraps a key's MarshalText failure
					// with the MAP's type, quoted, and does not return the
					// method's error bare. This returned it bare, so the same
					// failure read differently depending on whether the value
					// was a map key (docs/wrong.md entry 91 §5).
					return fmt.Errorf("json: encoding error for type %q: %q",
						t.String(), err.Error())
				}
			}
			// The value, not the key. Keeping the key meant fetching the value
			// again with MapIndex after the sort -- a second hash of every key,
			// for something the range already had in hand. It is not a trade
			// against an allocation either: MapIndex boxes its result exactly
			// as MapIter.Value does, so this is the same allocation count with
			// one less hash. reflect's own SetIterValue documents the boxing.
			//
			// Retaining it across Next is safe: MapIter.Value goes through
			// copyVal, which copies an indirect value into fresh memory and
			// takes the pointer for a pointer-shaped one.
			i := len(e.kvbuf) - mark
			if i >= n {
				// A map that grew during the walk. Go does not define what
				// iteration returns then, but it must not write past the slice.
				break
			}
			vals.Index(i).SetIterValue(it)
			e.kvbuf = append(e.kvbuf, kv{k: s, v: i})
		}
		pairs := e.kvbuf[mark:]
		// Given back on the way out, whatever happens, so a nested map inside
		// this one gets the space after it. The values slice is released the
		// same way and for the same reason.
		defer func() {
			e.kvbuf = e.kvbuf[:mark]
			if reusing {
				e.mapValsBusy = false
			}
		}()
		if e.opts.SortMapKeys {
			// A three-way radix quicksort, not slices.SortFunc: no comparator
			// call and no re-walking the prefix that map keys in one object
			// share. See sortmap.go. It replaced sort.Slice before that, which
			// swapped through reflect and was 18% of marshalling a decoded
			// document on its own.
			sortPairs(pairs)
		}

		// The value encoder, once. Looked up here rather than before the range
		// so a map whose value type contains itself still compiles: this runs
		// after compileMapEncoder has returned and been cached.
		var valFn encodeFn
		if !elemIsIface {
			valFn = e.encoderForCached(et)
		}

		// The buffer in a local for the key, the separator and the colon, as
		// the struct loop does it for a field. Through e those three appends
		// are three reads of a slice header from the heap, three appends and
		// three writes back; the disassembly showed the header being reloaded
		// from 0(AX), 0x8(AX) and 0x10(AX) once per entry, and the frame at 440
		// bytes with the loop counter and the pair pointer round-tripping
		// through the stack.
		//
		// It goes home before the value encoder, which takes e and appends to
		// e.buf itself, and is picked up again after.
		// Tested once rather than per key. See the struct loop: Options is four
		// bools and Go's ABI passes it as four registers, so a per-key call
		// reloads four bytes from the stack to ask a question whose answer does
		// not change.
		//
		// The rare branch reads e.opts rather than a hoisted local, because a
		// local keeps the four bools live for the whole loop: the compiler set
		// them up in the loop head AND the body, four MOVZX each, on the path
		// that never runs.
		std := e.opts.EscapeHTML && e.opts.ValidateStrings
		b := append(e.buf, '{')
		for i, pr := range pairs {
			if i > 0 {
				b = append(b, ',')
			}
			if std {
				b = appendQuoted(b, pr.k)
			} else {
				b = appendQuotedOpts(b, pr.k, e.opts)
			}
			b = append(b, ':')
			e.buf = b
			el := vals.Index(pr.v)
			fn := valFn
			if fn == nil {
				fn = e.encoderForCached(el.Type())
			}
			if err := fn(e, ptrOf(el), el); err != nil {
				return err
			}
			b = e.buf
		}
		e.buf = append(b, '}')
		return nil
	}
}

func mapKeyString(k reflect.Value) (string, error) {
	// The string kind ahead of the method, which is resolveKeyName's order.
	if k.Kind() == reflect.String {
		return k.String(), nil
	}
	if tm, ok := k.Interface().(encoding.TextMarshaler); ok {
		// A nil pointer key marshals as the empty name without the call --
		// stdlib's resolveKeyName rule; the method may have a value receiver
		// that cannot survive the dereference.
		if k.Kind() == reflect.Pointer && k.IsNil() {
			return "", nil
		}
		b, err := tm.MarshalText()
		return string(b), err
	}
	switch {
	case isIntKind(k.Kind()):
		return strconv.FormatInt(k.Int(), 10), nil
	case isUintKind(k.Kind()):
		return strconv.FormatUint(k.Uint(), 10), nil
	}
	return "", &json.UnsupportedTypeError{Type: k.Type()}
}

// encField is one struct field, prepared once.
// encLeaf names the field types the struct loop writes without a call. Only
// the ones whose in-memory shape is exactly the one the writer wants: int64 and
// uint64 but not the narrower widths, which would need a conversion and would
// then not be a load.
type encLeaf uint8

const (
	leafNone encLeaf = iota
	leafString
	leafInt
	leafUint
	leafBool
	leafFloat64
)

// encLeafOf reports how the struct loop can write a field of type t, or leafNone
// if it has to call the compiled encoder. A named type with its own MarshalJSON
// is never a leaf however it is shaped, which is why this asks encoderFor's
// question first.
func encLeafOf(t reflect.Type) encLeaf {
	// A registered encoder is the encoder for T, and a leaf field is written
	// by the loop itself -- f.fn, the only thing a registration can reach, is
	// never called for one. So a registered type is not a leaf however it is
	// shaped, for the same reason a MarshalJSON method makes one not a leaf.
	if _, ok := registeredEncoderFor(t); ok {
		return leafNone
	}
	if t.Implements(marshalerType) || reflect.PointerTo(t).Implements(marshalerType) ||
		t.Implements(textMarshalerType) || reflect.PointerTo(t).Implements(textMarshalerType) {
		return leafNone
	}
	switch t.Kind() {
	case reflect.String:
		if t == numberRType {
			return leafNone
		}
		return leafString
	case reflect.Int64, reflect.Int:
		if t.Size() == 8 {
			return leafInt
		}
	case reflect.Uint64, reflect.Uint, reflect.Uintptr:
		if t.Size() == 8 {
			return leafUint
		}
	case reflect.Bool:
		return leafBool
	case reflect.Float64:
		return leafFloat64
	}
	return leafNone
}

// fastField is the three things the simple path reads, in sixteen bytes.
//
// encField below is 128, because it carries everything the general path can
// need: a reflect.Type, an index path, an encodeFn, three option flags and an
// IsZero method. A twelve-field struct is 1,536 bytes and twenty-four cache
// lines, and the field loop walks all of it to read three things per field. The
// same struct in fastFields is 192 bytes and three lines.
//
// There is an entry for EVERY field, not only the simple ones. Building the
// table only when every field is simple sounds equivalent and is not: one
// nested struct anywhere in the type turns the whole thing off, and a nested
// struct is what a real payload is made of. Tried that way first, it was 1.4%
// fewer instructions and no change in cycles -- the path being measured was not
// the path being changed. A field the fast loop cannot write is marked leafNone
// and drops to the general code for that field alone.
type fastField struct {
	keyOff uint32
	keyLen uint32
	offset uint32
	leaf   encLeaf
	_      [3]byte
}

type encField struct {
	// key is the whole `"name":` prefix, escaped and quoted at compile time so
	// that writing a field is one append rather than a quote, an escape pass
	// and a colon.
	key []byte
	// keyComma is key with the separating comma already on the front, because
	// every field but the first needs both and appending them separately is two
	// bounds checks and two length updates to write six bytes.
	keyComma  []byte
	offset    uintptr
	fn        encodeFn
	typ       reflect.Type
	index     []int
	omitEmpty bool
	omitZero  bool
	// isZero is the type's own IsZero method, when it has one. omitzero asks
	// the type first and falls back to comparing against the zero value.
	isZero func(unsafe.Pointer) bool
	// leaf names the kinds the field loop writes itself. The compiled encoder
	// for a string or an int is three instructions behind an indirect call, and
	// the call is the larger half; a struct of scalars pays one per field.
	leaf   encLeaf
	quoted bool
	// keyPlain and keyPlainComma are the key with HTML escaping off, for an
	// Encoder that asked; the default pair above is baked with it on.
	keyPlain      []byte
	keyPlainComma []byte
	ptrPath       bool
	// simple marks a field the loop can write with no questions asked: a fixed
	// offset, a leaf kind, and none of omitempty, omitzero or ,string. Almost
	// every field of almost every struct is one, and testing the four flags
	// separately meant four branches per field in a loop that is 24% of an
	// encode.
	simple bool
}

// encodeGeneralField writes one field the loop above cannot write itself:
// behind an embedded pointer, carrying omitempty or omitzero, quoted, or of a
// kind that needs a compiled encoder. It returns rv because it may be the call
// that materialises it, and first because it may be the field that clears it.
//
// It is a separate function rather than the body of the loop it is called from,
// and that is the entire reason it exists. Inline, its locals -- a
// reflect.Value, an index walk, four option tests and a five-way switch -- take
// the registers, and the register allocator spills the things the SIMPLE path
// needs. From the disassembly of the version where it was inline:
//
//	MOVQ 0x68(SP), R10   ; i, from the stack
//	INCQ R10
//	MOVQ R10, 0x68(SP)   ; i, back to the stack
//	MOVB DL, 0x47(SP)    ; first, to the stack
//	MOVQ 0x68(SP), R11   ; i, from the stack again
//
// A 352-byte frame, with the loop counter and a bool round-tripping through
// memory once per field. Every struct paid for the general case whether or not
// it had a single field that needed it.
func encodeGeneralField(e *encodeState, f *encField, t reflect.Type, p unsafe.Pointer,
	rv reflect.Value, first, omitAll bool) (reflect.Value, bool, error) {
	var fp unsafe.Pointer
	var frv reflect.Value
	if f.ptrPath {
		// A field behind an embedded pointer has no fixed offset, so it is
		// reached through reflect.
		if !rv.IsValid() {
			rv = reflect.NewAt(t, p).Elem()
		}
		frv = rv
		for _, x := range f.index {
			if frv.Kind() == reflect.Pointer {
				if frv.IsNil() {
					return rv, first, nil
				}
				frv = frv.Elem()
			}
			frv = frv.Field(x)
		}
		fp = ptrOf(frv)
	} else {
		fp = unsafe.Add(p, f.offset)
	}
	if f.omitEmpty && isEmptyPtr(f.typ, fp) {
		return rv, first, nil
	}
	if (f.omitZero || omitAll) && isZeroPtr(f, fp) {
		return rv, first, nil
	}
	key, keyComma := f.key, f.keyComma
	if !e.opts.EscapeHTML {
		key, keyComma = f.keyPlain, f.keyPlainComma
	}
	if first {
		e.buf = append(e.buf, key...)
		first = false
	} else {
		e.buf = append(e.buf, keyComma...)
	}
	if f.quoted {
		return rv, first, e.writeQuotedValue(f, fp, frv)
	}
	// The leaf kinds are written here rather than through f.fn. What the
	// closure does for a string or an int is a load and an append; what the
	// call costs is more than that. Anything else goes through f.fn, which is
	// every kind that actually needs a compiled encoder.
	switch f.leaf {
	case leafString:
		e.writeString(*(*string)(fp))
	case leafInt:
		e.buf = appendInt(e.buf, *(*int64)(fp))
	case leafUint:
		e.buf = appendUint(e.buf, *(*uint64)(fp))
	case leafBool:
		if *(*bool)(fp) {
			e.buf = append(e.buf, "true"...)
		} else {
			e.buf = append(e.buf, "false"...)
		}
	case leafFloat64:
		v := *(*float64)(fp)
		if math.IsInf(v, 0) || math.IsNaN(v) {
			return rv, first, unsupportedNonfinite(v, 64)
		}
		e.buf = appendFloat(e.buf, v, 64)
	default:
		return rv, first, f.fn(e, fp, frv)
	}
	return rv, first, nil
}

func compileStructEncoder(t reflect.Type, addr bool) encodeFn {
	var fields []encField
	var dom []domField
	var walk func(reflect.Type, []int, uintptr, bool, int)
	walk = func(st reflect.Type, index []int, off uintptr, viaPtr bool, depth int) {
		if depth > 10 {
			return
		}
		for i := 0; i < st.NumField(); i++ {
			sf := st.Field(i)
			tag := sf.Tag.Get("json")
			if tag == "-" {
				continue
			}
			name, opts, _ := cutComma(tag)
			if !validTagName(name) {
				// A name stdlib would not honor -- a backslash, a quote --
				// falls back to the Go field name, exactly as its
				// isValidTag does.
				name = ""
			}
			// Tagged means the tag NAMED the field; a bare `json:",omitempty"`
			// does not outrank an untagged sibling, and `json:"X"` on a field
			// already called X still does.
			tagged := name != ""
			ft := sf.Type
			ptrHere := viaPtr || ft.Kind() == reflect.Pointer
			if sf.Anonymous && name == "" {
				base := ft
				if base.Kind() == reflect.Pointer {
					base = base.Elem()
				}
				if base.Kind() == reflect.Struct {
					walk(base, append(append([]int{}, index...), i), off+sf.Offset,
						ptrHere && ft.Kind() == reflect.Pointer, depth+1)
					continue
				}
			}
			if !sf.IsExported() {
				base := ft
				if base.Kind() == reflect.Pointer {
					base = base.Elem()
				}
				// A tagged anonymous unexported struct is a real, named
				// field -- stdlib emits it; only unexported non-struct
				// anonymity is dropped.
				if !(sf.Anonymous && base.Kind() == reflect.Struct) {
					continue
				}
			}
			if name == "" {
				name = sf.Name
			}
			var key []byte
			key = append(key, '{')
			key = appendQuoted(key[:0], name)
			key = append(key, ':')
			dom = append(dom, domField{name: name, depth: depth,
				tagged: tagged, ord: len(fields)})
			keyPlain := append([]byte(nil), '{')
			keyPlain = appendQuotedOpts(keyPlain[:0], name, Options{EscapeHTML: false})
			keyPlain = append(keyPlain, ':')
			fields = append(fields, encField{
				key:      key,
				keyPlain: keyPlain,
				offset:   off + sf.Offset,
				// A field is addressable when the struct is, and always when
				// it is reached through an embedded pointer.
				fn:        encoderFor(sf.Type, addr || viaPtr),
				typ:       sf.Type,
				index:     append(append([]int{}, index...), i),
				omitEmpty: containsOpt(opts, "omitempty"),
				omitZero:  containsOpt(opts, "omitzero"),
				leaf:      encLeafOf(sf.Type),
				isZero:    isZeroMethod(sf.Type),
				quoted:    containsOpt(opts, "string") && encQuoted(sf.Type, addr || viaPtr),
				ptrPath:   viaPtr,
			})
		}
	}
	walk(t, nil, 0, false, 0)
	// Embedded-field dominance: drop what stdlib's rules suppress; see
	// fielddominance.go. Survivors keep declaration order.
	if keep := dominantOrds(dom); len(keep) < len(fields) {
		out := fields[:0]
		for i, f := range fields {
			if keep[i] {
				out = append(out, f)
			}
		}
		fields = out
	}
	for i := range fields {
		f := &fields[i]
		f.simple = !f.ptrPath && !f.omitEmpty && !f.omitZero && !f.quoted && f.leaf != leafNone
		f.keyComma = append(append(make([]byte, 0, len(f.key)+1), ','), f.key...)
		f.keyPlainComma = append(append(make([]byte, 0, len(f.keyPlain)+1), ','), f.keyPlain...)
	}

	// The compact table the field loop actually walks. The keys go in one blob
	// rather than one slice header each: a []byte is 24 bytes on its own, more
	// than a whole entry, and every key of the struct is written on every
	// encode, so they belong contiguous.
	fast := make([]fastField, len(fields))
	var keyBlob []byte
	for i := range fields {
		f := &fields[i]
		leaf := f.leaf
		// Widened to uint64 before the comparison, not compared directly.
		//
		// fastField packs the offset and the key length into uint32s, and these
		// guards are what keep a struct too large for that out of the fast
		// path. Written against the untyped constant they do not COMPILE on a
		// 32-bit target: len() is an int, and 4294967295 overflows a 32-bit
		// int. The package -- and so every consumer of it -- could not be built
		// for GOARCH=386 at all.
		//
		// uint64 says what is meant on both word sizes: does this value fit in
		// the uint32 it is about to be stored in. On a 32-bit build the answer
		// is always no-it-fits, which is correct rather than merely convenient.
		if !f.simple || uint64(f.offset) > math.MaxUint32 ||
			uint64(len(f.keyComma)) > math.MaxUint32 {
			leaf = leafNone
		}
		fast[i] = fastField{
			keyOff: uint32(len(keyBlob)),
			keyLen: uint32(len(f.keyComma)),
			offset: uint32(f.offset),
			leaf:   leaf,
		}
		keyBlob = append(keyBlob, f.keyComma...)
	}

	general := func(e *encodeState, p unsafe.Pointer, rv reflect.Value) error {
		// The buffer lives in a local for the length of the field loop rather
		// than in e. Every `e.buf = append(e.buf, ...)` is a read of a slice
		// header from the heap, an append, and a write of it back; a local is a
		// register. On a struct of scalars that is three memory operations per
		// field spent on bookkeeping.
		//
		// This is the portable half of what sonic's JIT gets by keeping the
		// buffer's pointer, length and capacity in registers for the whole
		// encode (assembler_regabi_amd64.go:320). It goes back into e before
		// any call that takes e, because those append to e.buf themselves, and
		// at the end.
		b := append(e.buf, '{')
		first := true
		// Hoisted: with OmitZeroStructFields set, no field is simple any more,
		// because every one of them has to be asked whether it is zero first.
		// Read once rather than per field.
		omitAll := e.opts.OmitZeroStructFields
		opts := e.opts
		// The default option pair, tested once instead of per string.
		//
		// appendQuotedOpts takes Options by value and Go's ABI passes a
		// four-bool struct as four registers, so every string field reloaded
		// four bytes from the stack to set up the call -- visible as four MOVZX
		// before it in the disassembly. Both flags set is the Std path and is
		// what appendQuotedOpts does with them anyway: return appendQuoted.
		std := opts.EscapeHTML && opts.ValidateStrings
		// Two loops, and the split is what takes `first` out of the hot one.
		//
		// A simple field always writes, so once any field has been written the
		// flag is false for the rest of the struct. Testing it per field means
		// keeping it live across the appendQuotedOpts call in the body, and the
		// register allocator answers that by spilling it -- from the
		// disassembly of the single-loop version, per iteration:
		//
		//	MOVQ 0x78(SP), SI    ; i, from the stack
		//	INCQ SI
		//	MOVQ SI, 0x78(SP)    ; i, back to the stack
		//	MOVB DI, 0x54(SP)    ; first, to the stack
		//	MOVQ 0x78(SP), DX    ; i, from the stack again
		//
		// The first loop runs until something is written, which for a struct of
		// scalars is one iteration. The second has no flag to keep live and
		// writes the comma unconditionally, which is correct precisely because
		// it cannot start until the first field is behind it.
		// The packed blob is baked with HTML escaping on; the plain pair
		// lives per field for the encoder that turned it off.
		plainKeys := !opts.EscapeHTML
		i := 0
		for ; i < len(fast) && first; i++ {
			ff := &fast[i]
			if ff.leaf != leafNone && !omitAll {
				if plainKeys {
					b = append(b, fields[i].keyPlain...)
				} else {
					b = append(b, keyBlob[ff.keyOff+1:ff.keyOff+ff.keyLen]...)
				}
				first = false
				fp := unsafe.Add(p, uintptr(ff.offset))
				switch ff.leaf {
				case leafString:
					if std {
						b = appendQuoted(b, *(*string)(fp))
					} else {
						b = appendQuotedOpts(b, *(*string)(fp), opts)
					}
				case leafInt:
					b = appendInt(b, *(*int64)(fp))
				case leafUint:
					b = appendUint(b, *(*uint64)(fp))
				case leafBool:
					if *(*bool)(fp) {
						b = append(b, "true"...)
					} else {
						b = append(b, "false"...)
					}
				default: // leafFloat64
					v := *(*float64)(fp)
					if math.IsInf(v, 0) || math.IsNaN(v) {
						return unsupportedNonfinite(v, 64)
					}
					b = appendFloat(b, v, 64)
				}
				continue
			}
			e.buf = b
			var err error
			rv, first, err = encodeGeneralField(e, &fields[i], t, p, rv, first, omitAll)
			if err != nil {
				return err
			}
			b = e.buf
		}
		for ; i < len(fast); i++ {
			ff := &fast[i]
			if ff.leaf != leafNone && !omitAll {
				// Sixteen bytes read here, and fields[i] not touched at all.
				// One append for the separator and the key together: they were
				// two, and the comma is one byte.
				k := keyBlob[ff.keyOff : ff.keyOff+ff.keyLen]
				if plainKeys {
					k = fields[i].keyPlainComma
				}
				b = append(b, k...)
				fp := unsafe.Add(p, uintptr(ff.offset))
				switch ff.leaf {
				case leafString:
					if std {
						b = appendQuoted(b, *(*string)(fp))
					} else {
						b = appendQuotedOpts(b, *(*string)(fp), opts)
					}
				case leafInt:
					b = appendInt(b, *(*int64)(fp))
				case leafUint:
					b = appendUint(b, *(*uint64)(fp))
				case leafBool:
					if *(*bool)(fp) {
						b = append(b, "true"...)
					} else {
						b = append(b, "false"...)
					}
				default: // leafFloat64
					v := *(*float64)(fp)
					if math.IsInf(v, 0) || math.IsNaN(v) {
						return unsupportedNonfinite(v, 64)
					}
					b = appendFloat(b, v, 64)
				}
				continue
			}
			e.buf = b
			var err error
			rv, first, err = encodeGeneralField(e, &fields[i], t, p, rv, first, omitAll)
			if err != nil {
				return err
			}
			b = e.buf
		}
		b = append(b, '}')
		e.buf = b
		return nil
	}

	// The specialized closure, for a struct whose every field is simple --
	// which fUser-shaped leaf structs are, and they are the innermost hot
	// encoders. Its whole point is what it does NOT contain: no general arm,
	// no `first` flag, no per-field omitAll test, and no reference to fields,
	// rv or t, so none of that competes for registers in the loop. The library
	// carries both bodies and the choice is made once per type, here.
	//
	// OmitZeroStructFields makes every field non-simple at encode time, so
	// that one option delegates to the general closure -- tested once at
	// entry, not per field.
	for i := range fast {
		if fast[i].leaf == leafNone {
			return general
		}
	}
	if len(fast) == 0 {
		return general
	}
	return func(e *encodeState, p unsafe.Pointer, rv reflect.Value) error {
		// The packed keys are baked with HTML escaping on; an encoder that
		// turned it off takes the general loop, which selects the plain pair.
		if e.opts.OmitZeroStructFields || !e.opts.EscapeHTML {
			return general(e, p, rv)
		}
		opts := e.opts
		std := opts.EscapeHTML && opts.ValidateStrings
		b := append(e.buf, '{')
		// Field zero peeled: its key has no comma, and peeling it is what
		// removes the only branch the loop would otherwise need.
		ff := &fast[0]
		b = append(b, keyBlob[ff.keyOff+1:ff.keyOff+ff.keyLen]...)
		fp := unsafe.Add(p, uintptr(ff.offset))
		switch ff.leaf {
		case leafString:
			if std {
				b = appendQuoted(b, *(*string)(fp))
			} else {
				b = appendQuotedOpts(b, *(*string)(fp), opts)
			}
		case leafInt:
			b = appendInt(b, *(*int64)(fp))
		case leafUint:
			b = appendUint(b, *(*uint64)(fp))
		case leafBool:
			if *(*bool)(fp) {
				b = append(b, "true"...)
			} else {
				b = append(b, "false"...)
			}
		default: // leafFloat64
			v := *(*float64)(fp)
			if math.IsInf(v, 0) || math.IsNaN(v) {
				return unsupportedNonfinite(v, 64)
			}
			b = appendFloat(b, v, 64)
		}
		for i := 1; i < len(fast); i++ {
			ff := &fast[i]
			b = append(b, keyBlob[ff.keyOff:ff.keyOff+ff.keyLen]...)
			fp := unsafe.Add(p, uintptr(ff.offset))
			switch ff.leaf {
			case leafString:
				if std {
					b = appendQuoted(b, *(*string)(fp))
				} else {
					b = appendQuotedOpts(b, *(*string)(fp), opts)
				}
			case leafInt:
				b = appendInt(b, *(*int64)(fp))
			case leafUint:
				b = appendUint(b, *(*uint64)(fp))
			case leafBool:
				if *(*bool)(fp) {
					b = append(b, "true"...)
				} else {
					b = append(b, "false"...)
				}
			default: // leafFloat64
				v := *(*float64)(fp)
				if math.IsInf(v, 0) || math.IsNaN(v) {
					return unsupportedNonfinite(v, 64)
				}
				b = appendFloat(b, v, 64)
			}
		}
		e.buf = append(b, '}')
		return nil
	}
}

// encQuoted decides `,string` on the ENCODE side, which is not what quotable
// decides. quotable is the decoder's rule and asks about Unmarshaler; three
// things separate the two, and all three were wrong on the page
// (docs/wrong.md entry 90 §8):
//
//   - A TYPE THAT DECIDES ITS OWN REPRESENTATION IGNORES `,string`.
//     encoding/json routes such a field to marshalerEncoder or
//     textMarshalerEncoder and NEITHER reads opts.quoted, so a MarshalJSON
//     returning {"o":1} is written as an object. This wrapped it in a string.
//   - ONE POINTER IS FOLLOWED, AND ONLY AN UNNAMED ONE. typeFields does
//     `if ft.Name() == "" && ft.Kind() == reflect.Pointer { ft = ft.Elem() }`
//     -- once, not in a loop -- so `**int` and a named `type P *int` are not
//     quoted at all. quotable strips every level and would quote both.
//   - THE MARSHALER TEST FOLLOWS THE ADDRESSABILITY OF THE FIELD, the same
//     way compileEncoder's does: a method on the pointer receiver is only
//     reachable where Go can take the address.
func encQuoted(t reflect.Type, addr bool) bool {
	if t.Implements(marshalerType) || t.Implements(textMarshalerType) ||
		(addr && (reflect.PointerTo(t).Implements(marshalerType) ||
			reflect.PointerTo(t).Implements(textMarshalerType))) {
		return false
	}
	if t.Name() == "" && t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	switch t.Kind() {
	case reflect.Bool, reflect.String,
		reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32,
		reflect.Uint64, reflect.Uintptr,
		reflect.Float32, reflect.Float64:
		return true
	}
	return false
}

// writeQuotedValue implements the `,string` tag option: the value's ordinary
// encoding, wrapped in a JSON string.
func (e *encodeState) writeQuotedValue(f *encField, p unsafe.Pointer, rv reflect.Value) error {
	mark := len(e.buf)
	if err := f.fn(e, p, rv); err != nil {
		return err
	}
	// A NIL POINTER IS NOT QUOTED. encoding/json reaches the quoting encoder
	// THROUGH the pointer encoder, which writes null and returns before the
	// encoder that reads opts.quoted ever runs -- so `*int(nil)` with `,string`
	// is `null`, not `"null"`, and this wrapper sits outside that structure.
	// Nothing else writes a bare null under a quoted field: a quoted string
	// holding the text "null" comes back through here as `"null"` WITH its
	// quotes, six bytes, and is quoted again.
	if len(e.buf)-mark == len("null") && string(e.buf[mark:]) == "null" {
		return nil
	}
	inner := append([]byte(nil), e.buf[mark:]...)
	e.buf = e.buf[:mark]
	e.writeString(string(inner))
	return nil
}

func isEmptyPtr(t reflect.Type, p unsafe.Pointer) bool {
	switch t.Kind() {
	case reflect.Bool:
		return !*(*bool)(p)
	case reflect.String:
		return len(*(*string)(p)) == 0
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return reflect.NewAt(t, p).Elem().Int() == 0
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return reflect.NewAt(t, p).Elem().Uint() == 0
	case reflect.Float32, reflect.Float64:
		return reflect.NewAt(t, p).Elem().Float() == 0
	case reflect.Pointer, reflect.Interface:
		return *(*unsafe.Pointer)(p) == nil
	case reflect.Slice:
		return (*sliceHeader)(p).len == 0
	case reflect.Map:
		return reflect.NewAt(t, p).Elem().Len() == 0
	case reflect.Array:
		return t.Len() == 0
	}
	return false
}

func cutComma(s string) (before, after string, found bool) {
	for i := 0; i < len(s); i++ {
		if s[i] == ',' {
			return s[:i], s[i+1:], true
		}
	}
	return s, "", false
}

// isZeroPtr reports whether the field at fp is the zero value for its type.
//
// omitzero is not omitempty with a different name. omitempty drops what looks
// empty -- a length of nothing, a false, a zero -- and omitzero drops only what
// *is* the zero value, so an empty but non-nil slice survives omitzero and does
// not survive omitempty. A type may also decide for itself by having IsZero,
// which is how time.Time gets to say that the zero instant is zero when its
// struct fields say nothing of the kind.
func isZeroPtr(f *encField, fp unsafe.Pointer) bool {
	if f.isZero != nil {
		return f.isZero(fp)
	}
	return reflect.NewAt(f.typ, fp).Elem().IsZero()
}

// isZeroMethod returns a call into t's IsZero, if it has one with the right
// shape. Resolved once at compile time rather than per value.
func isZeroMethod(t reflect.Type) func(unsafe.Pointer) bool {
	if t.Kind() == reflect.Interface {
		// An interface type's MethodByName returns a receiver-less method
		// type, which the arity check below would reject. The dynamic value
		// decides: nil interfaces are zero without a call, stdlib's guard.
		if !t.Implements(isZeroerType) {
			return nil
		}
		return func(p unsafe.Pointer) bool {
			v := reflect.NewAt(t, p).Elem()
			// Nil interface, or interface holding a nil pointer: zero
			// without the call, which could not survive a value-receiver
			// dereference. Both guards are stdlib's.
			if v.IsNil() || (v.Elem().Kind() == reflect.Pointer && v.Elem().IsNil()) {
				return true
			}
			return v.Interface().(interface{ IsZero() bool }).IsZero()
		}
	}
	m, ok := t.MethodByName("IsZero")
	if !ok {
		if pt := reflect.PointerTo(t); pt.Implements(isZeroerType) {
			return func(p unsafe.Pointer) bool {
				return reflect.NewAt(t, p).Interface().(interface{ IsZero() bool }).IsZero()
			}
		}
		return nil
	}
	if m.Type.NumIn() != 1 || m.Type.NumOut() != 1 || m.Type.Out(0).Kind() != reflect.Bool {
		return nil
	}
	if t.Kind() == reflect.Pointer || t.Kind() == reflect.Interface {
		return func(p unsafe.Pointer) bool {
			v := reflect.NewAt(t, p).Elem()
			// A nil pointer or interface is the zero value, and calling
			// IsZero through it would panic on a value receiver -- stdlib
			// short-circuits with v.IsNil() the same way.
			if v.IsNil() {
				return true
			}
			return v.Interface().(interface{ IsZero() bool }).IsZero()
		}
	}
	return func(p unsafe.Pointer) bool {
		return reflect.NewAt(t, p).Elem().Interface().(interface{ IsZero() bool }).IsZero()
	}
}

var isZeroerType = reflect.TypeOf((*interface{ IsZero() bool })(nil)).Elem()

func containsOpt(opts, want string) bool {
	for len(opts) > 0 {
		var one string
		one, opts, _ = cutComma(opts)
		if one == want {
			return true
		}
	}
	return false
}
