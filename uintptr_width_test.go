package simdjson

import (
	"encoding/json"
	"strconv"
	"testing"
	"unsafe"
)

// A uintptr is encoded at its own width, not at eight bytes.
//
// encodeUintFn handled Uint, Uint8, Uint16 and Uint32 explicitly and let
// Uintptr fall through to `*(*uint64)(p)`. A uintptr is the WORD size, so on a
// 64-bit build that fallback is accidentally right; on a 32-bit one it reads
// four bytes PAST the field and emits whatever follows it in the struct as part
// of the number. Not a truncation and not a wrong sign -- an out-of-bounds read
// whose output changes from run to run.
//
// It survived because the package could not be compiled for a 32-bit target at
// all: an untyped math.MaxUint32 in the struct-encoder compiler overflowed
// int, so `GOARCH=386 go build` failed before any test could run. The lane that
// would have caught this did not exist.
//
// This test runs on every architecture. On 64-bit it passes either way, which
// is the point: it is here so the 32-bit lane has something to fail on, and so
// a future reader can see that the two widths are meant to agree.
func TestUintptrIsEncodedAtItsOwnWidth(t *testing.T) {
	type withUintptr struct {
		// A field AFTER the uintptr, so an over-read has something to read.
		// Without it the bug can hide behind padding at the end of the struct.
		P    uintptr
		Next uint32
	}

	for _, v := range []uintptr{0, 1, 44, 4096, 1<<31 - 1} {
		got, err := Marshal(withUintptr{P: v, Next: 0xDEADBEEF})
		if err != nil {
			t.Fatalf("Marshal(%d): %v", v, err)
		}
		want := `{"P":` + strconv.FormatUint(uint64(v), 10) + `,"Next":3735928559}`
		if string(got) != want {
			t.Fatalf("uintptr %d encoded as %s, want %s (uintptr is %d bytes here)",
				v, got, want, unsafe.Sizeof(uintptr(0)))
		}
		// And against the standard library, which is the specification.
		std, err := json.Marshal(withUintptr{P: v, Next: 0xDEADBEEF})
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != string(std) {
			t.Fatalf("uintptr %d: this package says %s, encoding/json says %s",
				v, got, std)
		}
	}
}

// The same through the `,string` tag, which is the path the stdlib-derived
// roundtrip test failed on: UintptrStr held 44 and marshaled as
// 599487055524790316.
func TestUintptrWithStringTagRoundtrips(t *testing.T) {
	type tagged struct {
		P    uintptr `json:",string"`
		Next uint32
	}
	in := tagged{P: 44, Next: 0xDEADBEEF}
	b, err := Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != `{"P":"44","Next":3735928559}` {
		t.Fatalf("marshaled as %s", b)
	}
	var out tagged
	if err := Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	if out != in {
		t.Fatalf("roundtripped to %+v, want %+v", out, in)
	}
}
