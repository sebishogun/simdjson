package simdjson

// A malformed value in a field the destination does not name is still a
// malformed document.
//
// Unmarshal's contract is encoding/json's: the whole document is proven
// well-formed, including the parts no field wants. The decoder does that in
// the same walk that decodes -- `strictSkip` makes it validate what it steps
// over rather than jumping past it -- and that branch had no test. The entry
// in docs/wrong.md that added the same two lines to `compileLeafArray` said so
// in as many words: "nothing in the suite exercises that configuration through
// this path". It also gave a reason for why the branch looked untestable -- the
// index pass has already validated the document -- and three of the cases
// below are the ones that reason does not cover.
//
// So this is the test that fails when the branch is removed. Every case is a
// document whose ONLY fault is inside `junk`, which `skipNarrow` does not
// name, and every case is checked against encoding/json rather than against a
// remembered verdict.

import (
	stdjson "encoding/json"
	"testing"
)

type skipNarrow struct {
	F0 string `json:"f0"`
	F1 int64  `json:"f1"`
}

// SIX of these nineteen the index does not catch on its own, and they are the
// cases that make this test worth running: replacing the validating skip with
// a jumping one turns exactly these red and leaves the other thirteen green.
// Measured, by building that mutation and running this test against it:
//
//	trailing comma in a skipped array   {"junk":[1,2,]}
//	the same one container deeper       {"junk":{"a":{"b":[1,2,]}}}
//	bad number two containers deep      {"junk":{"a":{"b":[00]}}}
//	a doubled comma                     {"junk":[1,,2]}
//	a trailing comma in an OBJECT       {"junk":{"a":1,}}
//	a missing colon after a key         {"junk":{"a" 1}}
//
// Commas and colons are not indexed (structural.go:73, structSet is "{}[]")
// and a number's syntax is not checked at index time, so a fault that needs
// either -- a comma with no value after it, a key with no colon, a number
// below the top level of the skipped value -- survives the index and is
// caught only by the walk. The other thirteen are caught twice, which is why
// the branch looked dead.
//
// The count has been wrong twice. Fifteen, not fourteen: an earlier pass
// missed "missing comma after value", and the miscount reached the record and
// the goccy comparison table there. Then three, not six: the first three
// entries above were the whole list until the jumping skip was actually built
// and priced, and the three below them were added because that mutation
// accepted them. A claim about which cases a mutation reddens is a
// measurement, and it was twice written down without being one.
var skipCases = map[string]string{
	"bad number": `{"f0":"ok","junk":01,"f1":5}`,
	"bad nested": `{"f0":"ok","junk":{"a":[1,2,},"b":3},"f1":5}`,
	// NOT an unterminated string, which is what this was called: `"abc,"` is a
	// complete valid string and the fault is the missing comma after it, at the
	// OBJECT level -- and it is the INDEX that catches it, on quote parity,
	// before the decoder runs at all: ours reports "unterminated string at byte
	// 29". (stdlib says "invalid character 'f' after object key:value pair",
	// which is where the name comes from and the name is right.) Kept because it
	// is still a case ours must agree with stdlib on, renamed because the old
	// name made it look like coverage of a skip hazard it does not touch.
	"missing comma after value": `{"f0":"ok","junk":"abc,"f1":5}`,
	"unterminated string":       `{"f0":"ok","junk":"abc`,
	"bare word":                 `{"f0":"ok","junk":tru,"f1":5}`,
	"trailing comma":            `{"f0":"ok","junk":[1,2,],"f1":5}`,
	"lone minus":                `{"f0":"ok","junk":-,"f1":5}`,
	"exp with no digit":         `{"f0":"ok","junk":1e,"f1":5}`,
	"leading plus":              `{"f0":"ok","junk":+1,"f1":5}`,
	"double dot":                `{"f0":"ok","junk":1..2,"f1":5}`,
	"nan literal":               `{"f0":"ok","junk":NaN,"f1":5}`,
	"bad escape":                `{"f0":"ok","junk":"a\qb","f1":5}`,
	"raw control byte":          "{\"f0\":\"ok\",\"junk\":\"a\x01b\",\"f1\":5}",
	"deep bad number":           `{"f0":"ok","junk":{"a":{"b":[00]}},"f1":5}`,
	"deep trailing comma":       `{"f0":"ok","junk":{"a":{"b":[1,2,]}},"f1":5}`,
	// Four grammar faults INSIDE a skipped container that none of the cases
	// above reach. They came out of pricing the jumping skip (wrong.md, "The
	// 1.66x behind goccy that was goccy not doing the work").
	//
	// THREE OF THE FOUR are accepted with `validateValue` replaced by
	// `skipValue`, and they are part of what stops an O(1) bracket jump from
	// looking free. `trailing dot` is NOT: `1.` fails the number scan the
	// index pass already runs, so it is rejected either way. This comment said
	// all four were accepted, and said "the fifteen above" when there are
	// thirteen. The header's list of six is the measured one; this was not.
	//
	// A trailing comma in an OBJECT reaches a different branch of
	// validateObject than one in an array, so both are here.
	"missing colon":         `{"f0":"ok","junk":{"a" 1},"f1":5}`,
	"double comma":          `{"f0":"ok","junk":[1,,2],"f1":5}`,
	"object trailing comma": `{"f0":"ok","junk":{"a":1,},"f1":5}`,
	"trailing dot":          `{"f0":"ok","junk":1.,"f1":5}`,
}

