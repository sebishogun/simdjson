package simdjson

// THE DIFFERENTIAL HARNESS: every value shape x every position x every hook,
// each cell compared against encoding/json's own output.
//
// GENERATED SHAPE, HAND-MAINTAINED. The declarations below are mechanical --
// one named type per reflect.Kind per hook -- because the defect this exists to
// end is not a missing check, it is a missing COLUMN. Four times in one week a
// matrix covered the hook it was written for and not the hook beside it:
// entry 88 proved a registration reaches seven positions with a struct, which
// is the one kind that cannot fail; entry 89 proved every kind reaches its
// registration and never asked what happens to a MarshalJSON at the same
// seven; entry 90 §1 is that cell, and it had been wrong the whole time --
// a []any field printed ["x"] where encoding/json printed ["MJ"].
//
// So the axes are enumerated, not chosen:
//
//	POSITIONS  the top level, a struct field, a slice element, an array
//	           element, a map value, a pointer target, inside an interface,
//	           and a map KEY -- eight, the eighth being the one
//	           RegisterEncoder's contract does NOT cover and encoding/json's
//	           TextMarshaler does.
//	HOOKS      no hook at all (the control), MarshalJSON on the value
//	           receiver, MarshalJSON on the pointer receiver, MarshalText on
//	           the value receiver, MarshalText on the pointer receiver,
//	           `,string`, `omitempty`, and RegisterEncoder.
//	KINDS      one named type per reflect.Kind that can be marshalled.
//
// THE ORACLE IS encoding/json ITSELF for every hook it has. It has no
// registration hook, so those cells are checked against the registration's own
// sentinel instead and are marked as a declared divergence, one per cell, by
// name -- not by omission.

import (
	"encoding"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"unsafe"
)

// diffCell is one (shape, position) pair ready to hand to both libraries.
type diffCell struct {
	where string
	v     any
}

// diffPositions is the seven positions a value can be written from its type.
// One generic function, so the same seven are built the same way for every
// shape and no position can be quietly dropped for one kind.
func diffPositions[T any](v T) []diffCell {
	return []diffCell{
		{"the top level", v},
		{"a struct field", struct{ F T }{v}},
		{"a slice element", []T{v}},
		{"an array element", [1]T{v}},
		{"a map value", map[string]T{"k": v}},
		{"a pointer target", &v},
		{"inside an interface", struct{ F any }{v}},
	}
}

// diffStringTag and diffOmitTag are the two struct-tag hooks. They are generic
// so that the tag is written once and applied to every kind: a tag hook that
// was spelled out per type is a hook whose coverage is whoever spelled it.
type diffStringTag[T any] struct {
	F T `json:"f,string"`
}

type diffOmitTag[T any] struct {
	F T `json:"f,omitempty"`
}

// diffResult is what one library did with one cell. errText is the error's
// MESSAGE, because a refusal is an output too: it is what the caller reads,
// and it is where the two libraries were found to differ while agreeing on
// every byte they wrote.
type diffResult struct {
	out     string
	failed  bool
	errText string
}

func diffOurs(v any) diffResult {
	b, err := Marshal(v)
	if err != nil {
		return diffResult{failed: true, errText: err.Error()}
	}
	return diffResult{out: string(b)}
}

func diffStd(v any) diffResult {
	b, err := json.Marshal(v)
	if err != nil {
		return diffResult{failed: true, errText: err.Error()}
	}
	return diffResult{out: string(b)}
}

// diffTally counts what the harness reached, so the summary is a count of
// CELLS RUN and not of table rows written. bothFail is cells where both
// libraries refused AND SAID THE SAME THING; a pair of refusals that disagree
// is a failure like any other.
type diffTally struct {
	cells    int
	agreed   int
	bothFail int
	declared int
}

// declaredDivergence names a cell where this library and encoding/json differ
// ON PURPOSE. Every entry is a sentence about one (hook, kind, position); a
// cell that diverges and is not named here is a failure.
type declaredDivergence struct {
	hook, kind, where string
	why               string
}

// IT IS EMPTY, AND THAT IS THE FINDING. Every cell this harness found on its
// first run was a defect, not a difference of opinion: a MarshalJSON ignored
// inside an interface, a MarshalText applied to a string-kind map KEY where
// encoding/json uses the key's own text, and `,string` quoting a marshaler's
// output, a named pointer, a **T and a nil pointer. All five are fixed and
// docs/wrong.md entry 90 §1 and §8 hold the numbers. RegisterEncoder is the
// one hook encoding/json has no counterpart for and is checked against its own
// oracle in TestTheDifferentialRegistrationMatrix instead of appearing here.
var diffDeclared = []declaredDivergence{}

// diffDeclaredUsed marks the entries that suppressed something, so a list of
// exemptions cannot outlive what it exempts. An entry nobody reached is an
// exemption for a cell that now agrees, and it would silence the next real one.
var diffDeclaredUsed = make([]bool, len(diffDeclared))

func diffDeclaredWhy(hook, kind, where string) (string, bool) {
	for i, d := range diffDeclared {
		if d.hook == hook && (d.kind == "" || d.kind == kind) &&
			(d.where == "" || d.where == where) {
			diffDeclaredUsed[i] = true
			return d.why, true
		}
	}
	return "", false
}

// diffCheckDeclaredAreLive is called at the end of every matrix that consults
// the list.
func diffCheckDeclaredAreLive(t *testing.T) {
	t.Helper()
	for i, d := range diffDeclared {
		if !diffDeclaredUsed[i] {
			t.Errorf("diffDeclared[%d] exempts hook %q, kind %q, at %q as a "+
				"deliberate divergence and no cell of this matrix diverges "+
				"there. An exemption that outlives what it exempts silences "+
				"the next real one: %s", i, d.hook, d.kind, d.where, d.why)
		}
	}
}

// diffRun is one shape through all seven positions, both libraries, per cell.
func diffRun[T any](t *testing.T, tally *diffTally, hook, kind string, v T) {
	t.Helper()
	for _, c := range diffPositions(v) {
		diffOne(t, tally, hook, kind, c)
	}
}

// diffRunCmp adds the eighth position, a map KEY, for the kinds Go lets be one.
func diffRunCmp[T comparable](t *testing.T, tally *diffTally, hook, kind string, v T) {
	t.Helper()
	diffRun(t, tally, hook, kind, v)
	diffOne(t, tally, hook, kind, diffCell{"a map key", map[T]int{v: 1}})
}

func diffOne(t *testing.T, tally *diffTally, hook, kind string, c diffCell) {
	t.Helper()
	tally.cells++
	ours, std := diffOurs(c.v), diffStd(c.v)
	if ours.failed && std.failed {
		// BOTH REFUSED IS NOT AGREEMENT UNTIL THE REFUSALS ARE COMPARED.
		// This used to return here, and 140 of the matrix's cells therefore
		// asserted nothing that could fail -- a cell counted as checked whose
		// only content was that neither library produced bytes. An oracle that
		// returns early on a shared outcome is not an oracle FOR that outcome,
		// and a real divergence was living in exactly those cells: a failing
		// MarshalText reported as "json: error calling MarshalJSON for type
		// ...", at every position, `,string` or not (docs/wrong.md entry 91).
		if ours.errText == std.errText {
			tally.bothFail++
			return
		}
		if why, ok := diffDeclaredWhy(hook, kind, c.where); ok {
			tally.declared++
			_ = why
			return
		}
		t.Errorf("hook %s, kind %s, at %s: both libraries refused and the "+
			"refusals differ. This library said\n\t%q\nand encoding/json "+
			"said\n\t%q\nThe message is the part of an error a caller reads, "+
			"and two libraries refusing for different stated reasons have not "+
			"agreed", hook, kind, c.where, ours.errText, std.errText)
		return
	}
	if !ours.failed && !std.failed && ours.out == std.out {
		tally.agreed++
		return
	}
	if why, ok := diffDeclaredWhy(hook, kind, c.where); ok {
		tally.declared++
		_ = why
		return
	}
	describe := func(r diffResult) string {
		if r.failed {
			return "the error " + r.errText
		}
		return r.out
	}
	t.Errorf("hook %s, kind %s, at %s: this library wrote %s and "+
		"encoding/json wrote %s. Every cell of this matrix is compared "+
		"against encoding/json's own output; a cell that differs on purpose "+
		"belongs in diffDeclared with a sentence saying why",
		hook, kind, c.where, describe(ours), describe(std))
}

// The shapes. One named type per reflect.Kind per hook: a method set is part
// of a type, so the hook axis cannot be a parameter.
type (
	dp_bool          bool
	dp_int           int
	dp_int8          int8
	dp_int16         int16
	dp_int32         int32
	dp_int64         int64
	dp_uint          uint
	dp_uint8         uint8
	dp_uint16        uint16
	dp_uint32        uint32
	dp_uint64        uint64
	dp_uintptr       uintptr
	dp_float32       float32
	dp_float64       float64
	dp_complex64     complex64
	dp_complex128    complex128
	dp_array         [2]int
	dp_chan          chan int
	dp_func          func()
	dp_map           map[string]int
	dp_pointer       *int
	dp_slice         []int
	dp_string        string
	dp_struct        struct{ A int }
	dp_unsafepointer unsafe.Pointer

	dmjv_bool       bool
	dmjv_int        int
	dmjv_int8       int8
	dmjv_int16      int16
	dmjv_int32      int32
	dmjv_int64      int64
	dmjv_uint       uint
	dmjv_uint8      uint8
	dmjv_uint16     uint16
	dmjv_uint32     uint32
	dmjv_uint64     uint64
	dmjv_uintptr    uintptr
	dmjv_float32    float32
	dmjv_float64    float64
	dmjv_complex64  complex64
	dmjv_complex128 complex128
	dmjv_array      [2]int
	dmjv_chan       chan int
	dmjv_func       func()
	dmjv_map        map[string]int
	dmjv_slice      []int
	dmjv_string     string
	dmjv_struct     struct{ A int }

	dmjp_bool       bool
	dmjp_int        int
	dmjp_int8       int8
	dmjp_int16      int16
	dmjp_int32      int32
	dmjp_int64      int64
	dmjp_uint       uint
	dmjp_uint8      uint8
	dmjp_uint16     uint16
	dmjp_uint32     uint32
	dmjp_uint64     uint64
	dmjp_uintptr    uintptr
	dmjp_float32    float32
	dmjp_float64    float64
	dmjp_complex64  complex64
	dmjp_complex128 complex128
	dmjp_array      [2]int
	dmjp_chan       chan int
	dmjp_func       func()
	dmjp_map        map[string]int
	dmjp_slice      []int
	dmjp_string     string
	dmjp_struct     struct{ A int }

	dtmv_bool       bool
	dtmv_int        int
	dtmv_int8       int8
	dtmv_int16      int16
	dtmv_int32      int32
	dtmv_int64      int64
	dtmv_uint       uint
	dtmv_uint8      uint8
	dtmv_uint16     uint16
	dtmv_uint32     uint32
	dtmv_uint64     uint64
	dtmv_uintptr    uintptr
	dtmv_float32    float32
	dtmv_float64    float64
	dtmv_complex64  complex64
	dtmv_complex128 complex128
	dtmv_array      [2]int
	dtmv_chan       chan int
	dtmv_func       func()
	dtmv_map        map[string]int
	dtmv_slice      []int
	dtmv_string     string
	dtmv_struct     struct{ A int }

	dtmp_bool       bool
	dtmp_int        int
	dtmp_int8       int8
	dtmp_int16      int16
	dtmp_int32      int32
	dtmp_int64      int64
	dtmp_uint       uint
	dtmp_uint8      uint8
	dtmp_uint16     uint16
	dtmp_uint32     uint32
	dtmp_uint64     uint64
	dtmp_uintptr    uintptr
	dtmp_float32    float32
	dtmp_float64    float64
	dtmp_complex64  complex64
	dtmp_complex128 complex128
	dtmp_array      [2]int
	dtmp_chan       chan int
	dtmp_func       func()
	dtmp_map        map[string]int
	dtmp_slice      []int
	dtmp_string     string
	dtmp_struct     struct{ A int }

	dre_bool          bool
	dre_int           int
	dre_int8          int8
	dre_int16         int16
	dre_int32         int32
	dre_int64         int64
	dre_uint          uint
	dre_uint8         uint8
	dre_uint16        uint16
	dre_uint32        uint32
	dre_uint64        uint64
	dre_uintptr       uintptr
	dre_float32       float32
	dre_float64       float64
	dre_complex64     complex64
	dre_complex128    complex128
	dre_array         [2]int
	dre_chan          chan int
	dre_func          func()
	dre_map           map[string]int
	dre_pointer       *int
	dre_slice         []int
	dre_string        string
	dre_struct        struct{ A int }
	dre_unsafepointer unsafe.Pointer
)

