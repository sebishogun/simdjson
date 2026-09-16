package simdjson

import (
	"slices"
	"testing"
)

// StringBytes must decode exactly what String does: clean bytes borrowed in
// place, escapes and invalid UTF-8 repaired into document-owned scratch, and
// an empty result for non-strings.
func TestStringBytesMatchesString(t *testing.T) {
	data := []byte(`["plain","a\nb","quote\"q","back\\slash","slash\/x",` +
		`"tab\t","caf\u00e9","\ud83d\ude00","",` +
		`"bad` + string([]byte{0x9b}) + `byte",1,true,null,{}]`)
	var p Parser
	d, err := p.Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	var got, want [][]byte
	strings := 0
	d.Root().ForEach(func(v Value) bool {
		b := slices.Clone(v.StringBytes())
		got = append(got, b)
		want = append(want, []byte(v.String()))
		if len(b) > 0 {
			strings++
		}
		return true
	})
	if strings != 9 {
		t.Fatalf("expected 9 non-empty strings, got %d: %q", strings, got)
	}
	for i := range got {
		if !slices.Equal(got[i], want[i]) {
			t.Fatalf("element %d: bytes %q, string %q", i, got[i], want[i])
		}
	}
	if b := d.Root().Index(10).StringBytes(); b != nil {
		t.Fatalf("non-string returned %q", b)
	}
}

func TestStringBytesNoAllocation(t *testing.T) {
	data := []byte(`["0123456789abcdef","0123456789abcdef",` +
		`"0123456789abcdef","0123456789abcdef"]`)
	var p Parser
	d, err := p.Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	root := d.Root()
	allocs := testing.AllocsPerRun(50, func() {
		root.ForEach(func(v Value) bool {
			_ = v.StringBytes()
			return true
		})
	})
	if allocs != 0 {
		t.Fatalf("plain-string reads allocated %v times per run", allocs)
	}
}

// A borrowed key and an escaped string value decode into different buffers:
// reading the value inside the callback must not rewrite the key.
func TestStringBytesScratchDoesNotClobberKey(t *testing.T) {
	data := []byte(`{"esca\u0070ed key":"esca\u0070ed value"}`)
	var p Parser
	d, err := p.Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	d.Root().ForEachKeyBytes(func(key []byte, child Value) bool {
		before := slices.Clone(key)
		value := slices.Clone(child.StringBytes())
		if !slices.Equal(key, before) {
			t.Fatalf("key was clobbered: %q -> %q", before, key)
		}
		if string(before) != "escaped key" || string(value) != "escaped value" {
			t.Fatalf("decoded key/value: %q / %q", before, value)
		}
		return true
	})
}
