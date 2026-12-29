package data

import (
	"testing"

	"github.com/langgenius/dify-enterprise/pkg/access"
)

func TestStringToSubjectType(t *testing.T) {
	repo := &webAppACLRepo{}

	tests := []struct {
		name    string
		in      string
		want    access.SubjectType
		wantErr bool
	}{
		{name: "account", in: access.SubjectTypeAccount.String(), want: access.SubjectTypeAccount},
		{name: "group", in: access.SubjectTypeGroup.String(), want: access.SubjectTypeGroup},
		{name: "proto-style value rejected", in: "SUBJECT_TYPE_ACCOUNT", wantErr: true},
		{name: "empty rejected", in: "", wantErr: true},
		{name: "unknown rejected", in: "owner", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := repo.StringToSubjectType(tt.in)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("expected error for %q, got nil", tt.in)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tt.want {
				t.Fatalf("got %q, want %q", got, tt.want)
			}
		})
	}
}