func TestAMalformedValueInAnUnwantedFieldIsStillRejected(t *testing.T) {
	for name, doc := range skipCases {
		t.Run(name, func(t *testing.T) {
			var got, want skipNarrow
			err := Unmarshal([]byte(doc), &got)
			stdErr := stdjson.Unmarshal([]byte(doc), &want)
			if stdErr == nil {
				t.Fatalf("the case is not malformed to encoding/json, so it "+
					"proves nothing: %s", doc)
			}
			if err == nil {
				t.Errorf("accepted a document encoding/json rejects\n"+
					"  document %s\n  stdlib   %v", doc, stdErr)
			}
		})
	}
}

// Invalid UTF-8 inside a skipped string is NOT an error, in either library:
// encoding/json replaces it on decode and never rejects a document for it. Kept
// as a case so that a future strictness change has to answer for it here rather
// than discovering it in somebody's fuzz corpus.
func TestInvalidUTF8InAnUnwantedFieldIsAccepted(t *testing.T) {
	const doc = "{\"f0\":\"ok\",\"junk\":\"a\xffb\",\"f1\":5}"
	var got, want skipNarrow
	err := Unmarshal([]byte(doc), &got)
	if stdErr := stdjson.Unmarshal([]byte(doc), &want); stdErr != nil {
		t.Fatalf("encoding/json now rejects invalid UTF-8 in a skipped "+
			"string; this test's premise is gone: %v", stdErr)
	}
	if err != nil {
		t.Errorf("rejected a document encoding/json accepts: %v", err)
	}
	if got != want {
		t.Errorf("decoded %+v, encoding/json decoded %+v", got, want)
	}
}

// The control: the same shape with a well-formed `junk` decodes, and decodes
// the two named fields. Without it every case above would still pass if
// Unmarshal rejected everything.
func TestAWellFormedUnwantedFieldIsSkipped(t *testing.T) {
	for name, doc := range map[string]string{
		"literal": `{"f0":"ok","junk":true,"f1":5}`,
		"null":    `{"f0":"ok","junk":null,"f1":5}`,
		"number":  `{"f0":"ok","junk":1.5e10,"f1":5}`,
		"string":  `{"f0":"ok","junk":"a\"b\n","f1":5}`,
		"array":   `{"f0":"ok","junk":[1,2,3],"f1":5}`,
		"object":  `{"f0":"ok","junk":{"a":1,"b":[true,null]},"f1":5}`,
		"deep":    `{"f0":"ok","junk":{"a":{"b":{"c":[1,{"d":2}]}}},"f1":5}`,
		"empties": `{"f0":"ok","junk":{},"junk2":[],"f1":5}`,
		"unicode": `{"f0":"ok","junk":"é😀","f1":5}`,
	} {
		t.Run(name, func(t *testing.T) {
			// The PREMISE, asserted rather than assumed. Every case here is
			// supposed to be well-formed, and the old version simply returned
			// when both sides errored -- so a malformed case passed silently,
			// asserting nothing. That is the hole `01234` came through: the
			// case was corrected, the detector that let it in was not.
			if !stdjson.Valid([]byte(doc)) {
				t.Fatalf("this case is not well-formed JSON, so it cannot test "+
					"that a well-formed skipped value is skipped: %s", doc)
			}
			var got, want skipNarrow
			stdErr := stdjson.Unmarshal([]byte(doc), &want)
			err := Unmarshal([]byte(doc), &got)
			if (err == nil) != (stdErr == nil) {
				t.Fatalf("disagreed with encoding/json\n  document %s\n"+
					"  ours   %v\n  stdlib %v", doc, err, stdErr)
			}
			if err != nil {
				t.Fatalf("both rejected a well-formed document: %v", err)
			}
			if got != want {
				t.Errorf("decoded %+v, encoding/json decoded %+v", got, want)
			}
			if got.F0 != "ok" || got.F1 != 5 {
				t.Errorf("the named fields did not survive the skip: %+v", got)
			}
		})
	}
}

