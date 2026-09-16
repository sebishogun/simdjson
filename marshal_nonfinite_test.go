package simdjson

import (
	"encoding/json"
	"math"
	"testing"
)

// Marshal must reject NaN and infinities the way encoding/json does on every
// float leaf path, including the compiled slice and struct encoders. A
// nonfinite value reaching the formatter has no representable output; these
// paths used to crash instead of returning the standard error.
func TestMarshalRejectsNonfiniteFloatLeaves(t *testing.T) {
	nan, posInf, negInf := math.NaN(), math.Inf(1), math.Inf(-1)
	f := func(v float64) *float64 { return &v }
	cases := []struct {
		name  string
		value any
	}{
		{"slice f64 NaN", []float64{nan, 1}},
		{"slice f64 Inf", []float64{posInf}},
		{"slice f64 -Inf", []float64{1, negInf}},
		{"array f64 -Inf", [2]float64{1, negInf}},
		{"struct f64 NaN", struct{ F float64 }{nan}},
		{"struct two f64", struct{ A, B float64 }{1, posInf}},
		{"struct nested slice", struct{ S []float64 }{[]float64{nan}}},
		{"slice of struct", []struct{ F float64 }{{nan}}},
		{"map value f64", map[string]float64{"x": nan}},
		{"pointer f64", f(nan)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			want, wantErr := json.Marshal(tc.value)
			got, err := Marshal(tc.value)
			if wantErr == nil {
				t.Fatalf("fixture %s is finite for the standard library: %q", tc.name, want)
			}
			if err == nil {
				t.Fatalf("Marshal(%s) = %q, nil; standard library error = %v", tc.name, got, wantErr)
			}
			if err.Error() != wantErr.Error() {
				t.Fatalf("Marshal(%s) error = %q, standard library = %q", tc.name, err, wantErr)
			}
			if len(got) != 0 {
				t.Fatalf("Marshal(%s) returned bytes with an error: %q", tc.name, got)
			}
		})
	}
}
