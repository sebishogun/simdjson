package simdjson

// Does a registered encoder actually reach the floor through the public API?
//
// The floor benchmark measures straight-line code called directly. That says
// what is available; it does not say that the registration seam delivers it,
// because Marshal has its own path in front of it -- the pooled state, the
// top-level dispatch, the interface unwrap. If the seam eats the difference
// there is no point generating anything.
//
// The encoders below are what a generator would emit for the floor test's
// types: the same field order, offsets and key bytes as constants, and this
// package's own primitives for the values.

import (
	"bytes"
	stdjson "encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
	"unsafe"
)

func genUser(dst []byte, p unsafe.Pointer, o Options) []byte {
	u := (*fUser)(p)
	dst = append(dst, `{"id":`...)
	dst = AppendInt(dst, u.ID)
	dst = append(dst, `,"id_str":`...)
	dst = AppendString(dst, u.IDStr, o)
	dst = append(dst, `,"name":`...)
	dst = AppendString(dst, u.Name, o)
	dst = append(dst, `,"screen_name":`...)
	dst = AppendString(dst, u.ScreenName, o)
	dst = append(dst, `,"location":`...)
	dst = AppendString(dst, u.Location, o)
	dst = append(dst, `,"description":`...)
	dst = AppendString(dst, u.Description, o)
	dst = append(dst, `,"followers_count":`...)
	dst = AppendInt(dst, int64(u.FollowersCount))
	dst = append(dst, `,"friends_count":`...)
	dst = AppendInt(dst, int64(u.FriendsCount))
	dst = append(dst, `,"verified":`...)
	dst = AppendBool(dst, u.Verified)
	dst = append(dst, `,"statuses_count":`...)
	dst = AppendInt(dst, int64(u.StatusesCount))
	dst = append(dst, `,"lang":`...)
	dst = AppendString(dst, u.Lang, o)
	dst = append(dst, `,"profile_image_url":`...)
	dst = AppendString(dst, u.ProfileImageURL, o)
	return append(dst, '}')
}

func genStatus(dst []byte, p unsafe.Pointer, o Options) []byte {
	s := (*fStatus)(p)
	dst = append(dst, `{"created_at":`...)
	dst = AppendString(dst, s.CreatedAt, o)
	dst = append(dst, `,"id":`...)
	dst = AppendInt(dst, s.ID)
	dst = append(dst, `,"id_str":`...)
	dst = AppendString(dst, s.IDStr, o)
	dst = append(dst, `,"text":`...)
	dst = AppendString(dst, s.Text, o)
	dst = append(dst, `,"source":`...)
	dst = AppendString(dst, s.Source, o)
	dst = append(dst, `,"truncated":`...)
	dst = AppendBool(dst, s.Truncated)
	dst = append(dst, `,"user":`...)
	dst = genUser(dst, unsafe.Pointer(&s.User), o)
	dst = append(dst, `,"retweet_count":`...)
	dst = AppendInt(dst, int64(s.RetweetCt))
	dst = append(dst, `,"favorite_count":`...)
	dst = AppendInt(dst, int64(s.FavoriteC))
	dst = append(dst, `,"favorited":`...)
	dst = AppendBool(dst, s.Favorited)
	dst = append(dst, `,"retweeted":`...)
	dst = AppendBool(dst, s.Retweeted)
	dst = append(dst, `,"lang":`...)
	dst = AppendString(dst, s.Lang, o)
	return append(dst, '}')
}

func genSearch(dst []byte, p unsafe.Pointer, o Options) []byte {
	v := (*fSearch)(p)
	dst = append(dst, `{"statuses":[`...)
	for i := range v.Statuses {
		if i > 0 {
			dst = append(dst, ',')
		}
		dst = genStatus(dst, unsafe.Pointer(&v.Statuses[i]), o)
	}
	return append(dst, `]}`...)
}

// registered is a separate type from fSearch, so registering an encoder for it
// cannot disturb the floor benchmark's measurement of the compiled path.
type registered fSearch

func genRegistered(dst []byte, p unsafe.Pointer, o Options) []byte {
	return genSearch(dst, p, o)
}

func init() { RegisterEncoder[registered](genRegistered) }

