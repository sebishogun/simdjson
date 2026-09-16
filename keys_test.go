package simdjson

import (
	"slices"
	"testing"
)

// The borrowed-key iterator must decode keys exactly as ForEachKey does:
// plain ASCII borrowed in place, escapes and invalid UTF-8 repaired into the
// document's scratch buffer, same order, duplicates included.
func TestForEachKeyBytesMatchesForEachKey(t *testing.T) {
	data := []byte(`{"alpha":1,"a\nb":2,"quote\"q":3,"back\\slash":4,` +
		`"slash\/x":5,"tab\t":6,"caf\u00e9":7,"\ud83d\ude00":8,"":9,` +
		`"a":10,"a":11,"a` + string([]byte{0x9b}) + `b":12}`)
	var p Parser
	d, err := p.Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	var copied, borrowed []string
	d.Root().ForEachKey(func(k string, _ Value) bool {
		copied = append(copied, k)
		return true
	})
	d.Root().ForEachKeyBytes(func(k []byte, _ Value) bool {
		borrowed = append(borrowed, string(k))
		return true
	})
	if !slices.Equal(copied, borrowed) {
		t.Fatalf("borrowed keys differ:\n copy: %q\n bytes: %q", copied, borrowed)
	}
	if len(copied) != 12 {
		t.Fatalf("expected every key yielded, got %d: %q", len(copied), copied)
	}
}

func TestForEachKeyBytesNoAllocation(t *testing.T) {
	data := []byte(`{"alpha":"0123456789abcdef","beta":"0123456789abcdef",` +
		`"gamma":"0123456789abcdef","delta":"0123456789abcdef"}`)
	var p Parser
	d, err := p.Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	root := d.Root()
	allocs := testing.AllocsPerRun(50, func() {
		root.ForEachKeyBytes(func(k []byte, _ Value) bool { return true })
	})
	if allocs != 0 {
		t.Fatalf("plain-ASCII key iteration allocated %v times per run", allocs)
	}
}