// The methods. Value receiver and pointer receiver are separate hooks
// because Go only reaches a pointer-receiver method through an address, and
// encoding/json writes the plain representation wherever there is none --
// which is the divergence docs/wrong.md records over eight shapes.
func (x dmjv_bool) MarshalJSON() ([]byte, error)        { return []byte(`"MJV"`), nil }
func (x dmjv_int) MarshalJSON() ([]byte, error)         { return []byte(`"MJV"`), nil }
func (x dmjv_int8) MarshalJSON() ([]byte, error)        { return []byte(`"MJV"`), nil }
func (x dmjv_int16) MarshalJSON() ([]byte, error)       { return []byte(`"MJV"`), nil }
func (x dmjv_int32) MarshalJSON() ([]byte, error)       { return []byte(`"MJV"`), nil }
func (x dmjv_int64) MarshalJSON() ([]byte, error)       { return []byte(`"MJV"`), nil }
func (x dmjv_uint) MarshalJSON() ([]byte, error)        { return []byte(`"MJV"`), nil }
func (x dmjv_uint8) MarshalJSON() ([]byte, error)       { return []byte(`"MJV"`), nil }
func (x dmjv_uint16) MarshalJSON() ([]byte, error)      { return []byte(`"MJV"`), nil }
func (x dmjv_uint32) MarshalJSON() ([]byte, error)      { return []byte(`"MJV"`), nil }
func (x dmjv_uint64) MarshalJSON() ([]byte, error)      { return []byte(`"MJV"`), nil }
func (x dmjv_uintptr) MarshalJSON() ([]byte, error)     { return []byte(`"MJV"`), nil }
func (x dmjv_float32) MarshalJSON() ([]byte, error)     { return []byte(`"MJV"`), nil }
func (x dmjv_float64) MarshalJSON() ([]byte, error)     { return []byte(`"MJV"`), nil }
func (x dmjv_complex64) MarshalJSON() ([]byte, error)   { return []byte(`"MJV"`), nil }
func (x dmjv_complex128) MarshalJSON() ([]byte, error)  { return []byte(`"MJV"`), nil }
func (x dmjv_array) MarshalJSON() ([]byte, error)       { return []byte(`"MJV"`), nil }
func (x dmjv_chan) MarshalJSON() ([]byte, error)        { return []byte(`"MJV"`), nil }
func (x dmjv_func) MarshalJSON() ([]byte, error)        { return []byte(`"MJV"`), nil }
func (x dmjv_map) MarshalJSON() ([]byte, error)         { return []byte(`"MJV"`), nil }
func (x dmjv_slice) MarshalJSON() ([]byte, error)       { return []byte(`"MJV"`), nil }
func (x dmjv_string) MarshalJSON() ([]byte, error)      { return []byte(`"MJV"`), nil }
func (x dmjv_struct) MarshalJSON() ([]byte, error)      { return []byte(`"MJV"`), nil }
func (x *dmjp_bool) MarshalJSON() ([]byte, error)       { return []byte(`"MJP"`), nil }
func (x *dmjp_int) MarshalJSON() ([]byte, error)        { return []byte(`"MJP"`), nil }
func (x *dmjp_int8) MarshalJSON() ([]byte, error)       { return []byte(`"MJP"`), nil }
func (x *dmjp_int16) MarshalJSON() ([]byte, error)      { return []byte(`"MJP"`), nil }
func (x *dmjp_int32) MarshalJSON() ([]byte, error)      { return []byte(`"MJP"`), nil }
func (x *dmjp_int64) MarshalJSON() ([]byte, error)      { return []byte(`"MJP"`), nil }
func (x *dmjp_uint) MarshalJSON() ([]byte, error)       { return []byte(`"MJP"`), nil }
func (x *dmjp_uint8) MarshalJSON() ([]byte, error)      { return []byte(`"MJP"`), nil }
func (x *dmjp_uint16) MarshalJSON() ([]byte, error)     { return []byte(`"MJP"`), nil }
func (x *dmjp_uint32) MarshalJSON() ([]byte, error)     { return []byte(`"MJP"`), nil }
func (x *dmjp_uint64) MarshalJSON() ([]byte, error)     { return []byte(`"MJP"`), nil }
func (x *dmjp_uintptr) MarshalJSON() ([]byte, error)    { return []byte(`"MJP"`), nil }
func (x *dmjp_float32) MarshalJSON() ([]byte, error)    { return []byte(`"MJP"`), nil }
func (x *dmjp_float64) MarshalJSON() ([]byte, error)    { return []byte(`"MJP"`), nil }
func (x *dmjp_complex64) MarshalJSON() ([]byte, error)  { return []byte(`"MJP"`), nil }
func (x *dmjp_complex128) MarshalJSON() ([]byte, error) { return []byte(`"MJP"`), nil }
func (x *dmjp_array) MarshalJSON() ([]byte, error)      { return []byte(`"MJP"`), nil }
func (x *dmjp_chan) MarshalJSON() ([]byte, error)       { return []byte(`"MJP"`), nil }
func (x *dmjp_func) MarshalJSON() ([]byte, error)       { return []byte(`"MJP"`), nil }
func (x *dmjp_map) MarshalJSON() ([]byte, error)        { return []byte(`"MJP"`), nil }
func (x *dmjp_slice) MarshalJSON() ([]byte, error)      { return []byte(`"MJP"`), nil }
func (x *dmjp_string) MarshalJSON() ([]byte, error)     { return []byte(`"MJP"`), nil }
func (x *dmjp_struct) MarshalJSON() ([]byte, error)     { return []byte(`"MJP"`), nil }
func (x dtmv_bool) MarshalText() ([]byte, error)        { return []byte("TMV"), nil }
func (x dtmv_int) MarshalText() ([]byte, error)         { return []byte("TMV"), nil }
func (x dtmv_int8) MarshalText() ([]byte, error)        { return []byte("TMV"), nil }
func (x dtmv_int16) MarshalText() ([]byte, error)       { return []byte("TMV"), nil }
func (x dtmv_int32) MarshalText() ([]byte, error)       { return []byte("TMV"), nil }
func (x dtmv_int64) MarshalText() ([]byte, error)       { return []byte("TMV"), nil }
func (x dtmv_uint) MarshalText() ([]byte, error)        { return []byte("TMV"), nil }
func (x dtmv_uint8) MarshalText() ([]byte, error)       { return []byte("TMV"), nil }
func (x dtmv_uint16) MarshalText() ([]byte, error)      { return []byte("TMV"), nil }
func (x dtmv_uint32) MarshalText() ([]byte, error)      { return []byte("TMV"), nil }
func (x dtmv_uint64) MarshalText() ([]byte, error)      { return []byte("TMV"), nil }
func (x dtmv_uintptr) MarshalText() ([]byte, error)     { return []byte("TMV"), nil }
func (x dtmv_float32) MarshalText() ([]byte, error)     { return []byte("TMV"), nil }
func (x dtmv_float64) MarshalText() ([]byte, error)     { return []byte("TMV"), nil }
func (x dtmv_complex64) MarshalText() ([]byte, error)   { return []byte("TMV"), nil }
func (x dtmv_complex128) MarshalText() ([]byte, error)  { return []byte("TMV"), nil }
func (x dtmv_array) MarshalText() ([]byte, error)       { return []byte("TMV"), nil }
func (x dtmv_chan) MarshalText() ([]byte, error)        { return []byte("TMV"), nil }
func (x dtmv_func) MarshalText() ([]byte, error)        { return []byte("TMV"), nil }
func (x dtmv_map) MarshalText() ([]byte, error)         { return []byte("TMV"), nil }
func (x dtmv_slice) MarshalText() ([]byte, error)       { return []byte("TMV"), nil }
func (x dtmv_string) MarshalText() ([]byte, error)      { return []byte("TMV"), nil }
func (x dtmv_struct) MarshalText() ([]byte, error)      { return []byte("TMV"), nil }
func (x *dtmp_bool) MarshalText() ([]byte, error)       { return []byte("TMP"), nil }
func (x *dtmp_int) MarshalText() ([]byte, error)        { return []byte("TMP"), nil }
func (x *dtmp_int8) MarshalText() ([]byte, error)       { return []byte("TMP"), nil }
func (x *dtmp_int16) MarshalText() ([]byte, error)      { return []byte("TMP"), nil }
func (x *dtmp_int32) MarshalText() ([]byte, error)      { return []byte("TMP"), nil }
func (x *dtmp_int64) MarshalText() ([]byte, error)      { return []byte("TMP"), nil }
func (x *dtmp_uint) MarshalText() ([]byte, error)       { return []byte("TMP"), nil }
func (x *dtmp_uint8) MarshalText() ([]byte, error)      { return []byte("TMP"), nil }
func (x *dtmp_uint16) MarshalText() ([]byte, error)     { return []byte("TMP"), nil }
func (x *dtmp_uint32) MarshalText() ([]byte, error)     { return []byte("TMP"), nil }
func (x *dtmp_uint64) MarshalText() ([]byte, error)     { return []byte("TMP"), nil }
func (x *dtmp_uintptr) MarshalText() ([]byte, error)    { return []byte("TMP"), nil }
func (x *dtmp_float32) MarshalText() ([]byte, error)    { return []byte("TMP"), nil }
func (x *dtmp_float64) MarshalText() ([]byte, error)    { return []byte("TMP"), nil }
func (x *dtmp_complex64) MarshalText() ([]byte, error)  { return []byte("TMP"), nil }
func (x *dtmp_complex128) MarshalText() ([]byte, error) { return []byte("TMP"), nil }
func (x *dtmp_array) MarshalText() ([]byte, error)      { return []byte("TMP"), nil }
func (x *dtmp_chan) MarshalText() ([]byte, error)       { return []byte("TMP"), nil }
func (x *dtmp_func) MarshalText() ([]byte, error)       { return []byte("TMP"), nil }
func (x *dtmp_map) MarshalText() ([]byte, error)        { return []byte("TMP"), nil }
func (x *dtmp_slice) MarshalText() ([]byte, error)      { return []byte("TMP"), nil }
func (x *dtmp_string) MarshalText() ([]byte, error)     { return []byte("TMP"), nil }
func (x *dtmp_struct) MarshalText() ([]byte, error)     { return []byte("TMP"), nil }

// The interface kind, by hand. A defined interface type carries no declared
// method of its own and `any` keeps the DYNAMIC type, so it needs a concrete
// implementation behind it, and two of its positions are unreachable by
// construction rather than untested.
type diffMarshalerIface interface{ json.Marshaler }

type diffTextIface interface{ encoding.TextMarshaler }

type diffImpl int

func (d diffImpl) MarshalJSON() ([]byte, error) { return []byte(`"IFACE-MJ"`), nil }

func (d diffImpl) MarshalText() ([]byte, error) { return []byte("IFACE-TM"), nil }

// A MARSHALER THAT FAILS IS A SEVENTEENTH HOOK, and it exists because a
// refusal is an output. encoding/json names the method that failed inside
// json.MarshalerError, out of a field no composite literal outside that
// package can set, so every MarshalerError this library built said
// "MarshalJSON" -- including the two on the MarshalText path. Nothing saw it:
// the harness returned early whenever both libraries refused, so the 140 cells
// where a refusal was the answer asserted only that there had been one.
//
// THE KIND AXIS IS NOT CROSSED HERE, and that is a statement rather than an
// omission. The message is a property of the METHOD; what varies by kind is
// which BRANCH reaches the method, and there are two of them. A map key of
// string kind is written from its own text and never calls MarshalText at all
// (resolveKeyName's order, entry 90 §8), and an integer-kind key reaches it
// through mapKeyString, which is a different call site from encodeViaStdlib's
// with a different wrapper around it. One string-kind and one int-kind type
// per method per receiver form covers both branches at all eight positions and
// under both struct tags.
var errDiffMarshaler = errors.New("differential: the marshaler refused")

type (
	derrjv_string string
	derrjv_int    int
	derrjp_string string
	derrtv_string string
	derrtv_int    int
	derrtp_string string
)

