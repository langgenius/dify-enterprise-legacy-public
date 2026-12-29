package trace

import (
	"testing"
)

func TestParseTraceparent(t *testing.T) {
	tests := []struct {
		name        string
		header      string
		wantTraceID string
		wantParent  string
		wantSampled bool
		wantErr     bool
	}{
		{
			name:        "valid traceparent with sampled",
			header:      "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01",
			wantTraceID: "4bf92f3577b34da6a3ce929d0e0e4736",
			wantParent:  "00f067aa0ba902b7",
			wantSampled: true,
			wantErr:     false,
		},
		{
			name:        "valid traceparent without sampled",
			header:      "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-00",
			wantTraceID: "4bf92f3577b34da6a3ce929d0e0e4736",
			wantParent:  "00f067aa0ba902b7",
			wantSampled: false,
			wantErr:     false,
		},
		{
			name:    "empty header",
			header:  "",
			wantErr: true,
		},
		{
			name:    "invalid format - missing parts",
			header:  "00-4bf92f3577b34da6a3ce929d0e0e4736",
			wantErr: true,
		},
		{
			name:    "invalid format - wrong trace_id length",
			header:  "00-4bf92f3577b34da6-00f067aa0ba902b7-01",
			wantErr: true,
		},
		{
			name:    "invalid trace_id - all zeros",
			header:  "00-00000000000000000000000000000000-00f067aa0ba902b7-01",
			wantErr: true,
		},
		{
			name:    "invalid span_id - all zeros",
			header:  "00-4bf92f3577b34da6a3ce929d0e0e4736-0000000000000000-01",
			wantErr: true,
		},
		{
			name:    "invalid version ff",
			header:  "ff-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01",
			wantErr: true,
		},
		{
			name:        "future version (forward compatible)",
			header:      "01-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01",
			wantTraceID: "4bf92f3577b34da6a3ce929d0e0e4736",
			wantParent:  "00f067aa0ba902b7",
			wantSampled: true,
			wantErr:     false,
		},
		{
			name:        "uppercase traceparent (case insensitive)",
			header:      "00-4BF92F3577B34DA6A3CE929D0E0E4736-00F067AA0BA902B7-01",
			wantTraceID: "4bf92f3577b34da6a3ce929d0e0e4736",
			wantParent:  "00f067aa0ba902b7",
			wantSampled: true,
			wantErr:     false,
		},
		{
			name:        "mixed case traceparent",
			header:      "00-4Bf92F3577b34Da6a3cE929d0E0e4736-00f067Aa0Ba902b7-01",
			wantTraceID: "4bf92f3577b34da6a3ce929d0e0e4736",
			wantParent:  "00f067aa0ba902b7",
			wantSampled: true,
			wantErr:     false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tc, err := ParseTraceparent(tt.header)
			if (err != nil) != tt.wantErr {
				t.Errorf("ParseTraceparent() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if tt.wantErr {
				return
			}
			if tc.TraceID != tt.wantTraceID {
				t.Errorf("TraceID = %v, want %v", tc.TraceID, tt.wantTraceID)
			}
			if tc.ParentID != tt.wantParent {
				t.Errorf("ParentID = %v, want %v", tc.ParentID, tt.wantParent)
			}
			if tc.Sampled != tt.wantSampled {
				t.Errorf("Sampled = %v, want %v", tc.Sampled, tt.wantSampled)
			}
			if tc.SpanID == "" {
				t.Error("SpanID should be generated")
			}
			if len(tc.SpanID) != 16 {
				t.Errorf("SpanID length = %d, want 16", len(tc.SpanID))
			}
		})
	}
}

func TestFormatTraceparent(t *testing.T) {
	tc := &TraceContext{
		TraceID: "4bf92f3577b34da6a3ce929d0e0e4736",
		SpanID:  "00f067aa0ba902b7",
		Sampled: true,
	}

	got := FormatTraceparent(tc)
	want := "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01"
	if got != want {
		t.Errorf("FormatTraceparent() = %v, want %v", got, want)
	}

	tc.Sampled = false
	got = FormatTraceparent(tc)
	want = "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-00"
	if got != want {
		t.Errorf("FormatTraceparent() = %v, want %v", got, want)
	}
}

func TestGenerateTraceID(t *testing.T) {
	id1 := GenerateTraceID()
	id2 := GenerateTraceID()

	if len(id1) != 32 {
		t.Errorf("GenerateTraceID() length = %d, want 32", len(id1))
	}
	if id1 == id2 {
		t.Error("GenerateTraceID() should generate unique IDs")
	}
	if id1 == "00000000000000000000000000000000" {
		t.Error("GenerateTraceID() should not return all zeros")
	}
}

func TestGenerateSpanID(t *testing.T) {
	id1 := GenerateSpanID()
	id2 := GenerateSpanID()

	if len(id1) != 16 {
		t.Errorf("GenerateSpanID() length = %d, want 16", len(id1))
	}
	if id1 == id2 {
		t.Error("GenerateSpanID() should generate unique IDs")
	}
	if id1 == "0000000000000000" {
		t.Error("GenerateSpanID() should not return all zeros")
	}
}

func TestNewTraceContext(t *testing.T) {
	tc := NewTraceContext()

	if len(tc.TraceID) != 32 {
		t.Errorf("TraceID length = %d, want 32", len(tc.TraceID))
	}
	if len(tc.SpanID) != 16 {
		t.Errorf("SpanID length = %d, want 16", len(tc.SpanID))
	}
	if !tc.Sampled {
		t.Error("Sampled should be true by default")
	}
}

func TestRoundTrip(t *testing.T) {
	original := NewTraceContext()

	header := FormatTraceparent(original)

	parsed, err := ParseTraceparent(header)
	if err != nil {
		t.Fatalf("ParseTraceparent() error = %v", err)
	}

	if parsed.TraceID != original.TraceID {
		t.Errorf("TraceID = %v, want %v", parsed.TraceID, original.TraceID)
	}
	if parsed.ParentID != original.SpanID {
		t.Errorf("ParentID = %v, want %v", parsed.ParentID, original.SpanID)
	}
	if parsed.Sampled != original.Sampled {
		t.Errorf("Sampled = %v, want %v", parsed.Sampled, original.Sampled)
	}
}
