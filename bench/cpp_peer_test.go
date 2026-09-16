package bench

// Matched peers for cpp/baseline.cpp. Run one exact leaf per process, eight
// interleaved C++/Go samples, with the same fixed iteration count and warmup:
//
//   -test.bench '^BenchmarkCPPPeer$/^consume$/^twitter$/^ours$' -test.benchtime 100x -test.count 1
//
// SIMDJSON_CPP_PEER_DIR selects decompressed corpora. SIMDJSON_CPP_PEER_FILE
// selects one external file instead (NAME defaults to external). Files are
// loaded only inside the selected leaf. SIMDJSON_CPP_PEER_WARMUP defaults to
// one operation before timing; preflight validation uses a separate parser.
// TestCPPPeerReference emits independent CPP_PEER_EXPECT JSON for C++'s
// --expect-nodes, --expect-checksum, and --expect-lookup arguments.
//
// parse builds a validated representation: C++ eagerly decodes scalars into a
// tape, whereas Go retains offsets and converts them on access. walk counts
// nodes through each public API in a pre-parsed document, excluding keys from
// the count. Go's object iteration still decodes/copies keys; C++ paid that
// during parsing. consume includes parsing and visits every decoded key and
// scalar. lookup reads one integer at search_metadata.count without claiming
// whole-document validation. Its shared input domain requires unique, exact,
// unescaped target keys and an int64 JSON integer, checked before timing.

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	ours "github.com/sebishogun/simdjson"
)

// The fingerprint is deliberately cheap, not cryptographic: sum decoded
// string/key lengths and little-endian 64-bit words, scalar tags, and finite
// binary64 number bits modulo 2^64. Object ordering does not affect it. Every
// byte is consumed; no sorted maps or multiply-per-byte hash enters timing.
// All numbers intentionally use binary64, including integers beyond 2^53;
// both signs of zero normalize to +0. Precision beyond binary64 is not tested.
const cppPeerTag uint64 = 0x1000

type cppPeerSummary struct {
	Nodes    uint64
	Checksum uint64
	Kind     ours.Kind
}

func cppPeerString(s string) uint64 {
	sum := uint64(len(s))
	for len(s) >= 8 {
		sum += binary.LittleEndian.Uint64([]byte(s[:8]))
		s = s[8:]
	}
	var tail uint64
	for i := range len(s) {
		tail |= uint64(s[i]) << (8 * i)
	}
	return sum + tail
}

// cppPeerBytes is cppPeerString for a borrowed key name. The accumulation is
// byte for byte the same; only the source type differs.
func cppPeerBytes(b []byte) uint64 {
	sum := uint64(len(b))
	for len(b) >= 8 {
		sum += binary.LittleEndian.Uint64(b[:8])
		b = b[8:]
	}
	var tail uint64
	for i := range len(b) {
		tail |= uint64(b[i]) << (8 * i)
	}
	return sum + tail
}

func cppPeerNumber(f float64) uint64 {
	if f == 0 {
		f = 0 // C++ DOM represents the integer spelling -0 as int64 zero.
	}
	return math.Float64bits(f)
}

func cppPeerWalk(v ours.Value) uint64 {
	n := uint64(1)
	switch v.Kind() {
	case ours.Array:
		v.ForEach(func(child ours.Value) bool { n += cppPeerWalk(child); return true })
	case ours.Object:
		v.ForEachKey(func(_ string, child ours.Value) bool { n += cppPeerWalk(child); return true })
	}
	return n
}

func cppPeerConsume(v ours.Value) uint64 {
	sum := cppPeerTag + uint64(v.Kind())
	switch v.Kind() {
	case ours.Array:
		v.ForEach(func(child ours.Value) bool { sum += cppPeerConsume(child); return true })
	case ours.Object:
		// Both peers read borrowed key views: C++ walks string_views from its
		// tape, Go borrows the document's bytes. ForEachKey would copy each
		// key, which is one allocation per member and not what this row is
		// measuring.
		v.ForEachKeyBytes(func(key []byte, child ours.Value) bool {
			sum += cppPeerTag + 7 + cppPeerBytes(key) + cppPeerConsume(child)
			return true
		})
	case ours.String:
		// Both peers consume borrowed string views. A string that needs
		// unescaping is decoded into document scratch for the callback rather
		// than copied; C++ paid that cost during DOM parsing.
		sum += cppPeerBytes(v.StringBytes())
	case ours.Number:
		sum += cppPeerNumber(v.Float())
	case ours.Bool:
		if v.Bool() {
			sum++
		}
	}
	return sum
}