func (x derrjv_string) MarshalJSON() ([]byte, error)  { return nil, errDiffMarshaler }
func (x derrjv_int) MarshalJSON() ([]byte, error)     { return nil, errDiffMarshaler }
func (x *derrjp_string) MarshalJSON() ([]byte, error) { return nil, errDiffMarshaler }
func (x derrtv_string) MarshalText() ([]byte, error)  { return nil, errDiffMarshaler }
func (x derrtv_int) MarshalText() ([]byte, error)     { return nil, errDiffMarshaler }
func (x *derrtp_string) MarshalText() ([]byte, error) { return nil, errDiffMarshaler }

const diffRegSentinel = `"differential-registration"`

func genDiffReg(dst []byte, _ unsafe.Pointer, _ Options) []byte {
	return append(dst, diffRegSentinel...)
}

// Every registration is made from init(), which is what the contract asks
// for and what every registration in this repository does.
func init() {
	RegisterEncoder[dre_bool](genDiffReg)
	RegisterEncoder[dre_int](genDiffReg)
	RegisterEncoder[dre_int8](genDiffReg)
	RegisterEncoder[dre_int16](genDiffReg)
	RegisterEncoder[dre_int32](genDiffReg)
	RegisterEncoder[dre_int64](genDiffReg)
	RegisterEncoder[dre_uint](genDiffReg)
	RegisterEncoder[dre_uint8](genDiffReg)
	RegisterEncoder[dre_uint16](genDiffReg)
	RegisterEncoder[dre_uint32](genDiffReg)
	RegisterEncoder[dre_uint64](genDiffReg)
	RegisterEncoder[dre_uintptr](genDiffReg)
	RegisterEncoder[dre_float32](genDiffReg)
	RegisterEncoder[dre_float64](genDiffReg)
	RegisterEncoder[dre_complex64](genDiffReg)
	RegisterEncoder[dre_complex128](genDiffReg)
	RegisterEncoder[dre_array](genDiffReg)
	RegisterEncoder[dre_chan](genDiffReg)
	RegisterEncoder[dre_func](genDiffReg)
	RegisterEncoder[dre_map](genDiffReg)
	RegisterEncoder[dre_pointer](genDiffReg)
	RegisterEncoder[dre_slice](genDiffReg)
	RegisterEncoder[dre_string](genDiffReg)
	RegisterEncoder[dre_struct](genDiffReg)
	RegisterEncoder[dre_unsafepointer](genDiffReg)
}

// diffKindCells runs one hook over every kind. The kinds are listed once, in
// this function, and every hook walks the same list -- so a kind added to the
// matrix is added to every hook, and a hook cannot cover a different set of
// kinds from its neighbour without saying so.
func TestTheDifferentialMatrix(t *testing.T) {
	var tally diffTally

	diffRunCmp(t, &tally, "plain", "bool", dp_bool(true))
	diffRunCmp(t, &tally, "plain", "int", dp_int(7))
	diffRunCmp(t, &tally, "plain", "int8", dp_int8(7))
	diffRunCmp(t, &tally, "plain", "int16", dp_int16(7))
	diffRunCmp(t, &tally, "plain", "int32", dp_int32(7))
	diffRunCmp(t, &tally, "plain", "int64", dp_int64(7))
	diffRunCmp(t, &tally, "plain", "uint", dp_uint(7))
	diffRunCmp(t, &tally, "plain", "uint8", dp_uint8(7))
	diffRunCmp(t, &tally, "plain", "uint16", dp_uint16(7))
	diffRunCmp(t, &tally, "plain", "uint32", dp_uint32(7))
	diffRunCmp(t, &tally, "plain", "uint64", dp_uint64(7))
	diffRunCmp(t, &tally, "plain", "uintptr", dp_uintptr(7))
	diffRunCmp(t, &tally, "plain", "float32", dp_float32(1.5))
	diffRunCmp(t, &tally, "plain", "float64", dp_float64(1.5))
	diffRunCmp(t, &tally, "plain", "complex64", dp_complex64(1+2i))
	diffRunCmp(t, &tally, "plain", "complex128", dp_complex128(1+2i))
	diffRunCmp(t, &tally, "plain", "array", dp_array{1, 2})
	diffRunCmp(t, &tally, "plain", "chan", dp_chan(nil))
	diffRun(t, &tally, "plain", "func", dp_func(nil))
	diffRun(t, &tally, "plain", "map", dp_map{"a": 1})
	diffRunCmp(t, &tally, "plain", "pointer", dp_pointer(nil))
	diffRun(t, &tally, "plain", "slice", dp_slice{1, 2})
	diffRunCmp(t, &tally, "plain", "string", dp_string("s"))
	diffRunCmp(t, &tally, "plain", "struct", dp_struct{7})
	diffRunCmp(t, &tally, "plain", "unsafepointer", dp_unsafepointer(nil))
	diffRun(t, &tally, "plain", "interface", diffMarshalerIface(nil))

	diffRunCmp(t, &tally, "MarshalJSON value receiver", "bool", dmjv_bool(true))
	diffRunCmp(t, &tally, "MarshalJSON value receiver", "int", dmjv_int(7))
	diffRunCmp(t, &tally, "MarshalJSON value receiver", "int8", dmjv_int8(7))
	diffRunCmp(t, &tally, "MarshalJSON value receiver", "int16", dmjv_int16(7))
	diffRunCmp(t, &tally, "MarshalJSON value receiver", "int32", dmjv_int32(7))
	diffRunCmp(t, &tally, "MarshalJSON value receiver", "int64", dmjv_int64(7))
	diffRunCmp(t, &tally, "MarshalJSON value receiver", "uint", dmjv_uint(7))
	diffRunCmp(t, &tally, "MarshalJSON value receiver", "uint8", dmjv_uint8(7))
	diffRunCmp(t, &tally, "MarshalJSON value receiver", "uint16", dmjv_uint16(7))
	diffRunCmp(t, &tally, "MarshalJSON value receiver", "uint32", dmjv_uint32(7))
	diffRunCmp(t, &tally, "MarshalJSON value receiver", "uint64", dmjv_uint64(7))
	diffRunCmp(t, &tally, "MarshalJSON value receiver", "uintptr", dmjv_uintptr(7))
	diffRunCmp(t, &tally, "MarshalJSON value receiver", "float32", dmjv_float32(1.5))
	diffRunCmp(t, &tally, "MarshalJSON value receiver", "float64", dmjv_float64(1.5))
	diffRunCmp(t, &tally, "MarshalJSON value receiver", "complex64", dmjv_complex64(1+2i))
	diffRunCmp(t, &tally, "MarshalJSON value receiver", "complex128", dmjv_complex128(1+2i))
	diffRunCmp(t, &tally, "MarshalJSON value receiver", "array", dmjv_array{1, 2})
	diffRunCmp(t, &tally, "MarshalJSON value receiver", "chan", dmjv_chan(nil))
	diffRun(t, &tally, "MarshalJSON value receiver", "func", dmjv_func(nil))
	diffRun(t, &tally, "MarshalJSON value receiver", "map", dmjv_map{"a": 1})
	diffRun(t, &tally, "MarshalJSON value receiver", "slice", dmjv_slice{1, 2})
	diffRunCmp(t, &tally, "MarshalJSON value receiver", "string", dmjv_string("s"))
	diffRunCmp(t, &tally, "MarshalJSON value receiver", "struct", dmjv_struct{7})

	diffRunCmp(t, &tally, "MarshalJSON pointer receiver", "bool", dmjp_bool(true))
	diffRunCmp(t, &tally, "MarshalJSON pointer receiver", "int", dmjp_int(7))
	diffRunCmp(t, &tally, "MarshalJSON pointer receiver", "int8", dmjp_int8(7))
	diffRunCmp(t, &tally, "MarshalJSON pointer receiver", "int16", dmjp_int16(7))
	diffRunCmp(t, &tally, "MarshalJSON pointer receiver", "int32", dmjp_int32(7))
	diffRunCmp(t, &tally, "MarshalJSON pointer receiver", "int64", dmjp_int64(7))
	diffRunCmp(t, &tally, "MarshalJSON pointer receiver", "uint", dmjp_uint(7))
	diffRunCmp(t, &tally, "MarshalJSON pointer receiver", "uint8", dmjp_uint8(7))
	diffRunCmp(t, &tally, "MarshalJSON pointer receiver", "uint16", dmjp_uint16(7))
	diffRunCmp(t, &tally, "MarshalJSON pointer receiver", "uint32", dmjp_uint32(7))
	diffRunCmp(t, &tally, "MarshalJSON pointer receiver", "uint64", dmjp_uint64(7))
	diffRunCmp(t, &tally, "MarshalJSON pointer receiver", "uintptr", dmjp_uintptr(7))
	diffRunCmp(t, &tally, "MarshalJSON pointer receiver", "float32", dmjp_float32(1.5))
	diffRunCmp(t, &tally, "MarshalJSON pointer receiver", "float64", dmjp_float64(1.5))
	diffRunCmp(t, &tally, "MarshalJSON pointer receiver", "complex64", dmjp_complex64(1+2i))
	diffRunCmp(t, &tally, "MarshalJSON pointer receiver", "complex128", dmjp_complex128(1+2i))
	diffRunCmp(t, &tally, "MarshalJSON pointer receiver", "array", dmjp_array{1, 2})
	diffRunCmp(t, &tally, "MarshalJSON pointer receiver", "chan", dmjp_chan(nil))
	diffRun(t, &tally, "MarshalJSON pointer receiver", "func", dmjp_func(nil))
	diffRun(t, &tally, "MarshalJSON pointer receiver", "map", dmjp_map{"a": 1})
	diffRun(t, &tally, "MarshalJSON pointer receiver", "slice", dmjp_slice{1, 2})
	diffRunCmp(t, &tally, "MarshalJSON pointer receiver", "string", dmjp_string("s"))
	diffRunCmp(t, &tally, "MarshalJSON pointer receiver", "struct", dmjp_struct{7})

	diffRunCmp(t, &tally, "MarshalText value receiver", "bool", dtmv_bool(true))
	diffRunCmp(t, &tally, "MarshalText value receiver", "int", dtmv_int(7))
	diffRunCmp(t, &tally, "MarshalText value receiver", "int8", dtmv_int8(7))
	diffRunCmp(t, &tally, "MarshalText value receiver", "int16", dtmv_int16(7))
	diffRunCmp(t, &tally, "MarshalText value receiver", "int32", dtmv_int32(7))
	diffRunCmp(t, &tally, "MarshalText value receiver", "int64", dtmv_int64(7))
	diffRunCmp(t, &tally, "MarshalText value receiver", "uint", dtmv_uint(7))
	diffRunCmp(t, &tally, "MarshalText value receiver", "uint8", dtmv_uint8(7))
	diffRunCmp(t, &tally, "MarshalText value receiver", "uint16", dtmv_uint16(7))
	diffRunCmp(t, &tally, "MarshalText value receiver", "uint32", dtmv_uint32(7))
	diffRunCmp(t, &tally, "MarshalText value receiver", "uint64", dtmv_uint64(7))
	diffRunCmp(t, &tally, "MarshalText value receiver", "uintptr", dtmv_uintptr(7))
	diffRunCmp(t, &tally, "MarshalText value receiver", "float32", dtmv_float32(1.5))
	diffRunCmp(t, &tally, "MarshalText value receiver", "float64", dtmv_float64(1.5))
	diffRunCmp(t, &tally, "MarshalText value receiver", "complex64", dtmv_complex64(1+2i))
	diffRunCmp(t, &tally, "MarshalText value receiver", "complex128", dtmv_complex128(1+2i))
	diffRunCmp(t, &tally, "MarshalText value receiver", "array", dtmv_array{1, 2})
	diffRunCmp(t, &tally, "MarshalText value receiver", "chan", dtmv_chan(nil))
	diffRun(t, &tally, "MarshalText value receiver", "func", dtmv_func(nil))
	diffRun(t, &tally, "MarshalText value receiver", "map", dtmv_map{"a": 1})
	diffRun(t, &tally, "MarshalText value receiver", "slice", dtmv_slice{1, 2})
	diffRunCmp(t, &tally, "MarshalText value receiver", "string", dtmv_string("s"))
	diffRunCmp(t, &tally, "MarshalText value receiver", "struct", dtmv_struct{7})

	diffRunCmp(t, &tally, "MarshalText pointer receiver", "bool", dtmp_bool(true))
	diffRunCmp(t, &tally, "MarshalText pointer receiver", "int", dtmp_int(7))
	diffRunCmp(t, &tally, "MarshalText pointer receiver", "int8", dtmp_int8(7))
	diffRunCmp(t, &tally, "MarshalText pointer receiver", "int16", dtmp_int16(7))
	diffRunCmp(t, &tally, "MarshalText pointer receiver", "int32", dtmp_int32(7))
	diffRunCmp(t, &tally, "MarshalText pointer receiver", "int64", dtmp_int64(7))
	diffRunCmp(t, &tally, "MarshalText pointer receiver", "uint", dtmp_uint(7))
	diffRunCmp(t, &tally, "MarshalText pointer receiver", "uint8", dtmp_uint8(7))
	diffRunCmp(t, &tally, "MarshalText pointer receiver", "uint16", dtmp_uint16(7))
	diffRunCmp(t, &tally, "MarshalText pointer receiver", "uint32", dtmp_uint32(7))
	diffRunCmp(t, &tally, "MarshalText pointer receiver", "uint64", dtmp_uint64(7))
	diffRunCmp(t, &tally, "MarshalText pointer receiver", "uintptr", dtmp_uintptr(7))
	diffRunCmp(t, &tally, "MarshalText pointer receiver", "float32", dtmp_float32(1.5))
	diffRunCmp(t, &tally, "MarshalText pointer receiver", "float64", dtmp_float64(1.5))
	diffRunCmp(t, &tally, "MarshalText pointer receiver", "complex64", dtmp_complex64(1+2i))
	diffRunCmp(t, &tally, "MarshalText pointer receiver", "complex128", dtmp_complex128(1+2i))
	diffRunCmp(t, &tally, "MarshalText pointer receiver", "array", dtmp_array{1, 2})
	diffRunCmp(t, &tally, "MarshalText pointer receiver", "chan", dtmp_chan(nil))
	diffRun(t, &tally, "MarshalText pointer receiver", "func", dtmp_func(nil))
	diffRun(t, &tally, "MarshalText pointer receiver", "map", dtmp_map{"a": 1})
	diffRun(t, &tally, "MarshalText pointer receiver", "slice", dtmp_slice{1, 2})
	diffRunCmp(t, &tally, "MarshalText pointer receiver", "string", dtmp_string("s"))
	diffRunCmp(t, &tally, "MarshalText pointer receiver", "struct", dtmp_struct{7})

	// The interface kind carries its hook in its method SET, and the value
	// inside is a concrete type: encodeViaStdlib asserts on the interface
	// rather than unwrapping it, so a typed nil reaches the method.
	diffRun(t, &tally, "MarshalJSON value receiver", "interface", diffMarshalerIface(diffImpl(1)))
	diffRun(t, &tally, "MarshalText value receiver", "interface", diffTextIface(diffImpl(1)))

	// The hook whose answer is an ERROR. Every one of these cells ends with
	// both libraries refusing, which is what the harness used to count as
	// agreement without reading either refusal.
	diffRunCmp(t, &tally, "MarshalJSON value receiver that fails", "string", derrjv_string("s"))
	diffRunCmp(t, &tally, "MarshalJSON value receiver that fails", "int", derrjv_int(7))
	diffRunCmp(t, &tally, "MarshalJSON pointer receiver that fails", "string", derrjp_string("s"))
	diffRunCmp(t, &tally, "MarshalText value receiver that fails", "string", derrtv_string("s"))
	diffRunCmp(t, &tally, "MarshalText value receiver that fails", "int", derrtv_int(7))
	diffRunCmp(t, &tally, "MarshalText pointer receiver that fails", "string", derrtp_string("s"))

	diffCheckDeclaredAreLive(t)
	if !t.Failed() {
		t.Logf("%d differential cells: %d byte-identical to encoding/json, %d refused by both, %d declared divergences", tally.cells, tally.agreed, tally.bothFail, tally.declared)
	}
}

