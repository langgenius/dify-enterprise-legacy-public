package biz

import "testing"

func TestIsRBACEnabled(t *testing.T) {
	tests := []struct {
		name string
		env  string
		want bool
	}{
		{name: "empty", env: "", want: false},
		{name: "false", env: "false", want: false},
		{name: "true", env: "true", want: true},
		{name: "one", env: "1", want: true},
		{name: "invalid", env: "enabled", want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv(envRBACEnabled, tt.env)
			if got := IsRBACEnabled(); got != tt.want {
				t.Fatalf("IsRBACEnabled() = %v, want %v", got, tt.want)
			}
		})
	}
}