// Token walking preserves duplicate keys and input order without retaining a
// decoded map/tree. It also bounds reference memory for large supplied files.
func cppPeerReference(data []byte) (cppPeerSummary, error) {
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	s, err := cppPeerReferenceValue(d)
	if err != nil {
		return s, err
	}
	if _, err := d.Token(); err != io.EOF {
		return s, fmt.Errorf("trailing JSON or read error: %v", err)
	}
	return s, nil
}

func cppPeerReferenceValue(d *json.Decoder) (cppPeerSummary, error) {
	token, err := d.Token()
	if err != nil {
		return cppPeerSummary{}, err
	}
	s := cppPeerSummary{Nodes: 1}
	switch token := token.(type) {
	case nil:
		s.Kind = ours.Null
	case bool:
		s.Kind = ours.Bool
		if token {
			s.Checksum++
		}
	case string:
		s.Kind = ours.String
		s.Checksum = cppPeerString(token)
	case json.Number:
		s.Kind = ours.Number
		f, err := strconv.ParseFloat(string(token), 64)
		if err != nil || math.IsInf(f, 0) || math.IsNaN(f) {
			return s, fmt.Errorf("number outside finite binary64: %s", token)
		}
		s.Checksum = cppPeerNumber(f)
	case json.Delim:
		var closing json.Delim
		switch token {
		case '{':
			s.Kind, closing = ours.Object, '}'
		case '[':
			s.Kind, closing = ours.Array, ']'
		default:
			return s, fmt.Errorf("unexpected delimiter %q", token)
		}
		for d.More() {
			if s.Kind == ours.Object {
				key, err := d.Token()
				if err != nil {
					return s, err
				}
				text, ok := key.(string)
				if !ok {
					return s, fmt.Errorf("non-string object key")
				}
				s.Checksum += cppPeerTag + 7 + cppPeerString(text)
			}
			child, err := cppPeerReferenceValue(d)
			if err != nil {
				return s, err
			}
			s.Nodes += child.Nodes
			s.Checksum += child.Checksum
		}
		if end, err := d.Token(); err != nil || end != closing {
			return s, fmt.Errorf("invalid container close %v: %v", end, err)
		}
	default:
		return s, fmt.Errorf("unexpected token %T", token)
	}
	s.Checksum += cppPeerTag + uint64(s.Kind)
	return s, nil
}

func cppPeerNames() []string {
	if os.Getenv("SIMDJSON_CPP_PEER_FILE") != "" {
		if name := os.Getenv("SIMDJSON_CPP_PEER_NAME"); name != "" {
			return []string{name}
		}
		return []string{"external"}
	}
	return shapeNames
}

func cppPeerData(tb testing.TB, name string) []byte {
	tb.Helper()
	path := os.Getenv("SIMDJSON_CPP_PEER_FILE")
	if path == "" {
		if dir := os.Getenv("SIMDJSON_CPP_PEER_DIR"); dir != "" {
			path = filepath.Join(dir, name+".json")
		} else {
			return loadCorpus(tb, name)
		}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		tb.Fatal(err)
	}
	return data
}

func cppPeerLookupReference(data []byte) (int64, error) {
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	value, err := cppPeerLookupObject(d, data, []string{"search_metadata", "count"})
	if err != nil {
		return 0, err
	}
	if _, err := d.Token(); err != io.EOF {
		return 0, fmt.Errorf("trailing JSON or read error: %v", err)
	}
	return value, nil
}

// Both peers select exact keys, and C++ On-Demand compares their raw spelling.
// Token walking avoids struct decoding's case folding and duplicate merging.
// Only the two target keys must be unique and unescaped; unrelated fields are
// still consumed and validated, including fields after the selected value.
func cppPeerLookupObject(d *json.Decoder, data []byte, path []string) (int64, error) {
	if token, err := d.Token(); err != nil || token != json.Delim('{') {
		return 0, fmt.Errorf("lookup object required for %q: %v", path[0], err)
	}
	var value int64
	found := false
	for d.More() {
		start := d.InputOffset()
		token, err := d.Token()
		if err != nil {
			return 0, err
		}
		key, ok := token.(string)
		if !ok {
			return 0, fmt.Errorf("non-string object key")
		}
		if key != path[0] {
			if _, err := cppPeerReferenceValue(d); err != nil {
				return 0, err
			}
			continue
		}
		if found {
			return 0, fmt.Errorf("duplicate lookup key %q", key)
		}
		// The span can include a preceding comma/whitespace, but never a
		// previous value. A backslash here belongs to this key's spelling.
		if bytes.IndexByte(data[start:d.InputOffset()], '\\') >= 0 {
			return 0, fmt.Errorf("escaped lookup key %q", key)
		}
		found = true
		if len(path) > 1 {
			value, err = cppPeerLookupObject(d, data, path[1:])
		} else {
			token, err = d.Token()
			if err == nil {
				number, ok := token.(json.Number)
				if !ok {
					return 0, fmt.Errorf("lookup %q requires an int64 JSON integer", key)
				}
				value, err = number.Int64()
			}
		}
		if err != nil {
			return 0, err
		}
	}
	if token, err := d.Token(); err != nil || token != json.Delim('}') {
		return 0, fmt.Errorf("invalid lookup object close %v: %v", token, err)
	}
	if !found {
		return 0, fmt.Errorf("missing lookup key %q", path[0])
	}
	return value, nil
}

