package main

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
)

// The public Parse/Scan document-size limit (structural.go), including the
// brackets and separators added by the generator.
const maxCPPInputBytes uint64 = 1<<31 - 1

const repeatGenerator = "repeat-whole-document-array-v1"

type repeatedCPPInput struct {
	Generator      string `json:"generator"`
	Corpus         string `json:"corpus"`
	Source         string `json:"source"`
	SourceSHA256   string `json:"sourceSHA256"`
	DocumentBytes  uint64 `json:"documentBytes"`
	DocumentSHA256 string `json:"documentSHA256"`
	RequestedBytes uint64 `json:"requestedBytes"`
	ActualBytes    uint64 `json:"actualBytes"`
	Copies         uint64 `json:"copies"`
	File           string `json:"file"`
	SHA256         string `json:"sha256"`
}

func validateCPPRepeatOptions(o options) error {
	if o.cppRepeatCorpus == "" && o.cppRepeatBytes == 0 && !o.cppRepeatSet {
		return nil
	}
	if o.suite != "cpp" {
		return fmt.Errorf("-cpp-repeat-corpus and -cpp-repeat-bytes require -suite cpp")
	}
	if o.cppFile != "" {
		return fmt.Errorf("-cpp-file conflicts with -cpp-repeat-corpus/-cpp-repeat-bytes")
	}
	if o.cppRepeatCorpus != "canada" && o.cppRepeatCorpus != "twitter" {
		return fmt.Errorf("-cpp-repeat-corpus must be canada or twitter")
	}
	if o.cppRepeatBytes == 0 || o.cppRepeatBytes > maxCPPInputBytes {
		return fmt.Errorf("-cpp-repeat-bytes must be between 1 and %d", maxCPPInputBytes)
	}
	if o.cppName != "" && !regexp.MustCompile(`^[A-Za-z0-9_.-]+$`).MatchString(o.cppName) {
		return fmt.Errorf("invalid generated case name")
	}
	return nil
}

// For n whole documents of d bytes, [doc,doc,...] occupies n*(d+1)+1
// bytes. Integer ceiling division avoids float rounding and addition overflow.
// Even a request of one byte produces at least one complete document.
func repeatDimensions(document, requested uint64) (copies, actual uint64, err error) {
	if document == 0 || document > maxCPPInputBytes-2 || requested == 0 || requested > maxCPPInputBytes {
		return 0, 0, fmt.Errorf("repeated array document/request exceeds the Go input limit or is empty")
	}
	unit := document + 1
	copies = (requested - 1) / unit
	if (requested-1)%unit != 0 {
		copies++
	}
	if copies == 0 {
		copies = 1
	}
	if copies > (maxCPPInputBytes-1)/unit {
		return 0, 0, fmt.Errorf("whole-document rounding would exceed the %d-byte Go input limit", maxCPPInputBytes)
	}
	return copies, copies*unit + 1, nil
}

func prepareCPPRepeat(p *plan, o *options) (*repeatedCPPInput, error) {
	if err := validateCPPRepeatOptions(*o); err != nil {
		return nil, err
	}
	if o.cppRepeatCorpus == "" {
		return nil, fmt.Errorf("repeated corpus required")
	}
	meta, path, err := generateCPPRepeat(o.root, o.work, o.cppRepeatCorpus, o.cppRepeatBytes)
	if err != nil {
		return nil, err
	}
	if o.cppName == "" || o.cppName == "external" {
		o.cppName = fmt.Sprintf("repeat-%s-%d", o.cppRepeatCorpus, o.cppRepeatBytes)
	}
	o.cppFile = path
	metadataPath := path + ".provenance.json"
	if err = writeJSON(metadataPath, meta); err != nil {
		return nil, err
	}
	// Keep the existing version-1 benchsession schema: generation details live
	// in SourceIDs and in a pinned, machine-readable provenance sidecar.
	p.SourceIDs["input-generation/"+o.cppName] = fmt.Sprintf("%s corpus:%s requested-bytes:%d actual-bytes:%d copies:%d source:%s source-sha256:%s document-sha256:%s",
		meta.Generator, meta.Corpus, meta.RequestedBytes, meta.ActualBytes, meta.Copies, meta.Source, meta.SourceSHA256, meta.DocumentSHA256)
	p.ExpectedArtifacts[resolve(o.root, meta.Source)] = meta.SourceSHA256
	p.ExpectedArtifacts[path] = meta.SHA256
	if err = pin(p, o.root, metadataPath); err != nil {
		return nil, err
	}
	return meta, nil
}

