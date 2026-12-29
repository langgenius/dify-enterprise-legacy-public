package redact

import "testing"

func TestHiddenJudgement(t *testing.T) {
	tests := []struct {
		name     string
		newValue string
		oldValue string
		want     string
	}{
		{
			name:     "preserves old value on RedactedInput",
			newValue: RedactedInput,
			oldValue: "real-secret",
			want:     "real-secret",
		},
		{
			name:     "preserves old value on case-insensitive RedactedInput",
			newValue: "[__hidden__]",
			oldValue: "real-secret",
			want:     "real-secret",
		},
		{
			name:     "preserves old value on RedactedOutput",
			newValue: RedactedOutput,
			oldValue: "real-secret",
			want:     "real-secret",
		},
		{
			name:     "preserves empty old value when RedactedOutput echoed back",
			newValue: RedactedOutput,
			oldValue: "",
			want:     "",
		},
		{
			name:     "updates to new non-redacted value",
			newValue: "updated-secret",
			oldValue: "real-secret",
			want:     "updated-secret",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := HiddenJudgement(tt.newValue, tt.oldValue); got != tt.want {
				t.Errorf("HiddenJudgement(%q, %q) = %q, want %q", tt.newValue, tt.oldValue, got, tt.want)
			}
		})
	}
}