// The two struct-tag hooks. A tag lives on a field, so the position is a
// struct field and the axis that matters is the kind: encoding/json applies
// `,string` to the string, integer, unsigned, float and bool kinds and ignores
// it everywhere else, and this library must ignore it in the same places.
func TestTheDifferentialTagMatrix(t *testing.T) {
	var tally diffTally

	diffOne(t, &tally, ",string", "bool", diffCell{"a struct field", diffStringTag[dp_bool]{dp_bool(true)}})
	diffOne(t, &tally, ",string", "int", diffCell{"a struct field", diffStringTag[dp_int]{dp_int(7)}})
	diffOne(t, &tally, ",string", "int8", diffCell{"a struct field", diffStringTag[dp_int8]{dp_int8(7)}})
	diffOne(t, &tally, ",string", "int16", diffCell{"a struct field", diffStringTag[dp_int16]{dp_int16(7)}})
	diffOne(t, &tally, ",string", "int32", diffCell{"a struct field", diffStringTag[dp_int32]{dp_int32(7)}})
	diffOne(t, &tally, ",string", "int64", diffCell{"a struct field", diffStringTag[dp_int64]{dp_int64(7)}})
	diffOne(t, &tally, ",string", "uint", diffCell{"a struct field", diffStringTag[dp_uint]{dp_uint(7)}})
	diffOne(t, &tally, ",string", "uint8", diffCell{"a struct field", diffStringTag[dp_uint8]{dp_uint8(7)}})
	diffOne(t, &tally, ",string", "uint16", diffCell{"a struct field", diffStringTag[dp_uint16]{dp_uint16(7)}})
	diffOne(t, &tally, ",string", "uint32", diffCell{"a struct field", diffStringTag[dp_uint32]{dp_uint32(7)}})
	diffOne(t, &tally, ",string", "uint64", diffCell{"a struct field", diffStringTag[dp_uint64]{dp_uint64(7)}})
	diffOne(t, &tally, ",string", "uintptr", diffCell{"a struct field", diffStringTag[dp_uintptr]{dp_uintptr(7)}})
	diffOne(t, &tally, ",string", "float32", diffCell{"a struct field", diffStringTag[dp_float32]{dp_float32(1.5)}})
	diffOne(t, &tally, ",string", "float64", diffCell{"a struct field", diffStringTag[dp_float64]{dp_float64(1.5)}})
	diffOne(t, &tally, ",string", "complex64", diffCell{"a struct field", diffStringTag[dp_complex64]{dp_complex64(1 + 2i)}})
	diffOne(t, &tally, ",string", "complex128", diffCell{"a struct field", diffStringTag[dp_complex128]{dp_complex128(1 + 2i)}})
	diffOne(t, &tally, ",string", "array", diffCell{"a struct field", diffStringTag[dp_array]{dp_array{1, 2}}})
	diffOne(t, &tally, ",string", "chan", diffCell{"a struct field", diffStringTag[dp_chan]{dp_chan(nil)}})
	diffOne(t, &tally, ",string", "func", diffCell{"a struct field", diffStringTag[dp_func]{dp_func(nil)}})
	diffOne(t, &tally, ",string", "map", diffCell{"a struct field", diffStringTag[dp_map]{dp_map{"a": 1}}})
	diffOne(t, &tally, ",string", "pointer", diffCell{"a struct field", diffStringTag[dp_pointer]{dp_pointer(nil)}})
	diffOne(t, &tally, ",string", "slice", diffCell{"a struct field", diffStringTag[dp_slice]{dp_slice{1, 2}}})
	diffOne(t, &tally, ",string", "string", diffCell{"a struct field", diffStringTag[dp_string]{dp_string("s")}})
	diffOne(t, &tally, ",string", "struct", diffCell{"a struct field", diffStringTag[dp_struct]{dp_struct{7}}})
	diffOne(t, &tally, ",string", "unsafepointer", diffCell{"a struct field", diffStringTag[dp_unsafepointer]{dp_unsafepointer(nil)}})

	diffOne(t, &tally, "omitempty", "bool", diffCell{"a struct field", diffOmitTag[dp_bool]{dp_bool(true)}})
	diffOne(t, &tally, "omitempty", "int", diffCell{"a struct field", diffOmitTag[dp_int]{dp_int(7)}})
	diffOne(t, &tally, "omitempty", "int8", diffCell{"a struct field", diffOmitTag[dp_int8]{dp_int8(7)}})
	diffOne(t, &tally, "omitempty", "int16", diffCell{"a struct field", diffOmitTag[dp_int16]{dp_int16(7)}})
	diffOne(t, &tally, "omitempty", "int32", diffCell{"a struct field", diffOmitTag[dp_int32]{dp_int32(7)}})
	diffOne(t, &tally, "omitempty", "int64", diffCell{"a struct field", diffOmitTag[dp_int64]{dp_int64(7)}})
	diffOne(t, &tally, "omitempty", "uint", diffCell{"a struct field", diffOmitTag[dp_uint]{dp_uint(7)}})
	diffOne(t, &tally, "omitempty", "uint8", diffCell{"a struct field", diffOmitTag[dp_uint8]{dp_uint8(7)}})
	diffOne(t, &tally, "omitempty", "uint16", diffCell{"a struct field", diffOmitTag[dp_uint16]{dp_uint16(7)}})
	diffOne(t, &tally, "omitempty", "uint32", diffCell{"a struct field", diffOmitTag[dp_uint32]{dp_uint32(7)}})
	diffOne(t, &tally, "omitempty", "uint64", diffCell{"a struct field", diffOmitTag[dp_uint64]{dp_uint64(7)}})
	diffOne(t, &tally, "omitempty", "uintptr", diffCell{"a struct field", diffOmitTag[dp_uintptr]{dp_uintptr(7)}})
	diffOne(t, &tally, "omitempty", "float32", diffCell{"a struct field", diffOmitTag[dp_float32]{dp_float32(1.5)}})
	diffOne(t, &tally, "omitempty", "float64", diffCell{"a struct field", diffOmitTag[dp_float64]{dp_float64(1.5)}})
	diffOne(t, &tally, "omitempty", "complex64", diffCell{"a struct field", diffOmitTag[dp_complex64]{dp_complex64(1 + 2i)}})
	diffOne(t, &tally, "omitempty", "complex128", diffCell{"a struct field", diffOmitTag[dp_complex128]{dp_complex128(1 + 2i)}})
	diffOne(t, &tally, "omitempty", "array", diffCell{"a struct field", diffOmitTag[dp_array]{dp_array{1, 2}}})
	diffOne(t, &tally, "omitempty", "chan", diffCell{"a struct field", diffOmitTag[dp_chan]{dp_chan(nil)}})
	diffOne(t, &tally, "omitempty", "func", diffCell{"a struct field", diffOmitTag[dp_func]{dp_func(nil)}})
	diffOne(t, &tally, "omitempty", "map", diffCell{"a struct field", diffOmitTag[dp_map]{dp_map{"a": 1}}})
	diffOne(t, &tally, "omitempty", "pointer", diffCell{"a struct field", diffOmitTag[dp_pointer]{dp_pointer(nil)}})
	diffOne(t, &tally, "omitempty", "slice", diffCell{"a struct field", diffOmitTag[dp_slice]{dp_slice{1, 2}}})
	diffOne(t, &tally, "omitempty", "string", diffCell{"a struct field", diffOmitTag[dp_string]{dp_string("s")}})
	diffOne(t, &tally, "omitempty", "struct", diffCell{"a struct field", diffOmitTag[dp_struct]{dp_struct{7}}})
	diffOne(t, &tally, "omitempty", "unsafepointer", diffCell{"a struct field", diffOmitTag[dp_unsafepointer]{dp_unsafepointer(nil)}})

	// THE TAG HOOKS CROSSED WITH THE MARSHALER HOOKS, which is the cell
	// beside the cell. encoding/json routes a field whose type decides its
	// own representation to marshalerEncoder or textMarshalerEncoder, and
	// neither reads opts.quoted -- so `,string` is IGNORED there, and this
	// library wrapped the method's output in a JSON string until entry 90 §8.
	diffOne(t, &tally, ",string + MarshalJSON value receiver", "bool", diffCell{"a struct field", diffStringTag[dmjv_bool]{dmjv_bool(true)}})
	diffOne(t, &tally, ",string + MarshalJSON value receiver", "int", diffCell{"a struct field", diffStringTag[dmjv_int]{dmjv_int(7)}})
	diffOne(t, &tally, ",string + MarshalJSON value receiver", "int8", diffCell{"a struct field", diffStringTag[dmjv_int8]{dmjv_int8(7)}})
	diffOne(t, &tally, ",string + MarshalJSON value receiver", "int16", diffCell{"a struct field", diffStringTag[dmjv_int16]{dmjv_int16(7)}})
	diffOne(t, &tally, ",string + MarshalJSON value receiver", "int32", diffCell{"a struct field", diffStringTag[dmjv_int32]{dmjv_int32(7)}})
	diffOne(t, &tally, ",string + MarshalJSON value receiver", "int64", diffCell{"a struct field", diffStringTag[dmjv_int64]{dmjv_int64(7)}})
	diffOne(t, &tally, ",string + MarshalJSON value receiver", "uint", diffCell{"a struct field", diffStringTag[dmjv_uint]{dmjv_uint(7)}})
	diffOne(t, &tally, ",string + MarshalJSON value receiver", "uint8", diffCell{"a struct field", diffStringTag[dmjv_uint8]{dmjv_uint8(7)}})
	diffOne(t, &tally, ",string + MarshalJSON value receiver", "uint16", diffCell{"a struct field", diffStringTag[dmjv_uint16]{dmjv_uint16(7)}})
	diffOne(t, &tally, ",string + MarshalJSON value receiver", "uint32", diffCell{"a struct field", diffStringTag[dmjv_uint32]{dmjv_uint32(7)}})
	diffOne(t, &tally, ",string + MarshalJSON value receiver", "uint64", diffCell{"a struct field", diffStringTag[dmjv_uint64]{dmjv_uint64(7)}})
	diffOne(t, &tally, ",string + MarshalJSON value receiver", "uintptr", diffCell{"a struct field", diffStringTag[dmjv_uintptr]{dmjv_uintptr(7)}})
	diffOne(t, &tally, ",string + MarshalJSON value receiver", "float32", diffCell{"a struct field", diffStringTag[dmjv_float32]{dmjv_float32(1.5)}})
	diffOne(t, &tally, ",string + MarshalJSON value receiver", "float64", diffCell{"a struct field", diffStringTag[dmjv_float64]{dmjv_float64(1.5)}})
	diffOne(t, &tally, ",string + MarshalJSON value receiver", "complex64", diffCell{"a struct field", diffStringTag[dmjv_complex64]{dmjv_complex64(1 + 2i)}})
	diffOne(t, &tally, ",string + MarshalJSON value receiver", "complex128", diffCell{"a struct field", diffStringTag[dmjv_complex128]{dmjv_complex128(1 + 2i)}})
	diffOne(t, &tally, ",string + MarshalJSON value receiver", "array", diffCell{"a struct field", diffStringTag[dmjv_array]{dmjv_array{1, 2}}})
	diffOne(t, &tally, ",string + MarshalJSON value receiver", "chan", diffCell{"a struct field", diffStringTag[dmjv_chan]{dmjv_chan(nil)}})
	diffOne(t, &tally, ",string + MarshalJSON value receiver", "func", diffCell{"a struct field", diffStringTag[dmjv_func]{dmjv_func(nil)}})
	diffOne(t, &tally, ",string + MarshalJSON value receiver", "map", diffCell{"a struct field", diffStringTag[dmjv_map]{dmjv_map{"a": 1}}})
	diffOne(t, &tally, ",string + MarshalJSON value receiver", "slice", diffCell{"a struct field", diffStringTag[dmjv_slice]{dmjv_slice{1, 2}}})
	diffOne(t, &tally, ",string + MarshalJSON value receiver", "string", diffCell{"a struct field", diffStringTag[dmjv_string]{dmjv_string("s")}})
	diffOne(t, &tally, ",string + MarshalJSON value receiver", "struct", diffCell{"a struct field", diffStringTag[dmjv_struct]{dmjv_struct{7}}})
	diffOne(t, &tally, "omitempty + MarshalJSON value receiver", "bool", diffCell{"a struct field", diffOmitTag[dmjv_bool]{dmjv_bool(true)}})
	diffOne(t, &tally, "omitempty + MarshalJSON value receiver", "int", diffCell{"a struct field", diffOmitTag[dmjv_int]{dmjv_int(7)}})
	diffOne(t, &tally, "omitempty + MarshalJSON value receiver", "int8", diffCell{"a struct field", diffOmitTag[dmjv_int8]{dmjv_int8(7)}})
	diffOne(t, &tally, "omitempty + MarshalJSON value receiver", "int16", diffCell{"a struct field", diffOmitTag[dmjv_int16]{dmjv_int16(7)}})
	diffOne(t, &tally, "omitempty + MarshalJSON value receiver", "int32", diffCell{"a struct field", diffOmitTag[dmjv_int32]{dmjv_int32(7)}})
	diffOne(t, &tally, "omitempty + MarshalJSON value receiver", "int64", diffCell{"a struct field", diffOmitTag[dmjv_int64]{dmjv_int64(7)}})
	diffOne(t, &tally, "omitempty + MarshalJSON value receiver", "uint", diffCell{"a struct field", diffOmitTag[dmjv_uint]{dmjv_uint(7)}})
	diffOne(t, &tally, "omitempty + MarshalJSON value receiver", "uint8", diffCell{"a struct field", diffOmitTag[dmjv_uint8]{dmjv_uint8(7)}})
	diffOne(t, &tally, "omitempty + MarshalJSON value receiver", "uint16", diffCell{"a struct field", diffOmitTag[dmjv_uint16]{dmjv_uint16(7)}})
	diffOne(t, &tally, "omitempty + MarshalJSON value receiver", "uint32", diffCell{"a struct field", diffOmitTag[dmjv_uint32]{dmjv_uint32(7)}})
	diffOne(t, &tally, "omitempty + MarshalJSON value receiver", "uint64", diffCell{"a struct field", diffOmitTag[dmjv_uint64]{dmjv_uint64(7)}})
	diffOne(t, &tally, "omitempty + MarshalJSON value receiver", "uintptr", diffCell{"a struct field", diffOmitTag[dmjv_uintptr]{dmjv_uintptr(7)}})
	diffOne(t, &tally, "omitempty + MarshalJSON value receiver", "float32", diffCell{"a struct field", diffOmitTag[dmjv_float32]{dmjv_float32(1.5)}})
	diffOne(t, &tally, "omitempty + MarshalJSON value receiver", "float64", diffCell{"a struct field", diffOmitTag[dmjv_float64]{dmjv_float64(1.5)}})
	diffOne(t, &tally, "omitempty + MarshalJSON value receiver", "complex64", diffCell{"a struct field", diffOmitTag[dmjv_complex64]{dmjv_complex64(1 + 2i)}})
	diffOne(t, &tally, "omitempty + MarshalJSON value receiver", "complex128", diffCell{"a struct field", diffOmitTag[dmjv_complex128]{dmjv_complex128(1 + 2i)}})
	diffOne(t, &tally, "omitempty + MarshalJSON value receiver", "array", diffCell{"a struct field", diffOmitTag[dmjv_array]{dmjv_array{1, 2}}})
	diffOne(t, &tally, "omitempty + MarshalJSON value receiver", "chan", diffCell{"a struct field", diffOmitTag[dmjv_chan]{dmjv_chan(nil)}})
	diffOne(t, &tally, "omitempty + MarshalJSON value receiver", "func", diffCell{"a struct field", diffOmitTag[dmjv_func]{dmjv_func(nil)}})
	diffOne(t, &tally, "omitempty + MarshalJSON value receiver", "map", diffCell{"a struct field", diffOmitTag[dmjv_map]{dmjv_map{"a": 1}}})
	diffOne(t, &tally, "omitempty + MarshalJSON value receiver", "slice", diffCell{"a struct field", diffOmitTag[dmjv_slice]{dmjv_slice{1, 2}}})
	diffOne(t, &tally, "omitempty + MarshalJSON value receiver", "string", diffCell{"a struct field", diffOmitTag[dmjv_string]{dmjv_string("s")}})
	diffOne(t, &tally, "omitempty + MarshalJSON value receiver", "struct", diffCell{"a struct field", diffOmitTag[dmjv_struct]{dmjv_struct{7}}})

	diffOne(t, &tally, ",string + MarshalJSON pointer receiver", "bool", diffCell{"a struct field", diffStringTag[dmjp_bool]{dmjp_bool(true)}})
	diffOne(t, &tally, ",string + MarshalJSON pointer receiver", "int", diffCell{"a struct field", diffStringTag[dmjp_int]{dmjp_int(7)}})
	diffOne(t, &tally, ",string + MarshalJSON pointer receiver", "int8", diffCell{"a struct field", diffStringTag[dmjp_int8]{dmjp_int8(7)}})
	diffOne(t, &tally, ",string + MarshalJSON pointer receiver", "int16", diffCell{"a struct field", diffStringTag[dmjp_int16]{dmjp_int16(7)}})
	diffOne(t, &tally, ",string + MarshalJSON pointer receiver", "int32", diffCell{"a struct field", diffStringTag[dmjp_int32]{dmjp_int32(7)}})
	diffOne(t, &tally, ",string + MarshalJSON pointer receiver", "int64", diffCell{"a struct field", diffStringTag[dmjp_int64]{dmjp_int64(7)}})
	diffOne(t, &tally, ",string + MarshalJSON pointer receiver", "uint", diffCell{"a struct field", diffStringTag[dmjp_uint]{dmjp_uint(7)}})
	diffOne(t, &tally, ",string + MarshalJSON pointer receiver", "uint8", diffCell{"a struct field", diffStringTag[dmjp_uint8]{dmjp_uint8(7)}})
	diffOne(t, &tally, ",string + MarshalJSON pointer receiver", "uint16", diffCell{"a struct field", diffStringTag[dmjp_uint16]{dmjp_uint16(7)}})
	diffOne(t, &tally, ",string + MarshalJSON pointer receiver", "uint32", diffCell{"a struct field", diffStringTag[dmjp_uint32]{dmjp_uint32(7)}})
	diffOne(t, &tally, ",string + MarshalJSON pointer receiver", "uint64", diffCell{"a struct field", diffStringTag[dmjp_uint64]{dmjp_uint64(7)}})
	diffOne(t, &tally, ",string + MarshalJSON pointer receiver", "uintptr", diffCell{"a struct field", diffStringTag[dmjp_uintptr]{dmjp_uintptr(7)}})
	diffOne(t, &tally, ",string + MarshalJSON pointer receiver", "float32", diffCell{"a struct field", diffStringTag[dmjp_float32]{dmjp_float32(1.5)}})
	diffOne(t, &tally, ",string + MarshalJSON pointer receiver", "float64", diffCell{"a struct field", diffStringTag[dmjp_float64]{dmjp_float64(1.5)}})
	diffOne(t, &tally, ",string + MarshalJSON pointer receiver", "complex64", diffCell{"a struct field", diffStringTag[dmjp_complex64]{dmjp_complex64(1 + 2i)}})
	diffOne(t, &tally, ",string + MarshalJSON pointer receiver", "complex128", diffCell{"a struct field", diffStringTag[dmjp_complex128]{dmjp_complex128(1 + 2i)}})
	diffOne(t, &tally, ",string + MarshalJSON pointer receiver", "array", diffCell{"a struct field", diffStringTag[dmjp_array]{dmjp_array{1, 2}}})
	diffOne(t, &tally, ",string + MarshalJSON pointer receiver", "chan", diffCell{"a struct field", diffStringTag[dmjp_chan]{dmjp_chan(nil)}})
	diffOne(t, &tally, ",string + MarshalJSON pointer receiver", "func", diffCell{"a struct field", diffStringTag[dmjp_func]{dmjp_func(nil)}})
	diffOne(t, &tally, ",string + MarshalJSON pointer receiver", "map", diffCell{"a struct field", diffStringTag[dmjp_map]{dmjp_map{"a": 1}}})
	diffOne(t, &tally, ",string + MarshalJSON pointer receiver", "slice", diffCell{"a struct field", diffStringTag[dmjp_slice]{dmjp_slice{1, 2}}})
	diffOne(t, &tally, ",string + MarshalJSON pointer receiver", "string", diffCell{"a struct field", diffStringTag[dmjp_string]{dmjp_string("s")}})
	diffOne(t, &tally, ",string + MarshalJSON pointer receiver", "struct", diffCell{"a struct field", diffStringTag[dmjp_struct]{dmjp_struct{7}}})
	diffOne(t, &tally, "omitempty + MarshalJSON pointer receiver", "bool", diffCell{"a struct field", diffOmitTag[dmjp_bool]{dmjp_bool(true)}})
	diffOne(t, &tally, "omitempty + MarshalJSON pointer receiver", "int", diffCell{"a struct field", diffOmitTag[dmjp_int]{dmjp_int(7)}})
	diffOne(t, &tally, "omitempty + MarshalJSON pointer receiver", "int8", diffCell{"a struct field", diffOmitTag[dmjp_int8]{dmjp_int8(7)}})
	diffOne(t, &tally, "omitempty + MarshalJSON pointer receiver", "int16", diffCell{"a struct field", diffOmitTag[dmjp_int16]{dmjp_int16(7)}})
	diffOne(t, &tally, "omitempty + MarshalJSON pointer receiver", "int32", diffCell{"a struct field", diffOmitTag[dmjp_int32]{dmjp_int32(7)}})
	diffOne(t, &tally, "omitempty + MarshalJSON pointer receiver", "int64", diffCell{"a struct field", diffOmitTag[dmjp_int64]{dmjp_int64(7)}})
	diffOne(t, &tally, "omitempty + MarshalJSON pointer receiver", "uint", diffCell{"a struct field", diffOmitTag[dmjp_uint]{dmjp_uint(7)}})
	diffOne(t, &tally, "omitempty + MarshalJSON pointer receiver", "uint8", diffCell{"a struct field", diffOmitTag[dmjp_uint8]{dmjp_uint8(7)}})
	diffOne(t, &tally, "omitempty + MarshalJSON pointer receiver", "uint16", diffCell{"a struct field", diffOmitTag[dmjp_uint16]{dmjp_uint16(7)}})
	diffOne(t, &tally, "omitempty + MarshalJSON pointer receiver", "uint32", diffCell{"a struct field", diffOmitTag[dmjp_uint32]{dmjp_uint32(7)}})
	diffOne(t, &tally, "omitempty + MarshalJSON pointer receiver", "uint64", diffCell{"a struct field", diffOmitTag[dmjp_uint64]{dmjp_uint64(7)}})
	diffOne(t, &tally, "omitempty + MarshalJSON pointer receiver", "uintptr", diffCell{"a struct field", diffOmitTag[dmjp_uintptr]{dmjp_uintptr(7)}})
	diffOne(t, &tally, "omitempty + MarshalJSON pointer receiver", "float32", diffCell{"a struct field", diffOmitTag[dmjp_float32]{dmjp_float32(1.5)}})
	diffOne(t, &tally, "omitempty + MarshalJSON pointer receiver", "float64", diffCell{"a struct field", diffOmitTag[dmjp_float64]{dmjp_float64(1.5)}})
	diffOne(t, &tally, "omitempty + MarshalJSON pointer receiver", "complex64", diffCell{"a struct field", diffOmitTag[dmjp_complex64]{dmjp_complex64(1 + 2i)}})
	diffOne(t, &tally, "omitempty + MarshalJSON pointer receiver", "complex128", diffCell{"a struct field", diffOmitTag[dmjp_complex128]{dmjp_complex128(1 + 2i)}})
	diffOne(t, &tally, "omitempty + MarshalJSON pointer receiver", "array", diffCell{"a struct field", diffOmitTag[dmjp_array]{dmjp_array{1, 2}}})
	diffOne(t, &tally, "omitempty + MarshalJSON pointer receiver", "chan", diffCell{"a struct field", diffOmitTag[dmjp_chan]{dmjp_chan(nil)}})
	diffOne(t, &tally, "omitempty + MarshalJSON pointer receiver", "func", diffCell{"a struct field", diffOmitTag[dmjp_func]{dmjp_func(nil)}})
	diffOne(t, &tally, "omitempty + MarshalJSON pointer receiver", "map", diffCell{"a struct field", diffOmitTag[dmjp_map]{dmjp_map{"a": 1}}})
	diffOne(t, &tally, "omitempty + MarshalJSON pointer receiver", "slice", diffCell{"a struct field", diffOmitTag[dmjp_slice]{dmjp_slice{1, 2}}})
	diffOne(t, &tally, "omitempty + MarshalJSON pointer receiver", "string", diffCell{"a struct field", diffOmitTag[dmjp_string]{dmjp_string("s")}})
	diffOne(t, &tally, "omitempty + MarshalJSON pointer receiver", "struct", diffCell{"a struct field", diffOmitTag[dmjp_struct]{dmjp_struct{7}}})

	diffOne(t, &tally, ",string + MarshalText value receiver", "bool", diffCell{"a struct field", diffStringTag[dtmv_bool]{dtmv_bool(true)}})
	diffOne(t, &tally, ",string + MarshalText value receiver", "int", diffCell{"a struct field", diffStringTag[dtmv_int]{dtmv_int(7)}})
	diffOne(t, &tally, ",string + MarshalText value receiver", "int8", diffCell{"a struct field", diffStringTag[dtmv_int8]{dtmv_int8(7)}})
	diffOne(t, &tally, ",string + MarshalText value receiver", "int16", diffCell{"a struct field", diffStringTag[dtmv_int16]{dtmv_int16(7)}})
	diffOne(t, &tally, ",string + MarshalText value receiver", "int32", diffCell{"a struct field", diffStringTag[dtmv_int32]{dtmv_int32(7)}})
	diffOne(t, &tally, ",string + MarshalText value receiver", "int64", diffCell{"a struct field", diffStringTag[dtmv_int64]{dtmv_int64(7)}})
	diffOne(t, &tally, ",string + MarshalText value receiver", "uint", diffCell{"a struct field", diffStringTag[dtmv_uint]{dtmv_uint(7)}})
	diffOne(t, &tally, ",string + MarshalText value receiver", "uint8", diffCell{"a struct field", diffStringTag[dtmv_uint8]{dtmv_uint8(7)}})
	diffOne(t, &tally, ",string + MarshalText value receiver", "uint16", diffCell{"a struct field", diffStringTag[dtmv_uint16]{dtmv_uint16(7)}})
	diffOne(t, &tally, ",string + MarshalText value receiver", "uint32", diffCell{"a struct field", diffStringTag[dtmv_uint32]{dtmv_uint32(7)}})
	diffOne(t, &tally, ",string + MarshalText value receiver", "uint64", diffCell{"a struct field", diffStringTag[dtmv_uint64]{dtmv_uint64(7)}})
	diffOne(t, &tally, ",string + MarshalText value receiver", "uintptr", diffCell{"a struct field", diffStringTag[dtmv_uintptr]{dtmv_uintptr(7)}})
	diffOne(t, &tally, ",string + MarshalText value receiver", "float32", diffCell{"a struct field", diffStringTag[dtmv_float32]{dtmv_float32(1.5)}})
	diffOne(t, &tally, ",string + MarshalText value receiver", "float64", diffCell{"a struct field", diffStringTag[dtmv_float64]{dtmv_float64(1.5)}})
	diffOne(t, &tally, ",string + MarshalText value receiver", "complex64", diffCell{"a struct field", diffStringTag[dtmv_complex64]{dtmv_complex64(1 + 2i)}})
	diffOne(t, &tally, ",string + MarshalText value receiver", "complex128", diffCell{"a struct field", diffStringTag[dtmv_complex128]{dtmv_complex128(1 + 2i)}})
	diffOne(t, &tally, ",string + MarshalText value receiver", "array", diffCell{"a struct field", diffStringTag[dtmv_array]{dtmv_array{1, 2}}})
	diffOne(t, &tally, ",string + MarshalText value receiver", "chan", diffCell{"a struct field", diffStringTag[dtmv_chan]{dtmv_chan(nil)}})
	diffOne(t, &tally, ",string + MarshalText value receiver", "func", diffCell{"a struct field", diffStringTag[dtmv_func]{dtmv_func(nil)}})
	diffOne(t, &tally, ",string + MarshalText value receiver", "map", diffCell{"a struct field", diffStringTag[dtmv_map]{dtmv_map{"a": 1}}})
	diffOne(t, &tally, ",string + MarshalText value receiver", "slice", diffCell{"a struct field", diffStringTag[dtmv_slice]{dtmv_slice{1, 2}}})
	diffOne(t, &tally, ",string + MarshalText value receiver", "string", diffCell{"a struct field", diffStringTag[dtmv_string]{dtmv_string("s")}})
	diffOne(t, &tally, ",string + MarshalText value receiver", "struct", diffCell{"a struct field", diffStringTag[dtmv_struct]{dtmv_struct{7}}})
	diffOne(t, &tally, "omitempty + MarshalText value receiver", "bool", diffCell{"a struct field", diffOmitTag[dtmv_bool]{dtmv_bool(true)}})
	diffOne(t, &tally, "omitempty + MarshalText value receiver", "int", diffCell{"a struct field", diffOmitTag[dtmv_int]{dtmv_int(7)}})
	diffOne(t, &tally, "omitempty + MarshalText value receiver", "int8", diffCell{"a struct field", diffOmitTag[dtmv_int8]{dtmv_int8(7)}})
	diffOne(t, &tally, "omitempty + MarshalText value receiver", "int16", diffCell{"a struct field", diffOmitTag[dtmv_int16]{dtmv_int16(7)}})
	diffOne(t, &tally, "omitempty + MarshalText value receiver", "int32", diffCell{"a struct field", diffOmitTag[dtmv_int32]{dtmv_int32(7)}})
	diffOne(t, &tally, "omitempty + MarshalText value receiver", "int64", diffCell{"a struct field", diffOmitTag[dtmv_int64]{dtmv_int64(7)}})
	diffOne(t, &tally, "omitempty + MarshalText value receiver", "uint", diffCell{"a struct field", diffOmitTag[dtmv_uint]{dtmv_uint(7)}})
	diffOne(t, &tally, "omitempty + MarshalText value receiver", "uint8", diffCell{"a struct field", diffOmitTag[dtmv_uint8]{dtmv_uint8(7)}})
	diffOne(t, &tally, "omitempty + MarshalText value receiver", "uint16", diffCell{"a struct field", diffOmitTag[dtmv_uint16]{dtmv_uint16(7)}})
	diffOne(t, &tally, "omitempty + MarshalText value receiver", "uint32", diffCell{"a struct field", diffOmitTag[dtmv_uint32]{dtmv_uint32(7)}})
	diffOne(t, &tally, "omitempty + MarshalText value receiver", "uint64", diffCell{"a struct field", diffOmitTag[dtmv_uint64]{dtmv_uint64(7)}})
	diffOne(t, &tally, "omitempty + MarshalText value receiver", "uintptr", diffCell{"a struct field", diffOmitTag[dtmv_uintptr]{dtmv_uintptr(7)}})
	diffOne(t, &tally, "omitempty + MarshalText value receiver", "float32", diffCell{"a struct field", diffOmitTag[dtmv_float32]{dtmv_float32(1.5)}})
	diffOne(t, &tally, "omitempty + MarshalText value receiver", "float64", diffCell{"a struct field", diffOmitTag[dtmv_float64]{dtmv_float64(1.5)}})
	diffOne(t, &tally, "omitempty + MarshalText value receiver", "complex64", diffCell{"a struct field", diffOmitTag[dtmv_complex64]{dtmv_complex64(1 + 2i)}})
	diffOne(t, &tally, "omitempty + MarshalText value receiver", "complex128", diffCell{"a struct field", diffOmitTag[dtmv_complex128]{dtmv_complex128(1 + 2i)}})
	diffOne(t, &tally, "omitempty + MarshalText value receiver", "array", diffCell{"a struct field", diffOmitTag[dtmv_array]{dtmv_array{1, 2}}})
	diffOne(t, &tally, "omitempty + MarshalText value receiver", "chan", diffCell{"a struct field", diffOmitTag[dtmv_chan]{dtmv_chan(nil)}})
	diffOne(t, &tally, "omitempty + MarshalText value receiver", "func", diffCell{"a struct field", diffOmitTag[dtmv_func]{dtmv_func(nil)}})
	diffOne(t, &tally, "omitempty + MarshalText value receiver", "map", diffCell{"a struct field", diffOmitTag[dtmv_map]{dtmv_map{"a": 1}}})
	diffOne(t, &tally, "omitempty + MarshalText value receiver", "slice", diffCell{"a struct field", diffOmitTag[dtmv_slice]{dtmv_slice{1, 2}}})
	diffOne(t, &tally, "omitempty + MarshalText value receiver", "string", diffCell{"a struct field", diffOmitTag[dtmv_string]{dtmv_string("s")}})
	diffOne(t, &tally, "omitempty + MarshalText value receiver", "struct", diffCell{"a struct field", diffOmitTag[dtmv_struct]{dtmv_struct{7}}})

	diffOne(t, &tally, ",string + MarshalText pointer receiver", "bool", diffCell{"a struct field", diffStringTag[dtmp_bool]{dtmp_bool(true)}})
	diffOne(t, &tally, ",string + MarshalText pointer receiver", "int", diffCell{"a struct field", diffStringTag[dtmp_int]{dtmp_int(7)}})
	diffOne(t, &tally, ",string + MarshalText pointer receiver", "int8", diffCell{"a struct field", diffStringTag[dtmp_int8]{dtmp_int8(7)}})
	diffOne(t, &tally, ",string + MarshalText pointer receiver", "int16", diffCell{"a struct field", diffStringTag[dtmp_int16]{dtmp_int16(7)}})
	diffOne(t, &tally, ",string + MarshalText pointer receiver", "int32", diffCell{"a struct field", diffStringTag[dtmp_int32]{dtmp_int32(7)}})
	diffOne(t, &tally, ",string + MarshalText pointer receiver", "int64", diffCell{"a struct field", diffStringTag[dtmp_int64]{dtmp_int64(7)}})
	diffOne(t, &tally, ",string + MarshalText pointer receiver", "uint", diffCell{"a struct field", diffStringTag[dtmp_uint]{dtmp_uint(7)}})
	diffOne(t, &tally, ",string + MarshalText pointer receiver", "uint8", diffCell{"a struct field", diffStringTag[dtmp_uint8]{dtmp_uint8(7)}})
	diffOne(t, &tally, ",string + MarshalText pointer receiver", "uint16", diffCell{"a struct field", diffStringTag[dtmp_uint16]{dtmp_uint16(7)}})
	diffOne(t, &tally, ",string + MarshalText pointer receiver", "uint32", diffCell{"a struct field", diffStringTag[dtmp_uint32]{dtmp_uint32(7)}})
	diffOne(t, &tally, ",string + MarshalText pointer receiver", "uint64", diffCell{"a struct field", diffStringTag[dtmp_uint64]{dtmp_uint64(7)}})
	diffOne(t, &tally, ",string + MarshalText pointer receiver", "uintptr", diffCell{"a struct field", diffStringTag[dtmp_uintptr]{dtmp_uintptr(7)}})
	diffOne(t, &tally, ",string + MarshalText pointer receiver", "float32", diffCell{"a struct field", diffStringTag[dtmp_float32]{dtmp_float32(1.5)}})
	diffOne(t, &tally, ",string + MarshalText pointer receiver", "float64", diffCell{"a struct field", diffStringTag[dtmp_float64]{dtmp_float64(1.5)}})
	diffOne(t, &tally, ",string + MarshalText pointer receiver", "complex64", diffCell{"a struct field", diffStringTag[dtmp_complex64]{dtmp_complex64(1 + 2i)}})
	diffOne(t, &tally, ",string + MarshalText pointer receiver", "complex128", diffCell{"a struct field", diffStringTag[dtmp_complex128]{dtmp_complex128(1 + 2i)}})
	diffOne(t, &tally, ",string + MarshalText pointer receiver", "array", diffCell{"a struct field", diffStringTag[dtmp_array]{dtmp_array{1, 2}}})
	diffOne(t, &tally, ",string + MarshalText pointer receiver", "chan", diffCell{"a struct field", diffStringTag[dtmp_chan]{dtmp_chan(nil)}})
	diffOne(t, &tally, ",string + MarshalText pointer receiver", "func", diffCell{"a struct field", diffStringTag[dtmp_func]{dtmp_func(nil)}})
	diffOne(t, &tally, ",string + MarshalText pointer receiver", "map", diffCell{"a struct field", diffStringTag[dtmp_map]{dtmp_map{"a": 1}}})
	diffOne(t, &tally, ",string + MarshalText pointer receiver", "slice", diffCell{"a struct field", diffStringTag[dtmp_slice]{dtmp_slice{1, 2}}})
	diffOne(t, &tally, ",string + MarshalText pointer receiver", "string", diffCell{"a struct field", diffStringTag[dtmp_string]{dtmp_string("s")}})
	diffOne(t, &tally, ",string + MarshalText pointer receiver", "struct", diffCell{"a struct field", diffStringTag[dtmp_struct]{dtmp_struct{7}}})
	diffOne(t, &tally, "omitempty + MarshalText pointer receiver", "bool", diffCell{"a struct field", diffOmitTag[dtmp_bool]{dtmp_bool(true)}})
	diffOne(t, &tally, "omitempty + MarshalText pointer receiver", "int", diffCell{"a struct field", diffOmitTag[dtmp_int]{dtmp_int(7)}})
	diffOne(t, &tally, "omitempty + MarshalText pointer receiver", "int8", diffCell{"a struct field", diffOmitTag[dtmp_int8]{dtmp_int8(7)}})
	diffOne(t, &tally, "omitempty + MarshalText pointer receiver", "int16", diffCell{"a struct field", diffOmitTag[dtmp_int16]{dtmp_int16(7)}})
	diffOne(t, &tally, "omitempty + MarshalText pointer receiver", "int32", diffCell{"a struct field", diffOmitTag[dtmp_int32]{dtmp_int32(7)}})
	diffOne(t, &tally, "omitempty + MarshalText pointer receiver", "int64", diffCell{"a struct field", diffOmitTag[dtmp_int64]{dtmp_int64(7)}})
	diffOne(t, &tally, "omitempty + MarshalText pointer receiver", "uint", diffCell{"a struct field", diffOmitTag[dtmp_uint]{dtmp_uint(7)}})
	diffOne(t, &tally, "omitempty + MarshalText pointer receiver", "uint8", diffCell{"a struct field", diffOmitTag[dtmp_uint8]{dtmp_uint8(7)}})
	diffOne(t, &tally, "omitempty + MarshalText pointer receiver", "uint16", diffCell{"a struct field", diffOmitTag[dtmp_uint16]{dtmp_uint16(7)}})
	diffOne(t, &tally, "omitempty + MarshalText pointer receiver", "uint32", diffCell{"a struct field", diffOmitTag[dtmp_uint32]{dtmp_uint32(7)}})
	diffOne(t, &tally, "omitempty + MarshalText pointer receiver", "uint64", diffCell{"a struct field", diffOmitTag[dtmp_uint64]{dtmp_uint64(7)}})
	diffOne(t, &tally, "omitempty + MarshalText pointer receiver", "uintptr", diffCell{"a struct field", diffOmitTag[dtmp_uintptr]{dtmp_uintptr(7)}})
	diffOne(t, &tally, "omitempty + MarshalText pointer receiver", "float32", diffCell{"a struct field", diffOmitTag[dtmp_float32]{dtmp_float32(1.5)}})
	diffOne(t, &tally, "omitempty + MarshalText pointer receiver", "float64", diffCell{"a struct field", diffOmitTag[dtmp_float64]{dtmp_float64(1.5)}})
	diffOne(t, &tally, "omitempty + MarshalText pointer receiver", "complex64", diffCell{"a struct field", diffOmitTag[dtmp_complex64]{dtmp_complex64(1 + 2i)}})
	diffOne(t, &tally, "omitempty + MarshalText pointer receiver", "complex128", diffCell{"a struct field", diffOmitTag[dtmp_complex128]{dtmp_complex128(1 + 2i)}})
	diffOne(t, &tally, "omitempty + MarshalText pointer receiver", "array", diffCell{"a struct field", diffOmitTag[dtmp_array]{dtmp_array{1, 2}}})
	diffOne(t, &tally, "omitempty + MarshalText pointer receiver", "chan", diffCell{"a struct field", diffOmitTag[dtmp_chan]{dtmp_chan(nil)}})
	diffOne(t, &tally, "omitempty + MarshalText pointer receiver", "func", diffCell{"a struct field", diffOmitTag[dtmp_func]{dtmp_func(nil)}})
	diffOne(t, &tally, "omitempty + MarshalText pointer receiver", "map", diffCell{"a struct field", diffOmitTag[dtmp_map]{dtmp_map{"a": 1}}})
	diffOne(t, &tally, "omitempty + MarshalText pointer receiver", "slice", diffCell{"a struct field", diffOmitTag[dtmp_slice]{dtmp_slice{1, 2}}})
	diffOne(t, &tally, "omitempty + MarshalText pointer receiver", "string", diffCell{"a struct field", diffOmitTag[dtmp_string]{dtmp_string("s")}})
	diffOne(t, &tally, "omitempty + MarshalText pointer receiver", "struct", diffCell{"a struct field", diffOmitTag[dtmp_struct]{dtmp_struct{7}}})

	// THE POINTER SHAPES `,string` TURNS ON AND OFF. typeFields follows ONE
	// pointer and only an UNNAMED one, so a named pointer type and a **T are
	// not quoted at all, and a nil pointer writes a bare null because the
	// pointer encoder returns before the quoting one runs.
	sevenA := 7
	strA := "s"
	pA := &sevenA
	diffOne(t, &tally, ",string", "*int nil", diffCell{"a struct field", diffStringTag[*int]{}})
	diffOne(t, &tally, ",string", "*int", diffCell{"a struct field", diffStringTag[*int]{&sevenA}})
	diffOne(t, &tally, ",string", "**int", diffCell{"a struct field", diffStringTag[**int]{&pA}})
	diffOne(t, &tally, ",string", "*string", diffCell{"a struct field", diffStringTag[*string]{&strA}})
	diffOne(t, &tally, ",string", "named *int nil", diffCell{"a struct field", diffStringTag[dp_pointer]{}})
	diffOne(t, &tally, ",string", "named *int", diffCell{"a struct field", diffStringTag[dp_pointer]{&sevenA}})
	diffOne(t, &tally, ",string", "*[]int nil", diffCell{"a struct field", diffStringTag[*[]int]{}})
	diffOne(t, &tally, ",string", "*dmjv_string nil", diffCell{"a struct field", diffStringTag[*dmjv_string]{}})

	// The failing marshalers under both tags. `,string` is ignored by a type
	// that decides its own representation, so the method still runs and still
	// fails, and the error a caller sees must be the same one.
	diffOne(t, &tally, ",string + MarshalJSON value receiver that fails", "string", diffCell{"a struct field", diffStringTag[derrjv_string]{derrjv_string("s")}})
	diffOne(t, &tally, ",string + MarshalJSON value receiver that fails", "int", diffCell{"a struct field", diffStringTag[derrjv_int]{derrjv_int(7)}})
	diffOne(t, &tally, ",string + MarshalJSON pointer receiver that fails", "string", diffCell{"a struct field", diffStringTag[derrjp_string]{derrjp_string("s")}})
	diffOne(t, &tally, ",string + MarshalText value receiver that fails", "string", diffCell{"a struct field", diffStringTag[derrtv_string]{derrtv_string("s")}})
	diffOne(t, &tally, ",string + MarshalText value receiver that fails", "int", diffCell{"a struct field", diffStringTag[derrtv_int]{derrtv_int(7)}})
	diffOne(t, &tally, ",string + MarshalText pointer receiver that fails", "string", diffCell{"a struct field", diffStringTag[derrtp_string]{derrtp_string("s")}})
	diffOne(t, &tally, "omitempty + MarshalJSON value receiver that fails", "string", diffCell{"a struct field", diffOmitTag[derrjv_string]{derrjv_string("s")}})
	diffOne(t, &tally, "omitempty + MarshalJSON value receiver that fails", "int", diffCell{"a struct field", diffOmitTag[derrjv_int]{derrjv_int(7)}})
	diffOne(t, &tally, "omitempty + MarshalJSON pointer receiver that fails", "string", diffCell{"a struct field", diffOmitTag[derrjp_string]{derrjp_string("s")}})
	diffOne(t, &tally, "omitempty + MarshalText value receiver that fails", "string", diffCell{"a struct field", diffOmitTag[derrtv_string]{derrtv_string("s")}})
	diffOne(t, &tally, "omitempty + MarshalText value receiver that fails", "int", diffCell{"a struct field", diffOmitTag[derrtv_int]{derrtv_int(7)}})
	diffOne(t, &tally, "omitempty + MarshalText pointer receiver that fails", "string", diffCell{"a struct field", diffOmitTag[derrtp_string]{derrtp_string("s")}})

	// And the zero of every kind, which is the value omitempty is about.
	diffOne(t, &tally, "omitempty zero", "bool", diffCell{"a struct field", diffOmitTag[dp_bool]{}})
	diffOne(t, &tally, "omitempty zero", "int", diffCell{"a struct field", diffOmitTag[dp_int]{}})
	diffOne(t, &tally, "omitempty zero", "int8", diffCell{"a struct field", diffOmitTag[dp_int8]{}})
	diffOne(t, &tally, "omitempty zero", "int16", diffCell{"a struct field", diffOmitTag[dp_int16]{}})
	diffOne(t, &tally, "omitempty zero", "int32", diffCell{"a struct field", diffOmitTag[dp_int32]{}})
	diffOne(t, &tally, "omitempty zero", "int64", diffCell{"a struct field", diffOmitTag[dp_int64]{}})
	diffOne(t, &tally, "omitempty zero", "uint", diffCell{"a struct field", diffOmitTag[dp_uint]{}})
	diffOne(t, &tally, "omitempty zero", "uint8", diffCell{"a struct field", diffOmitTag[dp_uint8]{}})
	diffOne(t, &tally, "omitempty zero", "uint16", diffCell{"a struct field", diffOmitTag[dp_uint16]{}})
	diffOne(t, &tally, "omitempty zero", "uint32", diffCell{"a struct field", diffOmitTag[dp_uint32]{}})
	diffOne(t, &tally, "omitempty zero", "uint64", diffCell{"a struct field", diffOmitTag[dp_uint64]{}})
	diffOne(t, &tally, "omitempty zero", "uintptr", diffCell{"a struct field", diffOmitTag[dp_uintptr]{}})
	diffOne(t, &tally, "omitempty zero", "float32", diffCell{"a struct field", diffOmitTag[dp_float32]{}})
	diffOne(t, &tally, "omitempty zero", "float64", diffCell{"a struct field", diffOmitTag[dp_float64]{}})
	diffOne(t, &tally, "omitempty zero", "complex64", diffCell{"a struct field", diffOmitTag[dp_complex64]{}})
	diffOne(t, &tally, "omitempty zero", "complex128", diffCell{"a struct field", diffOmitTag[dp_complex128]{}})
	diffOne(t, &tally, "omitempty zero", "array", diffCell{"a struct field", diffOmitTag[dp_array]{}})
	diffOne(t, &tally, "omitempty zero", "chan", diffCell{"a struct field", diffOmitTag[dp_chan]{}})
	diffOne(t, &tally, "omitempty zero", "func", diffCell{"a struct field", diffOmitTag[dp_func]{}})
	diffOne(t, &tally, "omitempty zero", "map", diffCell{"a struct field", diffOmitTag[dp_map]{}})
	diffOne(t, &tally, "omitempty zero", "pointer", diffCell{"a struct field", diffOmitTag[dp_pointer]{}})
	diffOne(t, &tally, "omitempty zero", "slice", diffCell{"a struct field", diffOmitTag[dp_slice]{}})
	diffOne(t, &tally, "omitempty zero", "string", diffCell{"a struct field", diffOmitTag[dp_string]{}})
	diffOne(t, &tally, "omitempty zero", "struct", diffCell{"a struct field", diffOmitTag[dp_struct]{}})
	diffOne(t, &tally, "omitempty zero", "unsafepointer", diffCell{"a struct field", diffOmitTag[dp_unsafepointer]{}})

	if !t.Failed() {
		t.Logf("%d differential tag cells: %d byte-identical to encoding/json, %d refused by both, %d declared divergences", tally.cells, tally.agreed, tally.bothFail, tally.declared)
	}
}

