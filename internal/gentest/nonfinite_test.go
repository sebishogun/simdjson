package gentest

import (
	"bytes"
	"encoding/json"
	"math"
	"testing"

	"github.com/sebishogun/simdjson"
)

// Generated encoders call AppendFloat without an error return. Each invalid
// value must still leave through the public API as the standard JSON error,
// including when a registered adapter is several containers above the float.
func TestGeneratedNonfiniteErrors(t *testing.T) {
	for _, value := range []struct {
		name string
		f    float64
	}{
		{"NaN", math.NaN()},
		{"positiveInfinity", math.Inf(1)},
		{"negativeInfinity", math.Inf(-1)},
	} {
		f64, f32 := value.f, float32(value.f)
		for _, field := range []struct {
			name string
			v    FloatFields
		}{
			{"float64", FloatFields{F64: f64}},
			{"float32", FloatFields{F32: f32}},
			{"pointer64", FloatFields{Pointer64: &f64}},
			{"pointer32", FloatFields{Pointer32: &f32}},
			{"slice64", FloatFields{Slice64: []float64{1, f64, 2}}},
			{"slice32", FloatFields{Slice32: []float32{1, f32, 2}}},
			{"nested64", FloatFields{Nested: FloatPair{F64: f64}}},
			{"nested32", FloatFields{Nested: FloatPair{F32: f32}}},
			{"nestedSlice64", FloatFields{Pairs: []FloatPair{{F64: 1}, {F64: f64}}}},
			{"nestedSlice32", FloatFields{Pairs: []FloatPair{{F32: 1}, {F32: f32}}}},
		} {
			field.v.Leading = "encoded before the invalid number"
			for _, position := range []struct {
				name string
				v    any
			}{
				{"top", field.v},
				{"field", struct{ V FloatFields }{field.v}},
				{"slice", []FloatFields{{}, field.v}},
				{"array", [2]FloatFields{{}, field.v}},
				{"map", map[string]FloatFields{"a": {}, "z": field.v}},
				{"pointer", &field.v},
				{"interface", struct{ V any }{field.v}},
			} {
				t.Run(value.name+"/"+field.name+"/"+position.name, func(t *testing.T) {
					_, want := json.Marshal(position.v)
					if want == nil {
						t.Fatal("standard library accepted the nonfinite fixture")
					}
					for _, api := range nonfiniteAPIs() {
						t.Run(api.name, func(t *testing.T) {
							got, err := api.marshal(position.v)
							checkNonfiniteError(t, err, want)
							if string(got) != api.unchanged {
								t.Errorf("encoding error changed output: got %q, want %q", got, api.unchanged)
							}
						})
					}
				})
			}
		}
	}
}

type nonfiniteAPI struct {
	name      string
	marshal   func(any) ([]byte, error)
	unchanged string
}

func nonfiniteAPIs() []nonfiniteAPI {
	const prefix = "existing output:"
	apis := []nonfiniteAPI{
		{name: "Marshal", marshal: simdjson.Marshal},
		{name: "MarshalTo", unchanged: prefix, marshal: func(v any) ([]byte, error) {
			return simdjson.MarshalTo([]byte(prefix), v)
		}},
		{name: "MarshalWrite", unchanged: prefix, marshal: func(v any) ([]byte, error) {
			b := bytes.NewBufferString(prefix)
			err := simdjson.MarshalWrite(b, v)
			return b.Bytes(), err
		}},
		{name: "MarshalIndent", marshal: func(v any) ([]byte, error) {
			return simdjson.MarshalIndent(v, ">", "  ")
		}},
		{name: "Encoder", unchanged: prefix, marshal: func(v any) ([]byte, error) {
			b := bytes.NewBufferString(prefix)
			err := simdjson.NewEncoder(b).Encode(v)
			return b.Bytes(), err
		}},
		{name: "IndentedEncoder", unchanged: prefix, marshal: func(v any) ([]byte, error) {
			b := bytes.NewBufferString(prefix)
			enc := simdjson.NewEncoder(b)
			enc.SetIndent(">", "  ")
			err := enc.Encode(v)
			return b.Bytes(), err
		}},
	}
	omit := simdjson.Std
	omit.OmitZeroStructFields = true
	for _, option := range []struct {
		name string
		opts simdjson.Options
	}{
		{"Std", simdjson.Std},
		{"Fast", simdjson.Fast},
		{"OmitZero", omit},
	} {
		apis = append(apis,
			nonfiniteAPI{name: option.name + "Marshal", marshal: option.opts.Marshal},
			nonfiniteAPI{name: option.name + "MarshalTo", unchanged: prefix, marshal: func(v any) ([]byte, error) {
				return option.opts.MarshalTo([]byte(prefix), v)
			}},
			nonfiniteAPI{name: option.name + "MarshalWrite", unchanged: prefix, marshal: func(v any) ([]byte, error) {
				b := bytes.NewBufferString(prefix)
				err := option.opts.MarshalWrite(b, v)
				return b.Bytes(), err
			}},
		)
	}
	return apis
}