func generateCPPRepeat(root, work, corpus string, requested uint64) (*repeatedCPPInput, string, error) {
	if err := validateCPPRepeatOptions(options{suite: "cpp", cppRepeatCorpus: corpus, cppRepeatBytes: requested}); err != nil {
		return nil, "", err
	}
	source := filepath.Join("testdata", "bench", "corpus", corpus+".json.gz")
	in, err := os.Open(filepath.Join(root, source))
	if err != nil {
		return nil, "", err
	}
	defer in.Close()
	sourceHash := sha256.New()
	gz, err := gzip.NewReader(io.TeeReader(in, sourceHash))
	if err != nil {
		return nil, "", err
	}
	// Retain one vendored document, never the complete repeated array. The
	// extra byte detects a source that cannot fit with its array brackets.
	document, readErr := io.ReadAll(io.LimitReader(gz, int64(maxCPPInputBytes-1)))
	closeErr := gz.Close()
	if readErr != nil {
		return nil, "", readErr
	}
	if closeErr != nil {
		return nil, "", closeErr
	}
	copies, actual, err := repeatDimensions(uint64(len(document)), requested)
	if err != nil {
		return nil, "", err
	}
	if !json.Valid(document) {
		return nil, "", fmt.Errorf("vendored %s corpus is not one complete JSON document", corpus)
	}
	// Reading to EOF verifies the gzip checksums. Check the compressed digest
	// against another file read before publishing its provenance.
	sourceDigest := hex.EncodeToString(sourceHash.Sum(nil))
	currentDigest, err := fileHash(filepath.Join(root, source))
	if err != nil {
		return nil, "", err
	}
	if currentDigest != sourceDigest {
		return nil, "", fmt.Errorf("vendored corpus changed during generation")
	}
	documentHash := sha256.Sum256(document)
	filename := fmt.Sprintf("repeat-%s-%d.json", corpus, requested)
	dir := filepath.Join(work, "corpus")
	if err = os.MkdirAll(dir, 0755); err != nil {
		return nil, "", err
	}
	out, err := os.CreateTemp(dir, ".repeat-*")
	if err != nil {
		return nil, "", err
	}
	defer os.Remove(out.Name())
	hash := sha256.New()
	buffer := bufio.NewWriterSize(io.MultiWriter(out, hash), 64<<10)
	if err = writeRepeatedArray(buffer, document, copies); err != nil {
		out.Close()
		return nil, "", err
	}
	if err = buffer.Flush(); err != nil {
		out.Close()
		return nil, "", err
	}
	st, statErr := out.Stat()
	closeErr = out.Close()
	if statErr != nil {
		return nil, "", statErr
	}
	if closeErr != nil {
		return nil, "", closeErr
	}
	if uint64(st.Size()) != actual {
		return nil, "", fmt.Errorf("generated array size mismatch")
	}
	path := filepath.Join(dir, filename)
	if err = os.Rename(out.Name(), path); err != nil {
		return nil, "", err
	}
	meta := &repeatedCPPInput{Generator: repeatGenerator, Corpus: corpus, Source: filepath.ToSlash(source), SourceSHA256: sourceDigest,
		DocumentBytes: uint64(len(document)), DocumentSHA256: hex.EncodeToString(documentHash[:]), RequestedBytes: requested,
		ActualBytes: actual, Copies: copies, File: filename, SHA256: hex.EncodeToString(hash.Sum(nil))}
	return meta, path, nil
}

func writeRepeatedArray(out io.Writer, document []byte, copies uint64) error {
	if copies == 0 || len(document) == 0 || uint64(len(document)) > maxCPPInputBytes-2 || copies > (maxCPPInputBytes-1)/(uint64(len(document))+1) || !json.Valid(document) {
		return fmt.Errorf("a positive repeat count and one valid source document are required")
	}
	if _, err := io.WriteString(out, "["); err != nil {
		return err
	}
	for i := uint64(0); i < copies; i++ {
		if i > 0 {
			if _, err := io.WriteString(out, ","); err != nil {
				return err
			}
		}
		if _, err := io.Copy(out, bytes.NewReader(document)); err != nil {
			return err
		}
	}
	_, err := io.WriteString(out, "]")
	return err
}

func validateCPPInputSize(path string) error {
	st, err := os.Stat(path)
	if err != nil {
		return err
	}
	if !st.Mode().IsRegular() || st.Size() <= 0 || uint64(st.Size()) > maxCPPInputBytes {
		return fmt.Errorf("C++ shared input must be a regular file of 1..%d bytes", maxCPPInputBytes)
	}
	return nil
}

func cppInputIdentity(path string) (string, uint64, error) {
	if err := validateCPPInputSize(path); err != nil {
		return "", 0, err
	}
	in, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer in.Close()
	before, err := in.Stat()
	if err != nil {
		return "", 0, err
	}
	h := sha256.New()
	n, err := io.Copy(h, in)
	if err != nil {
		return "", 0, err
	}
	after, err := os.Stat(path)
	if err != nil {
		return "", 0, err
	}
	if !os.SameFile(before, after) || n != before.Size() || n != after.Size() || !before.ModTime().Equal(after.ModTime()) {
		return "", 0, fmt.Errorf("C++ input changed while hashing")
	}
	return hex.EncodeToString(h.Sum(nil)), uint64(n), nil
}