// THE ONE HOOK encoding/json DOES NOT HAVE. RegisterEncoder is this library's
// own, so the oracle here is the registration itself: a sentinel the compiled
// encoder cannot produce, at every position the contract covers. A map KEY is
// deliberately NOT one of them -- a key is written by the map encoder out of
// the key's own text and no encoder for T is consulted -- and that is asserted
// here rather than left out, because a position left out is a position nobody
// can tell from a position that passes.
func TestTheDifferentialRegistrationMatrix(t *testing.T) {
	cells, keyCells := 0, 0
	// The map-key cells carry a tally because they now carry an ORACLE: what
	// encoding/json writes for that key, or the error it refuses with.
	var keyTally diffTally

	cells += diffRegPositions(t, "bool", dre_bool(true))
	cells += diffRegPositions(t, "int", dre_int(7))
	cells += diffRegPositions(t, "int8", dre_int8(7))
	cells += diffRegPositions(t, "int16", dre_int16(7))
	cells += diffRegPositions(t, "int32", dre_int32(7))
	cells += diffRegPositions(t, "int64", dre_int64(7))
	cells += diffRegPositions(t, "uint", dre_uint(7))
	cells += diffRegPositions(t, "uint8", dre_uint8(7))
	cells += diffRegPositions(t, "uint16", dre_uint16(7))
	cells += diffRegPositions(t, "uint32", dre_uint32(7))
	cells += diffRegPositions(t, "uint64", dre_uint64(7))
	cells += diffRegPositions(t, "uintptr", dre_uintptr(7))
	cells += diffRegPositions(t, "float32", dre_float32(1.5))
	cells += diffRegPositions(t, "float64", dre_float64(1.5))
	cells += diffRegPositions(t, "complex64", dre_complex64(1+2i))
	cells += diffRegPositions(t, "complex128", dre_complex128(1+2i))
	cells += diffRegPositions(t, "array", dre_array{1, 2})
	cells += diffRegPositions(t, "chan", dre_chan(nil))
	cells += diffRegPositions(t, "func", dre_func(nil))
	cells += diffRegPositions(t, "map", dre_map{"a": 1})
	cells += diffRegPositions(t, "pointer", dre_pointer(nil))
	cells += diffRegPositions(t, "slice", dre_slice{1, 2})
	cells += diffRegPositions(t, "string", dre_string("s"))
	cells += diffRegPositions(t, "struct", dre_struct{7})
	cells += diffRegPositions(t, "unsafepointer", dre_unsafepointer(nil))

	keyCells += diffRegNotAKey(t, &keyTally, "bool", dre_bool(true))
	keyCells += diffRegNotAKey(t, &keyTally, "int", dre_int(7))
	keyCells += diffRegNotAKey(t, &keyTally, "int8", dre_int8(7))
	keyCells += diffRegNotAKey(t, &keyTally, "int16", dre_int16(7))
	keyCells += diffRegNotAKey(t, &keyTally, "int32", dre_int32(7))
	keyCells += diffRegNotAKey(t, &keyTally, "int64", dre_int64(7))
	keyCells += diffRegNotAKey(t, &keyTally, "uint", dre_uint(7))
	keyCells += diffRegNotAKey(t, &keyTally, "uint8", dre_uint8(7))
	keyCells += diffRegNotAKey(t, &keyTally, "uint16", dre_uint16(7))
	keyCells += diffRegNotAKey(t, &keyTally, "uint32", dre_uint32(7))
	keyCells += diffRegNotAKey(t, &keyTally, "uint64", dre_uint64(7))
	keyCells += diffRegNotAKey(t, &keyTally, "uintptr", dre_uintptr(7))
	keyCells += diffRegNotAKey(t, &keyTally, "float32", dre_float32(1.5))
	keyCells += diffRegNotAKey(t, &keyTally, "float64", dre_float64(1.5))
	keyCells += diffRegNotAKey(t, &keyTally, "complex64", dre_complex64(1+2i))
	keyCells += diffRegNotAKey(t, &keyTally, "complex128", dre_complex128(1+2i))
	keyCells += diffRegNotAKey(t, &keyTally, "array", dre_array{1, 2})
	keyCells += diffRegNotAKey(t, &keyTally, "chan", dre_chan(nil))
	keyCells += diffRegNotAKey(t, &keyTally, "pointer", dre_pointer(nil))
	keyCells += diffRegNotAKey(t, &keyTally, "string", dre_string("s"))
	keyCells += diffRegNotAKey(t, &keyTally, "struct", dre_struct{7})
	keyCells += diffRegNotAKey(t, &keyTally, "unsafepointer", dre_unsafepointer(nil))

	diffCheckDeclaredAreLive(t)
	if !t.Failed() {
		t.Logf("%d registration cells reached the registered encoder; %d map-key cells did not, which is the contract, and each is compared against encoding/json: %d byte-identical and %d refused by both with the same message",
			cells, keyCells, keyTally.agreed, keyTally.bothFail)
	}
}