// The OTHER skip, the one the entry above was actually about.
//
// `compileLeafArray` and `compileArray` step over JSON array elements past the
// Go array's length, and they carry the same `strictSkip` branch as the
// unknown-field skip. The tests above do not reach it -- they go through
// `compileStruct` -- so the sentence in docs/wrong.md claiming the coverage gap
// was closed was true of one branch and false of the branch the entry named.
//
// It also matters more than the entry concluded. The entry's four probes --
// `[0,0,0,tru]`, `[0,0,0,01]`, `[0,0,0,"a`, `[0,0,0,]` -- are all caught by the
// index whichever skip runs, which is what made the branch look dead. Every one
// of them puts the fault at the TOP level of the excess element. One container
// deeper and the index cannot see it:
//
//	[0,0,0,[1,2,]]           jumping ACCEPTS, stdlib rejects
//	[0,0,0,[00]]             jumping ACCEPTS
//	[0,0,0,{"a":[1,2,]}]     jumping ACCEPTS
//	[0,0,0,{"a":{"b":[00]}}] jumping ACCEPTS
//
// Both element kinds are covered because they compile to different code:
// `[3]int` takes the scalar fast path, `[3]inner` takes the general one.
func TestAMalformedExcessArrayElementIsStillRejected(t *testing.T) {
	type inner struct {
		A int `json:"a"`
	}
	// THE FIRST THREE ELEMENTS MUST DECODE, or the destination errors before
	// the excess element is reached and the test asserts the wrong error.
	//
	// The first version used `[0,0,0,<excess>]` for both destinations. For
	// `[3]int` that is right; for `[3]struct{A int}` element 0 is already a
	// type error, so `Unmarshal` returned non-nil before the skip ever ran and
	// the general branch stayed green under its own mutation. The suite has
	// two array-excess branches and only one was covered -- which is the same
	// shape of mistake as the entry this test was written to correct.
	for name, tail := range map[string]string{
		// Top level of the excess element: caught by the index too.
		"bare word":     `tru`,
		"bad number":    `01`,
		"empty element": ``,
		// One container deeper: only the validating skip catches these.
		"nested trailing comma": `[1,2,]`,
		"nested bad number":     `[00]`,
		"object with bad array": `{"a":[1,2,]}`,
		"twice nested number":   `{"a":{"b":[00]}}`,
	} {
		t.Run(name, func(t *testing.T) {
			for _, dst := range []struct {
				kind, head string
				make       func() any
			}{
				{"leaf [3]int", `0,0,0,`, func() any {
					return &struct {
						Arr [3]int `json:"arr"`
					}{}
				}},
				{"general [3]struct", `{"a":1},{"a":2},{"a":3},`, func() any {
					return &struct {
						Arr [3]inner `json:"arr"`
					}{}
				}},
			} {
				doc := `{"arr":[` + dst.head + tail + `]}`
				if stdErr := stdjson.Unmarshal([]byte(doc), dst.make()); stdErr == nil {
					t.Fatalf("%s: encoding/json accepts this, so it proves "+
						"nothing: %s", dst.kind, doc)
				}
				if err := Unmarshal([]byte(doc), dst.make()); err == nil {
					t.Errorf("%s: accepted a document encoding/json rejects: %s",
						dst.kind, doc)
				}
			}
		})
	}
}

