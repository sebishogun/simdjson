//go:build linux

package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

func lockSession() (func(), error) {
	cache, e := os.UserCacheDir()
	if e != nil {
		return nil, e
	}
	return lockAt(filepath.Join(cache, "simdjson-benchsession", "session.lock"))
}
func lockAt(path string) (func(), error) {
	if e := os.MkdirAll(filepath.Dir(path), 0700); e != nil {
		return nil, e
	}
	file, e := os.OpenFile(path, os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW, 0600)
	if e != nil {
		return nil, e
	}
	if e = syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); e != nil {
		file.Close()
		return nil, fmt.Errorf("another benchsession holds the exclusive measurement lock %s: %w", path, e)
	}
	// Do not remove this file on release: a replacement inode could allow two
	// simultaneous owners. flock is released by Close, including on process exit.
	if e = file.Truncate(0); e == nil {
		e = json.NewEncoder(file).Encode(map[string]any{"pid": os.Getpid(), "started": time.Now().UTC()})
	}
	if e != nil {
		file.Close()
		return nil, e
	}
	return func() { file.Close() }, nil
}
