package simdjson_test

import (
	stdjson "encoding/json"
	"testing"

	"github.com/sebishogun/simdjson"
)

// Go calls a MarshalJSON declared on the pointer receiver only when the value
// is addressable. A map value, an array element reached through a value, a
// struct field of a value, and a value inside an interface are all
// unaddressable, so the method is not reachable and the plain representation
// is what encoding/json writes.
//
// This package encodes from pointers, which is why the distinction is easy to
// lose: taking the address of a copy makes any value look addressable, and the
// marshaler then fires where the language says it cannot.

type addrPtrMarshaler struct {
	A int `json:"a"`
}

func (p *addrPtrMarshaler) MarshalJSON() ([]byte, error) { return []byte(`"ptr"`), nil }

type addrValMarshaler struct {
	B int `json:"b"`
}

func (v addrValMarshaler) MarshalJSON() ([]byte, error) { return []byte(`"val"`), nil }

type addrPtrText struct {
	C int `json:"c"`
}

func (p *addrPtrText) MarshalText() ([]byte, error) { return []byte("text"), nil }

func TestMarshalPointerReceiverAddressability(t *testing.T) {
	p := addrPtrMarshaler{A: 1}
	v := addrValMarshaler{B: 2}
	x := addrPtrText{C: 3}

	for _, c := range []struct {
		name string
		v    any
	}{
		{"addressable pointer", &p},
		{"plain value", p},
		{"slice element", []addrPtrMarshaler{{A: 1}}},
		{"pointer to slice", &[]addrPtrMarshaler{{A: 1}}},
		{"map value", map[string]addrPtrMarshaler{"k": {A: 1}}},
		{"array element via value", [1]addrPtrMarshaler{{A: 1}}},
		{"array element via pointer", &[1]addrPtrMarshaler{{A: 1}}},
		{"interface holding value", any(p)},
		{"struct field of value", struct{ F addrPtrMarshaler }{p}},
		{"struct field of pointer", &struct{ F addrPtrMarshaler }{p}},
		{"nested map in slice", []map[string]addrPtrMarshaler{{"k": {A: 3}}}},
		{"map of pointers", map[string]*addrPtrMarshaler{"k": {A: 1}}},
		{"slice of pointers", []*addrPtrMarshaler{{A: 1}}},

		// A value receiver is reachable from every position, so these agree
		// whatever the addressability rule is; they are here so a fix that
		// disabled the marshaler outright would fail too.
		{"value receiver, plain", v},
		{"value receiver, map value", map[string]addrValMarshaler{"k": {B: 2}}},
		{"value receiver, struct field", struct{ F addrValMarshaler }{v}},

		// TextMarshaler follows the same rule.
		{"text marshaler, plain value", x},
		{"text marshaler, map value", map[string]addrPtrText{"k": {C: 3}}},
		{"text marshaler, slice element", []addrPtrText{{C: 3}}},
		{"text marshaler, pointer", &x},
	} {
		t.Run(c.name, func(t *testing.T) {
			want, werr := stdjson.Marshal(c.v)
			got, gerr := simdjson.Marshal(c.v)
			if (werr == nil) != (gerr == nil) {
				t.Fatalf("errors differ: stdlib %v, simdjson %v", werr, gerr)
			}
			if string(got) != string(want) {
				t.Fatalf("simdjson %s, encoding/json %s", got, want)
			}
		})
	}
}

// Nesting the unaddressable position one level deeper must not change the
// answer: whatever grants addressability has to stop at the same place stdlib
// stops.
func TestMarshalAddressabilityNested(t *testing.T) {
	type inner struct {
		M addrPtrMarshaler `json:"m"`
	}
	type outer struct {
		I inner            `json:"i"`
		S []inner          `json:"s"`
		P *inner           `json:"p"`
		D map[string]inner `json:"d"`
	}
	o := outer{
		I: inner{M: addrPtrMarshaler{A: 1}},
		S: []inner{{M: addrPtrMarshaler{A: 2}}},
		P: &inner{M: addrPtrMarshaler{A: 3}},
		D: map[string]inner{"k": {M: addrPtrMarshaler{A: 4}}},
	}
	for _, v := range []any{o, &o} {
		want, _ := stdjson.Marshal(v)
		got, err := simdjson.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != string(want) {
			t.Fatalf("simdjson %s\nencoding/json %s", got, want)
		}
	}
}