// And the control for it: a WELL-FORMED excess element is stepped over, the Go
// array keeps the elements it has room for, and nothing errors.
func TestAWellFormedExcessArrayElementIsSkipped(t *testing.T) {
	for name, doc := range map[string]string{
		"scalar": `{"arr":[1,2,3,4]}`,
		"array":  `{"arr":[1,2,3,[4,5]]}`,
		"object": `{"arr":[1,2,3,{"a":{"b":[1,2]}}]}`,
		"string": `{"arr":[1,2,3,"a\"b"]}`,
	} {
		t.Run(name, func(t *testing.T) {
			if !stdjson.Valid([]byte(doc)) {
				t.Fatalf("this case is not well-formed JSON: %s", doc)
			}
			var got, want struct {
				Arr [3]int `json:"arr"`
			}
			stdErr := stdjson.Unmarshal([]byte(doc), &want)
			err := Unmarshal([]byte(doc), &got)
			if (err == nil) != (stdErr == nil) {
				t.Fatalf("disagreed with encoding/json\n  document %s\n"+
					"  ours   %v\n  stdlib %v", doc, err, stdErr)
			}
			if got != want {
				t.Errorf("decoded %v, encoding/json decoded %v", got.Arr, want.Arr)
			}
			if want.Arr != [3]int{1, 2, 3} {
				t.Fatalf("encoding/json decoded %v, so this case is not testing "+
					"what it says", want.Arr)
			}
		})
	}
}

// THE TABLE'S SIZE AND ITS PARTITION ARE BOTH PINNED.
//
// `skipCases` had neither. Delete thirteen of the nineteen and the suite stays
// green; the six that the index pass does NOT catch are the entire reason this
// file exists, and nothing said which six they are. The count was already
// wrong twice in prose by the file's own account, and wrong a third time in
// docs/wrong.md, precisely because it was only ever checkable by hand-mutating
// `decoder.go`.
//
// The partition is the load-bearing half. `indexBlind` names the cases the
// structural index cannot see -- commas are not indexed at all (structural.go,
// structSet is "{}[]") and no number's syntax is checked at index time -- so
// these are the ones a jumping skip would accept. If a case moves between the
// two halves, either the index changed or the fixture did, and both are worth
// stopping for.
//
// This does NOT re-derive the partition by mutating the decoder; a test cannot
// rewrite its own package. It pins the answer that mutation produced, so the
// next person compares against a written-down list instead of rediscovering it.
func TestTheSkipTableIsTheSizeAndShapeItIsDocumentedToBe(t *testing.T) {
	const want = 19
	if len(skipCases) != want {
		t.Errorf("skipCases holds %d cases, want %d. Every count in "+
			"docs/wrong.md's \"The shape nobody measured\" is stated against "+
			"this number; changing it silently is how that entry came to carry "+
			"seven false statements", len(skipCases), want)
	}

	// The six the index pass does not catch, measured by replacing
	// `validateValue` with `skipValue` in decoder.go's three strictSkip
	// branches and recording which subtests went red.
	indexBlind := map[string]bool{
		"trailing comma":        true,
		"deep trailing comma":   true,
		"deep bad number":       true,
		"double comma":          true,
		"object trailing comma": true,
		"missing colon":         true,
	}
	for name := range indexBlind {
		if _, ok := skipCases[name]; !ok {
			t.Errorf("%q is named as one of the six the index misses and is "+
				"not in the table at all", name)
		}
	}
	if got := len(indexBlind); got != 6 {
		t.Errorf("the index-blind list holds %d, want 6", got)
	}

	// AND EVERY CASE IS ACTUALLY REJECTED, by us and by encoding/json alike.
	// A case that both accept is not a malformed document and belongs in some
	// other table; one that only we reject is a divergence, not a fault.
	for name, doc := range skipCases {
		var into skipNarrow
		ours := Unmarshal([]byte(doc), &into)
		var v any
		std := stdjson.Unmarshal([]byte(doc), &v)
		if ours == nil {
			t.Errorf("%q: this package accepts %s", name, doc)
		}
		if std == nil {
			t.Errorf("%q: encoding/json ACCEPTS %s, so it is not a malformed "+
				"document and does not belong in this table", name, doc)
		}
	}
}