// The whole point: identical bytes. A registered encoder that is faster and
// wrong is worth nothing, and nothing at run time checks it.
func TestRegisteredEncoderMatchesMarshal(t *testing.T) {
	v := loadFSearch(t)
	r := registered(v)
	got, err := Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	want, err := Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		for i := range got {
			if i >= len(want) || got[i] != want[i] {
				lo := max(0, i-60)
				t.Fatalf("differs at %d:\n  gen %q\n ours %q", i,
					got[lo:min(i+60, len(got))], want[lo:min(i+60, len(want))])
			}
		}
		t.Fatalf("lengths differ: gen %d, ours %d", len(got), len(want))
	}
	std, err := stdjson.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, std) {
		t.Fatal("registered encoder disagrees with encoding/json")
	}
}

func BenchmarkRegistered(b *testing.B) {
	v := loadFSearch(b)
	r := registered(v)
	buf := make([]byte, 0, 1<<20)
	b.Run("compiled", func(b *testing.B) {
		for b.Loop() {
			var err error
			buf, err = MarshalTo(buf[:0], v)
			if err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("registered", func(b *testing.B) {
		for b.Loop() {
			var err error
			buf, err = MarshalTo(buf[:0], r)
			if err != nil {
				b.Fatal(err)
			}
		}
	})
}

// A REGISTERED ENCODER THAT IS NEVER CALLED PASSES TestRegisteredEncoderMatches
// Marshal, BECAUSE THE COMPILED ENCODER WRITES THE SAME BYTES.
//
// That test asserts `Marshal(registered(v))` equals `Marshal(v)` equals
// `encoding/json.Marshal(v)`. Identical bytes is the property a registered
// encoder owes, and it is exactly the property that cannot see the seam being
// dead: `genRegistered` is written to produce what the compiled path produces,
// so dropping the registration on the floor changes nothing it compares.
//
// It was dropped on the floor. `RegisterEncoder` stored under the bare
// `reflect.Type` while `encoderFor` looked up `encKey{type, addressable}` --
// two different keys since the round that made addressability part of the
// compile key -- and every generated encoder in the repository stopped being
// called, silently. Measured off the committed snapshots:
//
//	BenchmarkSMLMarshal/large/ours    1,263 -> 2,338 ns   registered
//	BenchmarkSMLMarshal/small/ours       91 -> 113.3 ns   registered
//	BenchmarkSMLMarshal/medium/ours   168.4 -> 175.4 ns   NOT registered
//
// bench/sml_gen.go registers SmallPayload and LargePayload and not
// MediumPayload, and the three rows separate exactly on that line.
//
// So the oracle here is a sentinel the compiled encoder CANNOT produce: the
// registered encoder writes a JSON string where the type's own encoding is an
// object. Every position RegisterEncoder's documentation names is checked --
// the top level, a struct field, a slice element, a map value -- plus the two
// the addressability key actually distinguishes, a pointer's target
// (addressable) and a value inside an interface (not).
type reachProbe struct{ A int }

const reachSentinel = `"registered-encoder-reached"`

func genReachProbe(dst []byte, p unsafe.Pointer, o Options) []byte {
	return append(dst, reachSentinel...)
}

func init() { RegisterEncoder[reachProbe](genReachProbe) }

func TestARegisteredEncoderIsTheOneThatRuns(t *testing.T) {
	for _, c := range []struct {
		where string
		v     any
		want  string
	}{
		{"the top level", reachProbe{7}, reachSentinel},
		{"a struct field", struct{ F reachProbe }{reachProbe{7}}, `{"F":` + reachSentinel + `}`},
		{"a slice element", []reachProbe{{7}}, `[` + reachSentinel + `]`},
		{"an array element", [1]reachProbe{{7}}, `[` + reachSentinel + `]`},
		{"a map value", map[string]reachProbe{"k": {7}}, `{"k":` + reachSentinel + `}`},
		{"a pointer target", &reachProbe{7}, reachSentinel},
		{"inside an interface", struct{ F any }{reachProbe{7}}, `{"F":` + reachSentinel + `}`},
	} {
		got, err := Marshal(c.v)
		if err != nil {
			t.Errorf("%s: %v", c.where, err)
			continue
		}
		if string(got) != c.want {
			t.Errorf("a registered encoder is not reached at %s: Marshal wrote "+
				"%s, and the registration says it must write %s. The compiled "+
				"encoder ran instead — which is not a wrong byte anywhere, only "+
				"every generated encoder in the tree quietly costing what "+
				"generating it was meant to save", c.where, got, c.want)
		}
	}

	// MarshalTo is the other public entry and shares encodeState.
	buf, err := MarshalTo(nil, reachProbe{7})
	if err != nil {
		t.Fatal(err)
	}
	if string(buf) != reachSentinel {
		t.Errorf("MarshalTo does not reach the registered encoder: %s", buf)
	}
}

// EVERY KIND, AT EVERY POSITION — BECAUSE THE PROBE ABOVE USED THE ONE KIND
// THAT CANNOT FAIL.
//
// reachProbe is a struct, and a struct is the one shape that reaches the
// encoder cache from all seven positions. Three of the seven never consult it
// for a LEAF kind:
//
//   - a struct field: encLeafOf marks a string/int/int64/uint/uint64/uintptr/
//     bool/float64 field a leaf and the field loop writes it itself, so f.fn
//     — the only thing a registration can reach — is never called;
//   - a slice element: compileSliceEncoder hands a slice of a leaf kind to
//     compileLeafSliceEncoder, which never calls encoderFor at all;
//   - inside an interface: the compiled interface encoder writes every scalar
//     straight off the reflect.Value, because reaching the compiled encoder
//     means ptrOf and an allocation per value.
//
// So `type leafID int64` registered to write a sentinel was reached at four of
// the seven positions and silently ignored at three, for the whole period
// reachProbe reported all seven green. A gate whose subject has KINDS has to
// enumerate the kinds.
//
// The matrix below is one named type per reflect.Kind that can be marshalled,
// times the seven positions. Two cells are unreachable BY CONSTRUCTION rather
// than untested: an interface type's own registered encoder cannot be selected
// at the top level or inside another interface, because assigning to `any`
// keeps the DYNAMIC type and the registration is on the static one. They are
// skipped by name, not by omission.
const kindSentinel = `"kind-registered"`

func genKindProbe(dst []byte, _ unsafe.Pointer, _ Options) []byte {
	return append(dst, kindSentinel...)
}

type (
	rkBool       bool
	rkInt        int
	rkInt8       int8
	rkInt16      int16
	rkInt32      int32
	rkInt64      int64
	rkUint       uint
	rkUint8      uint8
	rkUint16     uint16
	rkUint32     uint32
	rkUint64     uint64
	rkUintptr    uintptr
	rkFloat32    float32
	rkFloat64    float64
	rkComplex64  complex64
	rkComplex128 complex128
	rkArray      [2]int
	rkChan       chan int
	rkFunc       func()
	rkIface      interface{ kindProbeMarker() }
	rkMap        map[string]int
	rkPtr        *int
	rkSlice      []int
	rkString     string
	rkStruct     struct{ A int }
	rkUnsafe     unsafe.Pointer
)

func init() {
	RegisterEncoder[rkBool](genKindProbe)
	RegisterEncoder[rkInt](genKindProbe)
	RegisterEncoder[rkInt8](genKindProbe)
	RegisterEncoder[rkInt16](genKindProbe)
	RegisterEncoder[rkInt32](genKindProbe)
	RegisterEncoder[rkInt64](genKindProbe)
	RegisterEncoder[rkUint](genKindProbe)
	RegisterEncoder[rkUint8](genKindProbe)
	RegisterEncoder[rkUint16](genKindProbe)
	RegisterEncoder[rkUint32](genKindProbe)
	RegisterEncoder[rkUint64](genKindProbe)
	RegisterEncoder[rkUintptr](genKindProbe)
	RegisterEncoder[rkFloat32](genKindProbe)
	RegisterEncoder[rkFloat64](genKindProbe)
	RegisterEncoder[rkComplex64](genKindProbe)
	RegisterEncoder[rkComplex128](genKindProbe)
	RegisterEncoder[rkArray](genKindProbe)
	RegisterEncoder[rkChan](genKindProbe)
	RegisterEncoder[rkFunc](genKindProbe)
	RegisterEncoder[rkIface](genKindProbe)
	RegisterEncoder[rkMap](genKindProbe)
	RegisterEncoder[rkPtr](genKindProbe)
	RegisterEncoder[rkSlice](genKindProbe)
	RegisterEncoder[rkString](genKindProbe)
	RegisterEncoder[rkStruct](genKindProbe)
	RegisterEncoder[rkUnsafe](genKindProbe)
}

// kindPositions marshals one registered type at each of the seven positions
// RegisterEncoder's contract covers, and reports every one that did not run
// the registered encoder.
func kindPositions[T any](t *testing.T, kind string, v T, unreachable ...string) {
	t.Helper()
	skip := func(where string) bool {
		for _, u := range unreachable {
			if u == where {
				return true
			}
		}
		return false
	}
	for _, c := range []struct {
		where string
		v     any
		want  string
	}{
		{"the top level", v, kindSentinel},
		{"a struct field", struct{ F T }{v}, `{"F":` + kindSentinel + `}`},
		{"a slice element", []T{v}, `[` + kindSentinel + `]`},
		{"an array element", [1]T{v}, `[` + kindSentinel + `]`},
		{"a map value", map[string]T{"k": v}, `{"k":` + kindSentinel + `}`},
		{"a pointer target", &v, kindSentinel},
		{"inside an interface", struct{ F any }{v}, `{"F":` + kindSentinel + `}`},
	} {
		if skip(c.where) {
			continue
		}
		got, err := Marshal(c.v)
		if err != nil {
			t.Errorf("kind %s at %s: %v", kind, c.where, err)
			continue
		}
		if string(got) != c.want {
			t.Errorf("kind %s is not reached at %s: Marshal wrote %s, and the "+
				"registration says it must write %s. The compiled encoder ran "+
				"instead — no wrong byte anywhere, only a generated encoder "+
				"quietly costing what generating it was meant to save",
				kind, c.where, got, c.want)
		}
	}
}

func TestEveryMarshallableKindReachesItsRegisteredEncoder(t *testing.T) {
	kindPositions(t, "bool", rkBool(true))
	kindPositions(t, "int", rkInt(7))
	kindPositions(t, "int8", rkInt8(7))
	kindPositions(t, "int16", rkInt16(7))
	kindPositions(t, "int32", rkInt32(7))
	kindPositions(t, "int64", rkInt64(7))
	kindPositions(t, "uint", rkUint(7))
	kindPositions(t, "uint8", rkUint8(7))
	kindPositions(t, "uint16", rkUint16(7))
	kindPositions(t, "uint32", rkUint32(7))
	kindPositions(t, "uint64", rkUint64(7))
	kindPositions(t, "uintptr", rkUintptr(7))
	kindPositions(t, "float32", rkFloat32(1.5))
	kindPositions(t, "float64", rkFloat64(1.5))
	kindPositions(t, "complex64", rkComplex64(1+2i))
	kindPositions(t, "complex128", rkComplex128(1+2i))
	kindPositions(t, "array", rkArray{1, 2})
	kindPositions(t, "chan", rkChan(nil))
	kindPositions(t, "func", rkFunc(nil))
	// An interface type's registration is on the STATIC type, and `any` keeps
	// the dynamic one: no value handed to Marshal, and no value inside another
	// interface, can carry rkIface as its type. Both cells are unreachable, not
	// unchecked.
	kindPositions(t, "interface", rkIface(nil), "the top level", "inside an interface")
	kindPositions(t, "map", rkMap{"a": 1})
	kindPositions(t, "pointer", rkPtr(nil))
	kindPositions(t, "slice", rkSlice{1, 2})
	kindPositions(t, "string", rkString("s"))
	kindPositions(t, "struct", rkStruct{7})
	kindPositions(t, "unsafepointer", rkUnsafe(nil))
}

// ONE TYPE MUST NOT HAVE TWO SERIALISATIONS IN ONE PROGRAM.
//
// `RegisterEncoder` used to say "registering after a type has been encoded once
// has no effect", and once entry 88 put the registration into the encoder cache
// under both keys that sentence became false in a particular way: the three
// positions that re-read the cache picked the registration up (top level, map
// value, inside an interface) and the three that had frozen a func value into a
// compiled encoder could not (a struct field's encField.fn, compileSliceEncoder's
// inner, compilePointerEncoder's inner). Same type, same program, two answers,
// with nothing saying which one a reader would get.
//
// The registry is now INPUT to compilation and is read nowhere else, so a
// registration that arrives after the first compile can reach nothing. That is
// not something to leave silent — a registration that goes nowhere is the whole
// subject of entry 88 — so it panics.
type lateProbe int64

func TestRegisteringAfterTheFirstEncodePanicsRatherThanHalfWorking(t *testing.T) {
	// Not left to test order: compile something here, so the state under test
	// is established by this test and not by whatever ran before it.
	if _, err := Marshal(struct{ Z int }{1}); err != nil {
		t.Fatal(err)
	}
	if !anyEncoderCompiled.Load() {
		t.Fatal("an encoder was compiled and anyEncoderCompiled is false, so " +
			"RegisterEncoder has nothing to refuse a late registration with")
	}
	defer func() {
		r := recover()
		if r == nil {
			t.Errorf("RegisterEncoder after the first encode did not panic. It " +
				"cannot reach the encoders already compiled, so the type is " +
				"about to have two serialisations in one program: the compiled " +
				"one everywhere an encoder was already built, and the " +
				"registered one everywhere one is built later")
			return
		}
		msg, ok := r.(string)
		if !ok || !strings.Contains(msg, "called after") {
			t.Errorf("RegisterEncoder panicked with %v, which does not say that "+
				"the registration was too late", r)
			return
		}
		// AND IT MUST NAME THE BOUNDARY IT ACTUALLY IS. The message used to end
		// "Register from an init function", which is advice to do what a caller
		// hitting this most often already did: Go runs a package's variable
		// initialisers BEFORE its init functions, so
		//
		//	var warm = func() string { b, _ := Marshal(v); return string(b) }()
		//	func init()              { RegisterEncoder[T](enc) }
		//
		// panics at program start against an init() registration. The boundary
		// is the first encode anywhere in the process (docs/wrong.md entry 90
		// §4), and a message that names the wrong one sends the reader to
		// rewrite the line that is already right.
		for _, must := range []string{
			"before the first encode anywhere in the process",
			"package-level `var` initialisers",
			"BEFORE init()",
		} {
			if !strings.Contains(msg, must) {
				t.Errorf("RegisterEncoder's late-registration panic does not "+
					"say %q. It reads:\n\t%s\nThe caller most likely to see "+
					"this registered from an init function already; the "+
					"message has to name the boundary that is really there",
					must, msg)
			}
		}
	}()
	RegisterEncoder[lateProbe](genKindProbe)
}

// A REGISTRATION AND A COMPILE ARE MUTUALLY EXCLUSIVE, AND EACH DIRECTION IS
// ITS OWN TEST.
//
// docs/wrong.md entry 90 §3 closed the window in one direction and wrote the
// argument down as if it closed both: with the store ahead of the second flag
// check, "either the compile sees the registration or this panics". BOTH
// happen. The store lands, a concurrent compile reads the registry and builds
// the registered encoder into encoderCache, and the second check then panics
// and puts the registry back -- which cannot un-cache what that compile already
// built. Reproduced in an external program with the window widened at both
// points: one type, two serialisations, after a recovered panic that told the
// caller the registration had not taken (entry 91 §1).
//
// These two tests assert the FIX rather than the symptom, because the symptom
// needs an interleaving no in-package test can force: by the time any test
// runs, anyEncoderCompiled is already set and every registration is refused
// before it could store anything. Each test holds one side of registryMu and
// asserts that the other side waits -- which is the whole of what the fix is,
// and each direction fails on its own if its half of the lock is removed.
type regWindowProbe struct{ A int }

// regWindowHold is how long the lock is held while the other side is watched.
// It is a bound on a wait that must not end, not a sleep waiting for one that
// must: the pass takes it, the failure returns at once.
const regWindowHold = 50 * time.Millisecond

func TestARegistrationWaitsForACompileReadingTheRegistry(t *testing.T) {
	if _, err := Marshal(struct{ Z int }{1}); err != nil {
		t.Fatal(err)
	}
	// The read side is what freezeRegistryFor holds while it sets the flag and
	// reads the registry. A registration must not run inside it.
	registryMu.RLock()
	done := make(chan struct{})
	go func() {
		defer close(done)
		// The flag is set, so this panics. That is the point: on the shape
		// this replaces, the store happened BEFORE the panic and a compile
		// reading the registry in this interval saw it.
		defer func() { _ = recover() }()
		RegisterEncoder[regWindowProbe](genKindProbe)
	}()
	select {
	case <-done:
		registryMu.RUnlock()
		t.Fatal("RegisterEncoder ran to completion while the read lock a " +
			"compile holds was held. Its check of anyEncoderCompiled and its " +
			"store into registeredEncoders are then not ordered against the " +
			"compile's flag-set and registry read, and the two can interleave " +
			"so that the store lands AND the check panics: the caller is told " +
			"the registration did not take and encoderCache disagrees")
	case <-time.After(regWindowHold):
	}
	registryMu.RUnlock()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("RegisterEncoder did not finish after the read lock was " +
			"released; it waits for something other than registryMu")
	}
	if _, ok := registeredEncoderFor(reflect.TypeOf(regWindowProbe{})); ok {
		t.Error("the refused registration is in the registry. A registration " +
			"that panics must store nothing at all -- putting it back " +
			"afterwards is what could not un-cache an encoder a concurrent " +
			"compile had already built")
	}
}

func TestACompileWaitsForARegistrationStoringIntoTheRegistry(t *testing.T) {
	// The write side is what RegisterEncoder holds across its check and its
	// store. A compile must not read the registry inside it, and must not set
	// anyEncoderCompiled inside it either -- the flag is what the registration
	// is about to read.
	registryMu.Lock()
	done := make(chan struct{})
	go func() {
		defer close(done)
		freezeRegistryFor(reflect.TypeOf(regWindowProbe{}))
	}()
	select {
	case <-done:
		registryMu.Unlock()
		t.Fatal("freezeRegistryFor ran to completion while the write lock a " +
			"registration holds was held. A compile can then set the flag and " +
			"read the registry in the middle of a registration, which is the " +
			"window registryMu exists to remove")
	case <-time.After(regWindowHold):
	}
	registryMu.Unlock()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("freezeRegistryFor did not finish after the write lock was " +
			"released; it waits for something other than registryMu")
	}
}

// The eight types encode_any.go writes from a type switch cannot be registered.
//
// That path runs ahead of every encoder and without reflect, because going
// through the compiled encoders for a decoded document is an allocation per key
// and per value. It cannot consult a registry per element to serve a
// registration nobody makes — so the registration is refused at the one moment
// anybody can see it. Until this round, `RegisterEncoder[int64]` was honoured
// as a map value and ignored at the top level, in one program.
func TestRegisteringATypeTheDecoderShapePathWritesIsRefused(t *testing.T) {
	for _, c := range []struct {
		name string
		call func()
	}{
		{"string", func() { RegisterEncoder[string](genKindProbe) }},
		{"bool", func() { RegisterEncoder[bool](genKindProbe) }},
		{"float64", func() { RegisterEncoder[float64](genKindProbe) }},
		{"int", func() { RegisterEncoder[int](genKindProbe) }},
		{"int64", func() { RegisterEncoder[int64](genKindProbe) }},
		{"json.Number", func() { RegisterEncoder[stdjson.Number](genKindProbe) }},
		{"[]any", func() { RegisterEncoder[[]any](genKindProbe) }},
		{"map[string]any", func() { RegisterEncoder[map[string]any](genKindProbe) }},
	} {
		func() {
			defer func() {
				r := recover()
				if r == nil {
					t.Errorf("RegisterEncoder[%s] was accepted. encodeAny writes "+
						"that type from a type switch before any encoder is "+
						"consulted, so the registration would be used at some "+
						"positions and ignored at others", c.name)
					return
				}
				msg, ok := r.(string)
				if !ok || !strings.Contains(msg, "type switch") {
					t.Errorf("RegisterEncoder[%s] panicked with %v, which does "+
						"not say why the type cannot be registered", c.name, r)
				}
			}()
			c.call()
		}()
	}
	// The boundary is the TYPE, not the kind: a named type of the same kind is
	// registrable and is checked at all seven positions above.
	if decoderShapeTypes[reflect.TypeOf(rkString(""))] {
		t.Error("a named string type is inside the refusal set; the refusal is " +
			"for the exact types encodeAny switches on, not for their kinds")
	}
}

// inlineWrittenKind IS A HAND-WRITTEN LIST OF KINDS, SO ITS COUNT MUST COME
// FROM THE SOURCE IT COVERS.
//
// The list decides whether a compiled interface encoder has to look at its
// element's type at all. Its source is the two switches in marshal.go that
// write a value without asking for an encoder: encLeafOf's, which decides
// whether the struct loop and compileLeafSliceEncoder write a field or element
// themselves, and compileInterfaceEncoder's scalar arm. Both are read out of
// the file here rather than restated.
func TestInlineWrittenKindIsTheKindsTheFastPathsWrite(t *testing.T) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "marshal.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	kindsOfSwitchIn := func(fn string) []string {
		var out []string
		var decl *ast.FuncDecl
		for _, d := range f.Decls {
			if fd, ok := d.(*ast.FuncDecl); ok && fd.Name.Name == fn {
				decl = fd
			}
		}
		if decl == nil {
			t.Fatalf("marshal.go has no func %s; the gate is reading a file "+
				"that no longer holds what it is about", fn)
		}
		ast.Inspect(decl, func(n ast.Node) bool {
			sw, ok := n.(*ast.SwitchStmt)
			if !ok || sw.Tag == nil {
				return true
			}
			call, ok := sw.Tag.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != "Kind" {
				return true
			}
			for _, st := range sw.Body.List {
				cc, ok := st.(*ast.CaseClause)
				if !ok {
					continue
				}
				for _, e := range cc.List {
					s, ok := e.(*ast.SelectorExpr)
					if !ok {
						continue
					}
					if id, ok := s.X.(*ast.Ident); ok && id.Name == "reflect" {
						out = append(out, s.Sel.Name)
					}
				}
			}
			return true
		})
		if len(out) == 0 {
			t.Fatalf("%s has no switch on a Kind() with reflect.X cases; the "+
				"gate found nothing to compare the list against", fn)
		}
		return out
	}
	want := map[string]bool{}
	for _, k := range kindsOfSwitchIn("encLeafOf") {
		want[k] = true
	}
	for _, k := range kindsOfSwitchIn("compileInterfaceEncoder") {
		want[k] = true
	}
	// Every reflect.Kind there is, so the comparison runs over the whole space
	// and not over the names one of the two lists happens to hold.
	var all []reflect.Kind
	for k := reflect.Bool; k <= reflect.UnsafePointer; k++ {
		all = append(all, k)
	}
	if len(all) != 26 {
		t.Fatalf("reflect has %d kinds past Invalid, not 26; the matrix in "+
			"register_test.go and docs/wrong.md entry 89 are both written "+
			"against 26", len(all))
	}
	var missing, extra []string
	for _, k := range all {
		name := strings.ToUpper(k.String()[:1]) + k.String()[1:]
		switch k {
		case reflect.Pointer:
			name = "Pointer"
		case reflect.UnsafePointer:
			name = "UnsafePointer"
		}
		got := inlineWrittenKind(k)
		if want[name] && !got {
			missing = append(missing, name)
		}
		if !want[name] && got {
			extra = append(extra, name)
		}
	}
	if len(missing) > 0 {
		t.Errorf("marshal.go writes %v inline without asking for an encoder and "+
			"inlineWrittenKind does not name them: a registered type of that "+
			"kind is skipped inside an interface, silently", missing)
	}
	if len(extra) > 0 {
		t.Errorf("inlineWrittenKind names %v and neither encLeafOf nor "+
			"compileInterfaceEncoder writes that kind inline: the list has "+
			"grown past the source it is a census of", extra)
	}
	if !t.Failed() {
		var names []string
		for n := range want {
			names = append(names, n)
		}
		slices.Sort(names)
		t.Logf("inlineWrittenKind covers the %d kinds encLeafOf and "+
			"compileInterfaceEncoder write inline, out of %d: %s",
			len(names), len(all), strings.Join(names, " "))
	}
}