// diffRegPositions marshals one registered type at each of the seven positions
// and returns how many cells it checked.
func diffRegPositions[T any](t *testing.T, kind string, v T) int {
	t.Helper()
	n := 0
	for _, c := range diffPositions(v) {
		want := diffRegSentinel
		switch c.where {
		case "a struct field", "inside an interface":
			want = `{"F":` + diffRegSentinel + `}`
		case "a slice element", "an array element":
			want = `[` + diffRegSentinel + `]`
		case "a map value":
			want = `{"k":` + diffRegSentinel + `}`
		}
		n++
		got, err := Marshal(c.v)
		if err != nil {
			t.Errorf("registration, kind %s, at %s: %v", kind, c.where, err)
			continue
		}
		if string(got) != want {
			t.Errorf("registration, kind %s, at %s: Marshal wrote %s and the "+
				"registration says %s. The compiled encoder ran instead -- no "+
				"wrong byte anywhere, only a generated encoder quietly costing "+
				"what generating it was meant to save", kind, c.where, got, want)
		}
	}
	return n
}

// diffRegNotAKey asserts the eighth position is NOT covered: a registered
// encoder must not be used to write a map key, because a key is a string and
// the sentinel is a JSON value.
//
// AND IT ASSERTS WHAT HAPPENS INSTEAD, which is the half that was missing. It
// used to `return 1` the moment Marshal failed, and TEN of its twenty-two
// cells took that branch -- bool, float32, float64, complex64, complex128,
// array, chan, pointer, struct and unsafepointer, every key kind
// encoding/json refuses. Those ten counted themselves as checked and checked
// nothing: the map did not encode at all, and a sentinel cannot be found in
// output that does not exist. The summary line said all 22 "did not reach the
// registered encoder, which is the contract" while ten of them had not reached
// anything.
//
// encoding/json is the oracle for both outcomes: bytes when the key kind is
// one it writes, and the refusal itself when it is not. diffOne compares
// whichever came out, and the sentinel check runs on top of it -- the one
// assertion encoding/json cannot make, because it has no registration hook.
func diffRegNotAKey[T comparable](t *testing.T, tally *diffTally, kind string, v T) int {
	t.Helper()
	c := diffCell{"a map key", map[T]int{v: 1}}
	diffOne(t, tally, "RegisterEncoder", kind, c)
	if got, err := Marshal(c.v); err == nil &&
		strings.Contains(string(got), "differential-registration") {
		t.Errorf("registration, kind %s, at a map key: Marshal wrote %s. A map "+
			"key is written from the key's own text and no encoder for the key "+
			"type is consulted; RegisterEncoder's doc comment says so",
			kind, got)
	}
	return 1
}

