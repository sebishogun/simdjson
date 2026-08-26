package bench

import (
	stdjson "encoding/json"
	"strings"
	"testing"

	goccy "github.com/goccy/go-json"
)

// goccy's `Valid` is a DECODE, and every row that calls it is comparing our
// validation against a competitor's full parse.
//
// From go-json@v0.10.6/json.go:352, verbatim:
//
//	func Valid(data []byte) bool {
//		var v interface{}
//		decoder := NewDecoder(bytes.NewReader(data))
//		err := decoder.Decode(&v)
//		...
//
// It builds the whole document as `interface{}` and throws it away. So its
// column in a Valid table is not slower validation, it is decoding — and the
// allocation column says so out loud, if anyone reads it: 1,036 allocations
// for a 1,543-byte document where the other three libraries allocate nothing.
//
// This was found the expensive way. A depth row was written up as "we are 25x
// faster than goccy ... the structural index being flat while a recursive
// descent pays per level", and the two numbers that would have refused it were
// already on the page: `BenchmarkDepth/d256/goccy` (decode to `any`) and
// `BenchmarkDepthValid/d256/goccy` ("validate") measure 39,906 and 40,088 ns.
// The same number. An older entry in wrong.md concluding "goccy's Valid is not
// a linear pass" is the same mistake, earlier.
//
// The rows are KEPT. A caller who reaches for `json.Valid` in each library and
// compares is doing exactly what these rows do, and the answer is real for
// that question. What the rows may not be used for is a claim about
// validation strategy, and every one of them now goes through this name so the
// call site says which question it is answering.
//
// sonic's `Valid` is `encoder.Valid` and stdlib's is a scanner; both are real
// validators and both columns are sound.
func goccyValidIsADecode(data []byte) bool { return goccy.Valid(data) }

// THE NAME IS TRUE, AND THIS IS WHAT MAKES IT TRUE.
//
// The comment above says goccy's `Valid` builds the whole document and throws
// it away. Nothing checked it: the file was a comment and a one-line wrapper,
// so a go-json release that made `Valid` a real linear scan would turn every
// word of it into a lie with nothing red.
//
// Allocation is the discriminator that does not need a quiet machine. A
// validator that walks bytes allocates nothing; a decoder that materialises
// `interface{}` allocates per value. Measured at depth 256: goccy 1,036
// allocs/op against 0 for stdlib.
//
// A FLOOR, not the measured figure: the exact count is a property of go-json's
// internals and would make this test a version pin. What cannot change without
// the comment above becoming false is that it allocates a lot and a real
// validator allocates none.
func TestGoccyValidReallyIsADecode(t *testing.T) {
	doc := []byte(`{"a":` + strings.Repeat("[", 200) + strings.Repeat("]", 200) + `}`)

	goccyAllocs := testing.AllocsPerRun(20, func() {
		if !goccyValidIsADecode(doc) {
			t.Fatal("the fixture is not valid JSON")
		}
	})
	if goccyAllocs < 50 {
		t.Errorf("goccy.Valid allocated %.0f objects for a %d-byte document. "+
			"The whole of goccyvalid_test.go, and every row named "+
			"`goccy-Valid-is-a-decode`, rests on it being a DECODE -- if it has "+
			"become a linear validator those rows are comparable again and the "+
			"comment above is wrong", goccyAllocs, len(doc))
	}

	// THE CONTROL: a library whose Valid really is a scan allocates nothing,
	// so the assertion above is about goccy and not about this fixture being
	// expensive for everyone.
	stdAllocs := testing.AllocsPerRun(20, func() {
		if !stdjson.Valid(doc) {
			t.Fatal("the fixture is not valid JSON")
		}
	})
	if stdAllocs > 5 {
		t.Errorf("stdlib's Valid allocated %.0f objects on the same document; "+
			"it is a scanner and should allocate nothing, so this fixture is "+
			"measuring something other than decode-versus-scan", stdAllocs)
	}
}
