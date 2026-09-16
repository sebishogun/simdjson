package simdjson

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

// Compare public behavior while one Parser sees successful documents and
// failures of both indexing and grammar validation. Consume each borrowed Doc
// before the next call, as required by Parser's lifetime contract.
func checkParserStage1Parse(t *testing.T, p *Parser, data []byte, valid bool) {
	t.Helper()
	var want any
	wantErr := json.Unmarshal(data, &want)
	if (wantErr == nil) != valid {
		t.Fatalf("invalid test fixture: valid=%v, encoding/json error=%v, input=%q", valid, wantErr, data)
	}
	fresh, freshErr := Parse(data)
	got, err := p.Parse(data)
	if (err == nil) != valid || !reflect.DeepEqual(err, freshErr) {
		t.Fatalf("Parse(%q): reused error=%v, fresh error=%v, encoding/json error=%v", data, err, freshErr, wantErr)
	}
	if err != nil {
		if got != nil || fresh != nil {
			t.Fatal("Parse returned a Doc with a syntax error")
		}
		return
	}
	for name, d := range map[string]*Doc{"reused": got, "fresh": fresh} {
		if value := toAny(d.Root()); !reflect.DeepEqual(value, want) {
			t.Fatalf("%s navigation: got %#v, want %#v", name, value, want)
		}
		var value any
		if err := d.Unmarshal(&value); err != nil || !reflect.DeepEqual(value, want) {
			t.Fatalf("%s Unmarshal: got %#v, error=%v; want %#v", name, value, err, want)
		}
	}
}

func TestParserStage1ReuseAfterErrors(t *testing.T) {
	bad := []struct {
		name string
		data string
	}{
		{"empty", ""},
		{"control", "{\"s\":\"before\x00after\"}"},
		{"invalid-escape", `{"s":"\q"}`},
		{"invalid-unicode", `{"s":"\u0x41"}`},
		{"short-unicode", `{"s":"\u00"}`},
		{"unterminated", `{"s":"` + strings.Repeat("x", 130)},
		{"trailing-backslash", `{"s":"` + strings.Repeat("x", 121) + `\`},
		{"brackets", `{"a":[1,2}}`},
		{"number", `{"a":01}`},
		{"missing-comma", `{"a":[1 2]}`},
		{"trailing-data", `{"a":1} false`},
	}
	good := []string{
		`{"ok":true}`,
		" \n { \"s\": \"" + strings.Repeat("x", 257) + "\", \"a\": [ 1, { \"b\": null } ] } \r\n",
		`{"s":"\"{}[]\\\n\u0041","tail":[false,17]}`,
		`"root\"[]"`,
		`[[],{},null,true,-1.25e2]`,
	}
	var p Parser
	for _, tc := range bad {
		t.Run(tc.name, func(t *testing.T) {
			for _, data := range good {
				checkParserStage1Parse(t, &p, []byte(tc.data), false)
				checkParserStage1Parse(t, &p, []byte(data), true)
			}
		})
	}
}

func TestParserStage1ReuseEscapeBoundaries(t *testing.T) {
	var p Parser
	for _, offset := range []int{63, 64, 65, 127, 128, 129, 191, 192, 193} {
		prefix := `{"s":"` + strings.Repeat("x", offset-len(`{"s":"`))
		for _, run := range []int{1, 2, 3, 63, 64, 65, 127, 128, 129} {
			t.Run(fmt.Sprintf("offset=%d/backslashes=%d", offset, run), func(t *testing.T) {
				body := prefix + strings.Repeat(`\`, run)
				suffix := `tail{[]} ","tail":[true,{"value":17}]}`
				if run%2 != 0 {
					suffix = `"` + suffix // An odd run escapes this quote.
				}
				checkParserStage1Parse(t, &p, []byte(body+suffix), true)
				checkParserStage1Parse(t, &p, []byte(body), false)
				checkParserStage1Parse(t, &p, []byte(`{"tail":[1,2],"s":"ok"}`), true)
			})
		}
		for _, escape := range []struct {
			text  string
			valid bool
		}{
			{`\u0041`, true},
			{`\uD834\uDD1E`, true},
			{`\u0000`, true},
			{`\u004x`, false},
			{`\u004`, false},
			{`\q`, false},
		} {
			t.Run(fmt.Sprintf("offset=%d/escape=%s", offset, escape.text), func(t *testing.T) {
				checkParserStage1Parse(t, &p, []byte(prefix+escape.text+`","tail":17}`), escape.valid)
				checkParserStage1Parse(t, &p, []byte(`{"ok":true}`), true)
			})
		}
	}
}

