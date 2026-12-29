package service

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestEnsureMaxSamples(t *testing.T) {
	tests := []struct {
		msg          string
		start        time.Time
		stop         time.Time
		step         time.Duration
		stepExpected time.Duration
	}{
		{"step too small, should be extended", time.Unix(0, 0), time.Unix(maxSamples*2, 0), time.Second * 1, (time.Second * maxSamples * 2) / maxSamples},
		{"legal step", time.Unix(0, 0), time.Unix(1000, 0), time.Second * 10, time.Second * 10},
	}
	for _, test := range tests {
		_, _, step := ensureMaxSamples(test.start, test.stop, test.step)
		assert.Equal(t, test.stepExpected, step, test.msg)
	}
}
