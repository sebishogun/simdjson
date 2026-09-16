package main

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func writeRepeatCorpus(t *testing.T, root, corpus string, document []byte) string {
	t.Helper()
	path := filepath.Join(root, "testdata", "bench", "corpus", corpus+".json.gz")
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	gz := gzip.NewWriter(file)
	if _, err = gz.Write(document); err != nil {
		t.Fatal(err)
	}
	if err = gz.Close(); err != nil {
		t.Fatal(err)
	}
	if err = file.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestRepeatDimensions(t *testing.T) {
	for _, tc := range []struct{ document, requested, copies, actual uint64 }{
		{7, 1, 1, 9}, {7, 9, 1, 9}, {7, 10, 2, 17}, {7, 17, 2, 17},
		{maxCPPInputBytes - 2, maxCPPInputBytes, 1, maxCPPInputBytes},
		{1, maxCPPInputBytes, (maxCPPInputBytes - 1) / 2, maxCPPInputBytes},
	} {
		copies, actual, err := repeatDimensions(tc.document, tc.requested)
		if err != nil || copies != tc.copies || actual != tc.actual {
			t.Fatalf("%+v: got %d/%d %v", tc, copies, actual, err)
		}
	}
	for _, tc := range [][2]uint64{
		{0, 1}, {1, 0}, {1, maxCPPInputBytes + 1}, {maxCPPInputBytes - 1, 1},
		{1, ^uint64(0)}, {^uint64(0), 1}, {3, maxCPPInputBytes},
	} {
		if _, _, err := repeatDimensions(tc[0], tc[1]); err == nil {
			t.Fatalf("accepted invalid/rounded-over-limit sizes %v", tc)
		}
	}
}

func TestCPPRepeatWholeDocumentsDeterministically(t *testing.T) {
	for _, corpus := range []string{"canada", "twitter"} {
		t.Run(corpus, func(t *testing.T) {
			root, work := t.TempDir(), t.TempDir()
			// Keep whitespace and numeric spelling: generation must not decode and
			// remarshal the source or splice a selected inner array.
			document := []byte(" \n{\"n\":1.2300e2,\"s\":\"x\\u0061\"}\n")
			source := writeRepeatCorpus(t, root, corpus, document)
			requested := uint64(2*(len(document)+1) + 2) // one byte above two copies
			meta, path, err := generateCPPRepeat(root, work, corpus, requested)
			if err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			want := append([]byte{'['}, bytes.Join([][]byte{document, document, document}, []byte{','})...)
			want = append(want, ']')
			if !bytes.Equal(data, want) {
				t.Fatalf("source bytes changed: %q", data)
			}
			var docs []json.RawMessage
			if err = json.Unmarshal(data, &docs); err != nil || len(docs) != 3 {
				t.Fatalf("invalid whole-document array: %v %d", err, len(docs))
			}
			if meta.Copies != 3 || meta.ActualBytes != uint64(len(data)) || meta.ActualBytes < requested || meta.RequestedBytes != requested || meta.DocumentBytes != uint64(len(document)) {
				t.Fatalf("wrong provenance: %+v", meta)
			}
			h := sha256.Sum256(data)
			dh := sha256.Sum256(document)
			sourceHash, err := fileHash(source)
			if err != nil {
				t.Fatal(err)
			}
			if meta.SHA256 != hex.EncodeToString(h[:]) || meta.DocumentSHA256 != hex.EncodeToString(dh[:]) || meta.SourceSHA256 != sourceHash {
				t.Fatal("provenance hashes differ")
			}
			// Corrupt an existing output: another preparation must regenerate from
			// the pinned source, without trusting a filename or byte length cache.
			if err = os.WriteFile(path, bytes.Repeat([]byte{'x'}, len(data)), 0600); err != nil {
				t.Fatal(err)
			}
			again, againPath, err := generateCPPRepeat(root, work, corpus, requested)
			if err != nil {
				t.Fatal(err)
			}
			againData, err := os.ReadFile(againPath)
			if err != nil {
				t.Fatal(err)
			}
			if againPath != path || !reflect.DeepEqual(meta, again) || !bytes.Equal(data, againData) {
				t.Fatal("preparations are not deterministic")
			}
			gotHash, gotSize, err := cppInputIdentity(path)
			if err != nil || gotHash != meta.SHA256 || gotSize != meta.ActualBytes {
				t.Fatalf("streamed identity: %s %d %v", gotHash, gotSize, err)
			}
		})
	}
}

func TestCPPRepeatProvenanceAndSharedPath(t *testing.T) {
	root, work := t.TempDir(), t.TempDir()
	writeRepeatCorpus(t, root, "canada", []byte(`{"n":1}`))
	o := options{root: root, work: work, suite: "cpp", cppRepeatCorpus: "canada", cppRepeatBytes: 10, cppName: "external"}
	p := plan{SourceIDs: map[string]string{}, ExpectedArtifacts: map[string]string{}}
	meta, err := prepareCPPRepeat(&p, &o)
	if err != nil {
		t.Fatal(err)
	}
	if o.cppName != "repeat-canada-10" || o.cppFile != filepath.Join(work, "corpus", "repeat-canada-10.json") {
		t.Fatalf("shared case path/name: %+v", o)
	}
	if p.ExpectedArtifacts[o.cppFile] != meta.SHA256 || p.ExpectedArtifacts[resolve(root, meta.Source)] != meta.SourceSHA256 || p.ExpectedArtifacts[o.cppFile+".provenance.json"] == "" {
		t.Fatal("source/generated/provenance files are not all pinned")
	}
	id := p.SourceIDs["input-generation/"+o.cppName]
	for _, field := range []string{repeatGenerator, "corpus:canada", "requested-bytes:10", "actual-bytes:17", "copies:2", meta.SourceSHA256, meta.DocumentSHA256} {
		if !strings.Contains(id, field) {
			t.Fatalf("missing provenance %q in %q", field, id)
		}
	}
	data, err := os.ReadFile(o.cppFile + ".provenance.json")
	if err != nil {
		t.Fatal(err)
	}
	var got repeatedCPPInput
	if err = json.Unmarshal(data, &got); err != nil || !reflect.DeepEqual(*meta, got) {
		t.Fatalf("sidecar: %+v %v", got, err)
	}
}

func TestCPPRepeatOptionErrors(t *testing.T) {
	valid := options{suite: "cpp", cppRepeatCorpus: "canada", cppRepeatBytes: 64 << 20}
	if err := validateCPPRepeatOptions(valid); err != nil {
		t.Fatal(err)
	}
	if err := validateCPPRepeatOptions(options{suite: "cpp", cppRepeatSet: true}); err == nil {
		t.Fatal("explicit empty repeat flags accepted")
	}
	for name, edit := range map[string]func(*options){
		"wrong suite":    func(o *options) { o.suite = "go" },
		"file conflict":  func(o *options) { o.cppFile = "input.json" },
		"unknown corpus": func(o *options) { o.cppRepeatCorpus = "numbers" },
		"empty corpus":   func(o *options) { o.cppRepeatCorpus = "" },
		"missing size":   func(o *options) { o.cppRepeatBytes = 0 },
		"at two GiB":     func(o *options) { o.cppRepeatBytes = 1 << 31 },
		"overflow":       func(o *options) { o.cppRepeatBytes = ^uint64(0) },
		"invalid name":   func(o *options) { o.cppName = "bad/name" },
	} {
		t.Run(name, func(t *testing.T) {
			o := valid
			edit(&o)
			if err := validateCPPRepeatOptions(o); err == nil {
				t.Fatal("invalid repeat options accepted")
			}
		})
	}
	// The CLI uses Uint64Var, so non-integers, infinities, negatives, and
	// values beyond uint64 are rejected before preparation can run.
	for _, size := range []string{"NaN", "Inf", "1.5", "-1", "18446744073709551616"} {
		fs := flag.NewFlagSet("repeat", flag.ContinueOnError)
		fs.SetOutput(io.Discard)
		var n uint64
		fs.Uint64Var(&n, "cpp-repeat-bytes", 0, "")
		if err := fs.Parse([]string{"-cpp-repeat-bytes", size}); err == nil {
			t.Fatalf("accepted size %q", size)
		}
	}
}

func TestCPPRepeatRejectsInvalidSourcesAndWrites(t *testing.T) {
	for _, document := range []string{"", " ", "1,2", "{}{}", `{"bad":}`} {
		root, work := t.TempDir(), t.TempDir()
		writeRepeatCorpus(t, root, "canada", []byte(document))
		if _, _, err := generateCPPRepeat(root, work, "canada", 10); err == nil {
			t.Fatalf("accepted invalid source %q", document)
		}
		files, err := os.ReadDir(work)
		if err != nil || len(files) != 0 {
			t.Fatalf("published an invalid fixture: %v %v", files, err)
		}
	}
	root := t.TempDir()
	path := writeRepeatCorpus(t, root, "twitter", []byte(`{"a":1}`))
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	data[len(data)-5] ^= 0xff
	if err = os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err = generateCPPRepeat(root, t.TempDir(), "twitter", 20); err == nil {
		t.Fatal("accepted corrupt gzip checksum")
	}
	sentinel := errors.New("write failed")
	if err = writeRepeatedArray(errorWriter{sentinel}, []byte(`{}`), 2); !errors.Is(err, sentinel) {
		t.Fatalf("write failure lost: %v", err)
	}
	if err = writeRepeatedArray(io.Discard, []byte(`{}`), 0); err == nil {
		t.Fatal("accepted zero copies")
	}
	if err = writeRepeatedArray(io.Discard, []byte(`{}`), ^uint64(0)); err == nil {
		t.Fatal("accepted overflowing copy count")
	}
}

type errorWriter struct{ err error }

func (w errorWriter) Write([]byte) (int, error) { return 0, w.err }

func TestCPPInputRejectsEmptyAndOversizedFiles(t *testing.T) {
	path := filepath.Join(t.TempDir(), "input")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err = validateCPPInputSize(path); err == nil {
		t.Fatal("empty input accepted")
	}
	// A sparse file checks the boundary without writing or reading gigabytes.
	if err = file.Truncate(int64(maxCPPInputBytes) + 1); err != nil {
		t.Fatal(err)
	}
	if err = validateCPPInputSize(path); err == nil {
		t.Fatal("oversized input accepted")
	}
	if err = validateCPPInputSize(filepath.Dir(path)); err == nil {
		t.Fatal("directory input accepted")
	}
}