func TestParserStage1ReuseAcrossScan(t *testing.T) {
	var p Parser
	for _, bad := range []string{
		`{"s":"` + strings.Repeat("x", 121) + `\`,
		"{\"s\":\"" + strings.Repeat("x", 125) + "\x01\"}",
	} {
		checkParserStage1Parse(t, &p, []byte(`{"first":1}`), true)
		checkParserStage1Parse(t, &p, []byte(bad), false)
		data := []byte(" \n { \"s\": \"" + strings.Repeat("x", 128) + "\\\"[]\", \"tail\": [ 3, 4 ] } ")
		var want any
		if err := json.Unmarshal(data, &want); err != nil {
			t.Fatal(err)
		}
		fresh, freshErr := Scan(data)
		got, err := p.Scan(data)
		if err != nil || freshErr != nil {
			t.Fatalf("Scan: reused error=%v, fresh error=%v", err, freshErr)
		}
		if !reflect.DeepEqual(toAny(got.Root()), want) || !reflect.DeepEqual(toAny(fresh.Root()), want) {
			t.Fatal("Scan navigation differs from encoding/json")
		}
		checkParserStage1Parse(t, &p, []byte(`{"last":"\u0041","tail":[5,6]}`), true)
	}
}

func TestParserStage1IndependentParsers(t *testing.T) {
	// Each concurrent caller owns its Parser; sharing one is unsupported.
	for worker := range 4 {
		t.Run(fmt.Sprintf("worker=%d", worker), func(t *testing.T) {
			t.Parallel()
			var p Parser
			for step := range 16 {
				data := fmt.Sprintf(`{"worker":%d,"step":%d,"s":"%s\"[]","tail":true}`,
					worker, step, strings.Repeat("x", 63+worker*64+step))
				checkParserStage1Parse(t, &p, []byte(data), true)
				checkParserStage1Parse(t, &p, []byte(data[:len(data)/2]), false)
			}
		})
	}
}

var parserStage1DocSink *Doc

// A fresh Parser versus one whose buffers survive successive log-like records.
// The small rows expose fixed per-call costs that the large BenchmarkReuse
// fixture amortizes. Fixture construction and result validation are untimed.
func BenchmarkParserStage1Records(b *testing.B) {
	for _, size := range []int{128, 1024, 16384} {
		const prefix = `{"level":"info","request":42,"message":"received \"GET /items\"\n`
		const suffix = `","tags":["http","ok"],"active":true}`
		data := []byte(prefix + strings.Repeat("x", size-len(prefix)-len(suffix)) + suffix)
		var want any
		if err := json.Unmarshal(data, &want); err != nil {
			b.Fatal(err)
		}
		for _, reuse := range []bool{false, true} {
			mode := "fresh"
			if reuse {
				mode = "reused"
			}
			b.Run(fmt.Sprintf("bytes=%d/%s", size, mode), func(b *testing.B) {
				var p Parser
				d, err := p.Parse(data)
				if err != nil {
					b.Fatal(err)
				}
				if !reflect.DeepEqual(toAny(d.Root()), want) {
					b.Fatal("Parser result differs from encoding/json")
				}
				b.SetBytes(int64(len(data)))
				b.ReportAllocs()
				if reuse {
					for b.Loop() {
						d, err := p.Parse(data)
						if err != nil {
							b.Fatal(err)
						}
						parserStage1DocSink = d
					}
				} else {
					for b.Loop() {
						var fresh Parser
						d, err := fresh.Parse(data)
						if err != nil {
							b.Fatal(err)
						}
						parserStage1DocSink = d
					}
				}
			})
		}
	}
}