// diffTypesAreOnePerKind holds the matrix to the SPACE it is a census of: the
// reflect.Kinds a value can have. A kind added to Go, or a kind dropped from
// the list above, is a hole in every hook at once.
func TestTheDifferentialMatrixCoversEveryKind(t *testing.T) {
	seen := map[reflect.Kind]bool{}
	for _, v := range []any{
		dp_bool(false), dp_int(0), dp_int8(0), dp_int16(0), dp_int32(0),
		dp_int64(0), dp_uint(0), dp_uint8(0), dp_uint16(0), dp_uint32(0),
		dp_uint64(0), dp_uintptr(0), dp_float32(0), dp_float64(0),
		dp_complex64(0), dp_complex128(0), dp_array{}, dp_chan(nil),
		dp_func(nil), dp_map(nil), dp_pointer(nil), dp_slice(nil),
		dp_string(""), dp_struct{}, dp_unsafepointer(nil),
	} {
		seen[reflect.TypeOf(v).Kind()] = true
	}
	// The interface kind cannot be handed to Marshal as its own static type,
	// so it is reached through a declared interface variable instead.
	seen[reflect.TypeOf(&[]diffMarshalerIface{nil}[0]).Elem().Kind()] = true

	var missing []string
	for k := reflect.Bool; k <= reflect.UnsafePointer; k++ {
		if !seen[k] {
			missing = append(missing, k.String())
		}
	}
	if len(missing) != 0 {
		t.Errorf("the differential matrix has no shape of kind %s. The matrix "+
			"is a census of reflect.Kind and the size column has to be "+
			"computed, not assumed: %d of %d kinds are covered",
			strings.Join(missing, ", "), len(seen), int(reflect.UnsafePointer))
	}
	if !t.Failed() {
		t.Logf("%d of %d marshallable reflect.Kinds carry a shape in the matrix",
			len(seen), int(reflect.UnsafePointer))
	}
}
