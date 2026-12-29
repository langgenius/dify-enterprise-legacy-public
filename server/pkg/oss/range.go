package oss

import (
	"errors"
	"strconv"
	"strings"
)

const bytesRangeUnit = "bytes="

var errUnsatisfiableRange = errors.New("requested range not satisfiable")

type httpRange struct {
	start  int64
	length int64
}

// parseRange resolves a single-range Range header against size.
// (nil, nil) means serve the full object — header absent, malformed,
// non-bytes unit, or multi-range; RFC 9110 allows ignoring Range.
// errUnsatisfiableRange means the range lies outside the object: respond 416.
func parseRange(header string, size int64) (*httpRange, error) {
	if !strings.HasPrefix(header, bytesRangeUnit) {
		return nil, nil
	}
	spec := strings.TrimSpace(strings.TrimPrefix(header, bytesRangeUnit))
	if spec == "" || strings.Contains(spec, ",") {
		return nil, nil
	}
	before, after, ok := strings.Cut(spec, "-")
	if !ok {
		return nil, nil
	}

	startStr := strings.TrimSpace(before)
	endStr := strings.TrimSpace(after)
	if startStr == "" {
		return parseSuffixRange(endStr, size)
	}
	return parseBoundedRange(startStr, endStr, size)
}

// "bytes=a-b" or "bytes=a-": from offset a to b (clamped) or object end.
func parseBoundedRange(startStr, endStr string, size int64) (*httpRange, error) {
	start, ok := parseBytePos(startStr)
	if !ok {
		return nil, nil
	}
	if start >= size {
		return nil, errUnsatisfiableRange
	}

	end := size - 1
	if endStr != "" {
		e, ok := parseBytePos(endStr)
		if !ok || e < start {
			return nil, nil
		}
		end = min(e, end)
	}
	return &httpRange{start: start, length: end - start + 1}, nil
}

// "bytes=-n": the last n bytes.
func parseSuffixRange(endStr string, size int64) (*httpRange, error) {
	n, ok := parseBytePos(endStr)
	if !ok {
		return nil, nil
	}
	n = min(n, size)
	if n == 0 { // explicit "-0" suffix, or any suffix on an empty object
		return nil, errUnsatisfiableRange
	}
	return &httpRange{start: size - n, length: n}, nil
}

// digits only per RFC 9110 grammar; bare strconv.ParseInt would accept a sign.
func parseBytePos(s string) (int64, bool) {
	if s == "" {
		return 0, false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return 0, false
		}
	}
	v, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return 0, false
	}
	return v, true
}
