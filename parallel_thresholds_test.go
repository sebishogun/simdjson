package simdjson

import "math"

// neverParallel is a threshold no input can reach, for tests that want the
// serial path.
//
// math.MaxInt, not a hardcoded 1<<62. The thresholds it is assigned to are
// `int`, and 1<<62 does not fit one on a 32-bit build -- so `GOARCH=386 go
// test` could not compile this package at all, and the 386 lane silently was
// not a lane. MaxInt is the same idea expressed at whatever the word size is:
// "larger than any length a slice on this machine can have".
const neverParallel = math.MaxInt