func cppPeerVerify(tb testing.TB, data []byte) cppPeerSummary {
	tb.Helper()
	want, err := cppPeerReference(data)
	if err != nil {
		tb.Fatal(err)
	}
	var p ours.Parser
	doc, err := p.Parse(data)
	if err != nil {
		tb.Fatal(err)
	}
	if nodes, checksum := cppPeerWalk(doc.Root()), cppPeerConsume(doc.Root()); nodes != want.Nodes || checksum != want.Checksum || doc.Root().Kind() != want.Kind {
		tb.Fatalf("peer preflight: nodes %d/%d, checksum %016x/%016x, kind %v/%v",
			nodes, want.Nodes, checksum, want.Checksum, doc.Root().Kind(), want.Kind)
	}
	return want
}

func TestCPPPeerFixture(t *testing.T) {
	for _, data := range []string{
		`{"s":"a\u0000\u65e5\n","a":[null,true,false,1,-0,1.25,9007199254740993],"obj":{"x":[]}}`,
		`{"duplicate":1,"duplicate":2}`, `[]`, `{}`, `"abcdefghijk"`, `1.5`,
	} {
		cppPeerVerify(t, []byte(data))
	}
	s, err := cppPeerReference([]byte(`{"a":[1,true,null],"b":"x"}`))
	// Hand-calculated: binary64(1) plus eight kind/key/string contributions.
	if err != nil || s.Nodes != 6 || s.Kind != ours.Object || s.Checksum != 0x3ff0000000008162 {
		t.Fatalf("reference node counting/checksum: %+v, %v", s, err)
	}
	for _, bad := range []string{`{"a":`, `1 2`, `1e1000`} {
		if _, err := cppPeerReference([]byte(bad)); err == nil {
			t.Fatalf("reference accepted %q", bad)
		}
	}
}