func checkNonfiniteError(t *testing.T, got, want error) {
	t.Helper()
	g, ok := got.(*json.UnsupportedValueError)
	if !ok {
		t.Fatalf("error = %T %v, want %T %v", got, got, want, want)
	}
	w := want.(*json.UnsupportedValueError)
	if g.Error() != w.Error() || g.Str != w.Str {
		t.Errorf("error = %v, want %v", g, w)
	}
	if !g.Value.IsValid() || g.Value.Type() != w.Value.Type() {
		t.Fatalf("error value = %v, want type %v", g.Value, w.Value.Type())
	}
	gf, wf := g.Value.Float(), w.Value.Float()
	if !(math.IsNaN(gf) && math.IsNaN(wf)) && gf != wf {
		t.Errorf("error value = %v, want %v", gf, wf)
	}
}

func TestGeneratedEncoderRecoversAfterFloatError(t *testing.T) {
	var got, want bytes.Buffer
	enc := simdjson.NewEncoder(&got)
	std := json.NewEncoder(&want)
	for _, value := range []any{
		Outer{Name: "before", Ratio: 1.5},
		Outer{Name: "NaN", Ratio: math.NaN()},
		FloatFields{Slice32: []float32{1, float32(math.Inf(1))}},
		FloatFields{Nested: FloatPair{F64: math.Inf(-1)}},
		Outer{Name: "after", Ratio: 2.5},
	} {
		ge, we := enc.Encode(value), std.Encode(value)
		if we != nil {
			checkNonfiniteError(t, ge, we)
		} else if ge != nil {
			t.Fatal(ge)
		}
		if !bytes.Equal(got.Bytes(), want.Bytes()) {
			t.Fatalf("reused Encoder after %T: got %q, want %q", value, got.Bytes(), want.Bytes())
		}
	}
}

func TestGeneratedFiniteFloatEdges(t *testing.T) {
	for _, f := range []float64{0, math.Copysign(0, -1), 1, -1, 1.5, 1e-7, 1e21, math.SmallestNonzeroFloat64, math.MaxFloat64} {
		v := FloatFields{F64: f, Pointer64: &f, Slice64: []float64{f}, Nested: FloatPair{F64: f}, Pairs: []FloatPair{{F64: f}}}
		checkGeneratedFinite(t, v)
	}
	for _, f := range []float32{0, float32(math.Copysign(0, -1)), 1, -1, 1.5, 1e-7, 1e21, math.SmallestNonzeroFloat32, math.MaxFloat32} {
		v := FloatFields{F32: f, Pointer32: &f, Slice32: []float32{f}, Nested: FloatPair{F32: f}, Pairs: []FloatPair{{F32: f}}}
		checkGeneratedFinite(t, v)
	}
}

func checkGeneratedFinite(t *testing.T, value FloatFields) {
	t.Helper()
	got, err := simdjson.Marshal(value)
	want, wantErr := json.Marshal(value)
	if err != nil || wantErr != nil || !bytes.Equal(got, want) {
		t.Errorf("finite floats: got %s (%v), want %s (%v)", got, err, want, wantErr)
	}
	// Decode the output as well: both signed zeros must survive the path.
	var decoded FloatFields
	if err := json.Unmarshal(got, &decoded); err != nil {
		t.Fatal(err)
	}
	if math.Float64bits(decoded.F64) != math.Float64bits(value.F64) || math.Float32bits(decoded.F32) != math.Float32bits(value.F32) {
		t.Fatal("generated float output changed the value's bit pattern")
	}
}
