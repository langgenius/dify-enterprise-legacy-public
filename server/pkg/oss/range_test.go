package oss

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestParseRange(t *testing.T) {
	const size = int64(100)

	tests := []struct {
		name          string
		header        string
		wantStart     int64
		wantLength    int64
		wantFull      bool // expect (nil, nil): serve full object
		wantUnsatisfy bool // expect errUnsatisfiableRange: 416
	}{
		{name: "no header", header: "", wantFull: true},
		{name: "bounded", header: "bytes=0-49", wantStart: 0, wantLength: 50},
		{name: "bounded middle", header: "bytes=10-19", wantStart: 10, wantLength: 10},
		{name: "single byte", header: "bytes=99-99", wantStart: 99, wantLength: 1},
		{name: "end clamped to size", header: "bytes=90-199", wantStart: 90, wantLength: 10},
		{name: "open ended", header: "bytes=40-", wantStart: 40, wantLength: 60},
		{name: "suffix", header: "bytes=-30", wantStart: 70, wantLength: 30},
		{name: "suffix larger than object", header: "bytes=-500", wantStart: 0, wantLength: 100},
		{name: "kaniko chunk shape", header: "bytes=0-5242879", wantStart: 0, wantLength: 100},
		{name: "start at size", header: "bytes=100-", wantUnsatisfy: true},
		{name: "start beyond size", header: "bytes=200-300", wantUnsatisfy: true},
		{name: "suffix zero", header: "bytes=-0", wantUnsatisfy: true},
		{name: "multi range ignored", header: "bytes=0-10,20-30", wantFull: true},
		{name: "non bytes unit ignored", header: "items=0-10", wantFull: true},
		{name: "garbage ignored", header: "bytes=abc-def", wantFull: true},
		{name: "end before start ignored", header: "bytes=50-10", wantFull: true},
		{name: "negative start ignored", header: "bytes=--5-10", wantFull: true},
		{name: "signed start ignored", header: "bytes=+5-10", wantFull: true},
		{name: "signed suffix ignored", header: "bytes=--5", wantFull: true},
		{name: "no dash ignored", header: "bytes=10", wantFull: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rng, err := parseRange(tt.header, size)
			if tt.wantUnsatisfy {
				assert.True(t, errors.Is(err, errUnsatisfiableRange))
				assert.Nil(t, rng)
				return
			}
			assert.NoError(t, err)
			if tt.wantFull {
				assert.Nil(t, rng)
				return
			}
			assert.NotNil(t, rng)
			assert.Equal(t, tt.wantStart, rng.start)
			assert.Equal(t, tt.wantLength, rng.length)
		})
	}
}

func TestParseRangeEmptyObject(t *testing.T) {
	rng, err := parseRange("bytes=0-", 0)
	assert.True(t, errors.Is(err, errUnsatisfiableRange))
	assert.Nil(t, rng)
}