func TestCPPPeerLookupReference(t *testing.T) {
	for _, tc := range []struct {
		name string
		data string
		want int64
	}{
		{"simple", `{"search_metadata":{"count":7}}`, 7},
		{"negative_zero", `{"search_metadata":{"count":-0}}`, 0},
		{"int64_min", `{"search_metadata":{"count":-9223372036854775808}}`, math.MinInt64},
		{"int64_max", `{"search_metadata":{"count":9223372036854775807}}`, math.MaxInt64},
		{"unrelated_fields", `{
			"other":{"search_metadata":{"count":111}}, "Search_Metadata":null,
			"escaped\\key":"\\", "search_metadata":{
				"COUNT":222, "other":[null,true,{"count":333}], "escaped\\key":"\\",
				"count":-7, "after":{}, "after":[], "coUnt":444
			}, "after":[1.25,false,"\\"], "after":{}
		} `, -7},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := cppPeerLookupReference([]byte(tc.data))
			if err != nil || got != tc.want {
				t.Fatalf("lookup reference = %d, %v; want %d", got, err, tc.want)
			}
			var p ours.Parser
			doc, err := p.Scan([]byte(tc.data))
			if err != nil || doc.Get("search_metadata", "count").Int() != got {
				t.Fatalf("Go lookup disagrees with reference: %v", err)
			}
		})
	}
	for _, tc := range []struct{ name, data string }{
		{"duplicate_root", `{"search_metadata":{"count":1},"search_metadata":{"count":2}}`},
		{"duplicate_count", `{"search_metadata":{"count":1,"count":2}}`},
		{"escaped_root", `{"\u0073earch_metadata":{"count":1}}`},
		{"escaped_count", `{"search_metadata":{"co\u0075nt":1}}`},
		{"escaped_root_after_other", `{"other":0,"\u0073earch_metadata":{"count":1}}`},
		{"escaped_count_after_other", `{"search_metadata":{"other":0,"co\u0075nt":1}}`},
		{"root_case_only", `{"Search_Metadata":{"count":1}}`},
		{"count_case_only", `{"search_metadata":{"COUNT":1}}`},
		{"missing_root", `{}`},
		{"missing_count", `{"search_metadata":{}}`},
		{"root_array", `[]`},
		{"metadata_null", `{"search_metadata":null}`},
		{"count_null", `{"search_metadata":{"count":null}}`},
		{"count_bool", `{"search_metadata":{"count":true}}`},
		{"count_string", `{"search_metadata":{"count":"1"}}`},
		{"count_fraction", `{"search_metadata":{"count":1.5}}`},
		{"count_decimal_integer", `{"search_metadata":{"count":1.0}}`},
		{"count_exponent", `{"search_metadata":{"count":1e0}}`},
		{"count_overflow", `{"search_metadata":{"count":9223372036854775808}}`},
		{"count_underflow", `{"search_metadata":{"count":-9223372036854775809}}`},
		{"empty", ``},
		{"truncated", `{"search_metadata":{"count":1}`},
		{"trailing_value", `{"search_metadata":{"count":1}} null`},
		{"trailing_garbage", `{"search_metadata":{"count":1}} x`},
		{"root_trailing_comma", `{"search_metadata":{"count":1},}`},
		{"inner_trailing_comma", `{"search_metadata":{"count":1,}}`},
		{"malformed_before_target", `{"other":[1,],"search_metadata":{"count":1}}`},
		{"malformed_after_target", `{"search_metadata":{"count":1},"other":[1,]}`},
		{"malformed_inner_after_target", `{"search_metadata":{"count":1,"other":[1,]}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got, err := cppPeerLookupReference([]byte(tc.data)); err == nil {
				t.Fatalf("lookup reference accepted %q as %d", tc.data, got)
			}
		})
	}
}

func TestCPPPeerReference(t *testing.T) {
	for _, name := range cppPeerNames() {
		t.Run(name, func(t *testing.T) {
			data := cppPeerData(t, name)
			s := cppPeerVerify(t, data)
			var lookup *int64
			if v, err := cppPeerLookupReference(data); err == nil {
				lookup = &v
			}
			out, err := json.Marshal(struct {
				Name     string `json:"name"`
				Bytes    int    `json:"bytes"`
				Nodes    uint64 `json:"nodes"`
				Kind     uint8  `json:"kind"`
				Checksum string `json:"checksum"`
				Lookup   *int64 `json:"lookup,omitempty"`
			}{name, len(data), s.Nodes, uint8(s.Kind), fmt.Sprintf("%016x", s.Checksum), lookup})
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("CPP_PEER_EXPECT %s", out)
		})
	}
}

func BenchmarkCPPPeer(b *testing.B) {
	for _, op := range []string{"parse", "walk", "consume", "lookup"} {
		for _, name := range cppPeerNames() {
			if op == "lookup" && name != "twitter" && os.Getenv("SIMDJSON_CPP_PEER_FILE") == "" {
				continue
			}
			b.Run(op+"/"+name+"/ours", func(b *testing.B) {
				data := cppPeerData(b, name)
				want := cppPeerVerify(b, data)
				warmup := uint64(1)
				if value := os.Getenv("SIMDJSON_CPP_PEER_WARMUP"); value != "" {
					var err error
					warmup, err = strconv.ParseUint(value, 10, 32)
					if err != nil {
						b.Fatal(err)
					}
				}
				var p ours.Parser
				var doc *ours.Doc
				var err error
				expected := uint64(want.Kind)
				switch op {
				case "walk":
					doc, err = p.Parse(data)
					expected = want.Nodes
				case "consume":
					expected = want.Checksum
				case "lookup":
					var value int64
					value, err = cppPeerLookupReference(data)
					expected = uint64(value)
				}
				if err != nil {
					b.Fatal(err)
				}
				operation := func() uint64 {
					switch op {
					case "walk":
						return cppPeerWalk(doc.Root())
					case "lookup":
						d, err := p.Scan(data)
						if err != nil {
							b.Fatal(err)
						}
						value := d.Get("search_metadata", "count")
						if value.Kind() != ours.Number {
							b.Fatal("missing integer search_metadata.count")
						}
						return uint64(value.Int())
					default:
						d, err := p.Parse(data)
						if err != nil {
							b.Fatal(err)
						}
						if op == "consume" {
							return cppPeerConsume(d.Root())
						}
						return uint64(d.Root().Kind())
					}
				}
				for range warmup {
					if got := operation(); got != expected {
						b.Fatalf("warmup result %016x, want %016x", got, expected)
					}
				}
				b.SetBytes(int64(len(data)))
				b.ReportAllocs()
				var sink uint64
				for b.Loop() {
					sink += operation()
				}
				if sink != expected*uint64(b.N) {
					b.Fatalf("result sink %016x, want %016x", sink, expected*uint64(b.N))
				}
				b.ReportMetric(float64(uint32(expected)), "checksum_lo")
				b.ReportMetric(float64(uint32(expected>>32)), "checksum_hi")
				b.ReportMetric(float64(want.Nodes), "nodes")
				b.ReportMetric(float64(warmup), "warmup")
			})
		}
	}
}
