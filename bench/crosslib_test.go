package bench

import (
	stdjson "encoding/json"

	"fmt"
	ours "github.com/sebishogun/simdjson"
	"testing"
)

// crossNarrow names two fields; every fault below sits in `junk`, which it
// does not name, so a decoder only meets the fault if it validates what it
// skips.
type crossNarrow struct {
	F0 string `json:"f0"`
	F1 int64  `json:"f1"`
}

// crossCases is the twelve-document conformance table from docs/wrong.md,
// "The 1.66x behind goccy that was goccy not doing the work", AS A FIXTURE.
//
// It had none. The table was built by hand for the comparison and not kept,
// so nothing could contradict it -- and a wrong count ("nine documents") lived
// in the entry beside it for as long as the entry existed, because there was
// no way to re-run the thing it described. A cross-library table worth citing
// is worth committing.
var crossCases = map[string]string{
	"bad number 01":       `{"f0":"ok","junk":01,"f1":5}`,
	"bare minus":          `{"f0":"ok","junk":-,"f1":5}`,
	"trailing dot":        `{"f0":"ok","junk":1.,"f1":5}`,
	"bad literal tru":     `{"f0":"ok","junk":tru,"f1":5}`,
	"raw tab in a string": "{\"f0\":\"ok\",\"junk\":\"a\tb\",\"f1\":5}",
	"bad escape":          `{"f0":"ok","junk":"a\qb","f1":5}`,
	"missing colon":       `{"f0":"ok","junk":{"a" 1},"f1":5}`,
	"double comma":        `{"f0":"ok","junk":[1,,2],"f1":5}`,
	"trailing comma":      `{"f0":"ok","junk":{"a":1,},"f1":5}`,
	"lone surrogate":      `{"f0":"ok","junk":"\ud800","f1":5}`,
	"bad UTF-8":           "{\"f0\":\"ok\",\"junk\":\"a\xffb\",\"f1\":5}",
	"nested bad number":   `{"f0":"ok","junk":[1,2,00],"f1":5}`,
}

// THIS PACKAGE AGREES WITH encoding/json ON ALL TWELVE.
//
// That is the load-bearing claim of the entry, and the only one that is ours
// to keep: a document encoding/json rejects, we reject, and one it accepts we
// accept. The other libraries' columns are RECORDED rather than asserted --
// pinning goccy's or sonic's verdicts here would make this test a dependency
// version pin, and their behaviour is their business. What the entry says
// about them is re-runnable now, which is the point.
func TestThisPackageAgreesWithEncodingJSONOnAllTwelve(t *testing.T) {
	if len(crossCases) != 12 {
		t.Fatalf("crossCases holds %d documents; the entry it comes from says "+
			"twelve, and every count in it is stated against that", len(crossCases))
	}
	// TEN OF THE TWELVE ARE MALFORMED TO encoding/json. The other two are
	// accepted by every library including stdlib, and are in the table to show
	// that the agreement is not vacuous -- a table of documents everyone
	// rejects proves nothing about who validates what.
	//
	// This is pinned per case because "we agree with stdlib" holds trivially
	// once a document stops being malformed. Measured: replacing
	// `[1,2,00]` with `[1,2,0]` makes the case VALID, both accept it, the
	// agreement assertion still passes and the disagreement counter is still
	// satisfied by the other rows -- so the case degrades to nothing and the
	// suite stays green.
	stdAccepts := map[string]bool{"lone surrogate": true, "bad UTF-8": true}

	for name, doc := range crossCases {
		t.Run(name, func(t *testing.T) {
			var mine, std crossNarrow
			ourErr := ours.Unmarshal([]byte(doc), &mine)
			stdErr := stdjson.Unmarshal([]byte(doc), &std)
			if want := stdAccepts[name]; (stdErr == nil) != want {
				verb := "rejects"
				if stdErr == nil {
					verb = "ACCEPTS"
				}
				t.Fatalf("encoding/json %s %q, and this case is recorded as the "+
					"opposite. A case that stops being malformed makes every "+
					"assertion below hold trivially", verb, doc)
			}
			switch {
			case stdErr != nil && ourErr == nil:
				t.Errorf("encoding/json rejects %q and this package accepts it. "+
					"The fault is inside a field the struct does not name, so "+
					"this is the skip failing to validate what it steps over",
					doc)
			case stdErr == nil && ourErr != nil:
				t.Errorf("encoding/json accepts %q and this package rejects it "+
					"(%v). A divergence in this direction is a document a "+
					"caller can no longer read", doc, ourErr)
			}
		})
	}
}

// TestRecordTheCrossLibraryTable prints the table the record cites, so the
// comparison can be re-taken instead of trusted.
//
// It asserts nothing about the other libraries on purpose -- see above -- but
// it does assert that they DISAGREE with each other somewhere, because a run
// in which all four agree means the fixture stopped being malformed (a
// dependency changed, or an escape in this file was mangled) and the printed
// table would be worthless.
func TestRecordTheCrossLibraryTable(t *testing.T) {
	type lib struct {
		name string
		f    func([]byte, any) error
	}
	libs := []lib{}
	for _, u := range unmarshalers {
		libs = append(libs, lib{u.lib, u.f})
	}
	disagreements := 0
	for name, doc := range crossCases {
		var row string
		first := -1
		for _, l := range libs {
			var into crossNarrow
			rejected := l.f([]byte(doc), &into) != nil
			verdict := "accept"
			if rejected {
				verdict = "REJECT"
			}
			row += fmt.Sprintf("  %-7s %s", l.name, verdict)
			b := 0
			if rejected {
				b = 1
			}
			if first < 0 {
				first = b
			} else if b != first {
				disagreements++
			}
		}
		t.Logf("%-20s%s", name, row)
	}
	if disagreements == 0 {
		t.Error("every library agreed on every document. These are malformed " +
			"documents chosen because the libraries DISAGREE about them; if " +
			"they now agree, either a dependency changed or the fixture's " +
			"escapes were mangled, and the table this prints is worthless")
	}
}
