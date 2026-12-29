package textguard

import (
	"errors"
	"testing"
)

func TestNormalizeName(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    string
		wantErr error
	}{
		{"plain ascii", "admin", "admin", nil},
		{"ascii with space", "  John Doe  ", "John Doe", nil},
		{"pure cyrillic allowed", "Иван", "Иван", nil},
		{"pure japanese allowed", "山田太郎", "山田太郎", nil},
		{"japanese with latin", "Yamada 山田", "Yamada 山田", nil},
		{"empty", "   ", "", ErrEmpty},
		// Cyrillic "і" (U+0456) mixed with Latin — homoglyph impersonation.
		{"cyrillic homoglyph in admin", "adm\u0456n", "", ErrMixedScript},
		// Zero-width space injection.
		{"zero width space", "adm\u200bin", "", ErrInvisible},
		// Right-to-left override.
		{"rtl override", "adm\u202ein", "", ErrInvisible},
		// No-break space.
		{"no break space", "John\u00a0Doe", "", ErrInvisible},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := NormalizeName(tt.input)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("NormalizeName(%q) err = %v, want %v", tt.input, err, tt.wantErr)
			}
			if tt.wantErr == nil && got != tt.want {
				t.Fatalf("NormalizeName(%q) = %q, want %q", tt.input, got, tt.want)
			}
		})
	}
}

func TestNormalizeEmail(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    string
		wantErr error
	}{
		{"plain", "Test@Example.com", "test@example.com", nil},
		{"trim", "  user@example.com ", "user@example.com", nil},
		{"missing at", "userexample.com", "", ErrInvalidEmail},
		{"empty local", "@example.com", "", ErrInvalidEmail},
		{"empty domain", "user@", "", ErrInvalidEmail},
		// Cyrillic "а" (U+0430) in "gmаil" — homoglyph impersonation.
		{"cyrillic homoglyph domain", "test@gm\u0430il.com", "", ErrMixedScript},
		{"zero width", "us\u200ber@example.com", "", ErrInvisible},
		{"email with space", "aa @bb.com", "", ErrInvalidEmail},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := NormalizeEmail(tt.input)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("NormalizeEmail(%q) err = %v, want %v", tt.input, err, tt.wantErr)
			}
			if tt.wantErr == nil && got != tt.want {
				t.Fatalf("NormalizeEmail(%q) = %q, want %q", tt.input, got, tt.want)
			}
		})
	}
}
