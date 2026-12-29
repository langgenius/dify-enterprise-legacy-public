package scheduler

import (
	"testing"
	"time"
)

func TestDurationToCron(t *testing.T) {
	tests := []struct {
		name     string
		input    time.Duration
		expected string
	}{
		{"zero falls back to default", 0, "*/20 * * * * *"},
		{"negative falls back to default", -5 * time.Second, "*/20 * * * * *"},
		{"20 seconds", 20 * time.Second, "*/20 * * * * *"},
		{"30 seconds", 30 * time.Second, "*/30 * * * * *"},
		{"1 minute", time.Minute, "0 */1 * * * *"},
		{"5 minutes", 5 * time.Minute, "0 */5 * * * *"},
		{"10 minutes", 10 * time.Minute, "0 */10 * * * *"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := DurationToCron(tt.input)
			if got != tt.expected {
				t.Errorf("DurationToCron(%v) = %q, want %q", tt.input, got, tt.expected)
			}
		})
	}
}
