package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
)

// Reject duplicate JSON keys, which encoding/json would otherwise silently
// replace. Both the raw sample and its decoded metadata must be unambiguous.
func decode(data []byte, value any) error {
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	var walk func() error
	walk = func() error {
		t, e := d.Token()
		if e != nil {
			return e
		}
		if delim, ok := t.(json.Delim); ok {
			switch delim {
			case '{':
				seen := map[string]bool{}
				for d.More() {
					key, e := d.Token()
					if e != nil {
						return e
					}
					name, ok := key.(string)
					if !ok || seen[name] {
						return fmt.Errorf("duplicate/invalid JSON key %q", key)
					}
					seen[name] = true
					if e = walk(); e != nil {
						return e
					}
				}
			case '[':
				for d.More() {
					if e = walk(); e != nil {
						return e
					}
				}
			default:
				return fmt.Errorf("unexpected JSON delimiter")
			}
			_, e = d.Token()
			return e
		}
		return nil
	}
	if e := walk(); e != nil {
		return e
	}
	if _, e := d.Token(); e != io.EOF {
		return fmt.Errorf("trailing JSON data")
	}
	return json.Unmarshal(data, value)
}
func equalJSON(a, b json.RawMessage) bool {
	var x, y any
	parse := func(data []byte, value *any) error {
		if e := decode(data, new(any)); e != nil {
			return e
		}
		d := json.NewDecoder(bytes.NewReader(data))
		d.UseNumber()
		return d.Decode(value)
	}
	return parse(a, &x) == nil && parse(b, &y) == nil && reflect.DeepEqual(x, y)
}
func hash(data []byte) string { v := sha256.Sum256(data); return hex.EncodeToString(v[:]) }
func isSHA(s string) bool {
	b, e := hex.DecodeString(s)
	return e == nil && len(b) == 32 && strings.ToLower(s) == s
}
func isChecksum(s string) bool {
	b, e := hex.DecodeString(s)
	return e == nil && len(b) == 8 && strings.ToLower(s) == s
}

type sessionFiles struct{ root, originalRoot string }

func (f *sessionFiles) read(name string) ([]byte, error) {
	if !filepath.IsLocal(name) || filepath.Clean(name) != name {
		return nil, fmt.Errorf("unsafe evidence path %q", name)
	}
	path, e := filepath.EvalSymlinks(filepath.Join(f.root, name))
	if e != nil {
		return nil, e
	}
	rel, e := filepath.Rel(f.root, path)
	if e != nil || !filepath.IsLocal(rel) {
		return nil, fmt.Errorf("evidence path escapes session: %s", name)
	}
	file, e := os.Open(path)
	if e != nil {
		return nil, e
	}
	defer file.Close()
	st, e := file.Stat()
	if e != nil {
		return nil, e
	}
	if !st.Mode().IsRegular() {
		return nil, fmt.Errorf("evidence is not a regular file: %s", name)
	}
	// A 250 ms comparison trace with full observations stays under ~6 KiB per
	// row, so 256 MiB covers multi-hour groups while still bounding memory.
	const limit = 256 << 20
	data, e := io.ReadAll(io.LimitReader(file, limit+1))
	if e == nil && len(data) > limit {
		e = fmt.Errorf("evidence file exceeds 256 MiB: %s", name)
	}
	return data, e
}
func (f *sessionFiles) json(name string, value any) error {
	data, e := f.read(name)
	if e != nil {
		return e
	}
	if e = decode(data, value); e != nil {
		return fmt.Errorf("%s: %w", name, e)
	}
	return nil
}
func (f *sessionFiles) recordedPath(recorded, relative string) error {
	// Archived sessions can move. All absolute result references must still
	// share one original directory; actual reads always use this session root.
	suffix := string(filepath.Separator) + relative
	if !filepath.IsAbs(recorded) || filepath.Clean(recorded) != recorded || !strings.HasSuffix(recorded, suffix) {
		return fmt.Errorf("result path disagrees with job folder: %q", recorded)
	}
	original := strings.TrimSuffix(recorded, suffix)
	if f.originalRoot == "" {
		f.originalRoot = original
	}
	if original != f.originalRoot {
		return fmt.Errorf("records refer to different sessions")
	}
	return nil
}
