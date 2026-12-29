package utils_test

import (
	"testing"

	"github.com/langgenius/dify-enterprise/pkg/difyclient/errors"
	"github.com/langgenius/dify-enterprise/pkg/difyclient/utils"
	"github.com/stretchr/testify/assert"
)

func TestParseDifyJWTToken(t *testing.T) {
	tests := []struct {
		name    string
		token   string
		want    *utils.DifyJWT
		wantErr error
	}{
		{
			name:  "valid token",
			token: "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJ1c2VyX2lkIjoiOGE4OTM3NzktZWQ1ZC00ZjU0LTllMGMtMWI4N2NjYTc1Y2MyIiwiZXhwIjoxNzUwMTU3MjQxLCJpc3MiOiJTRUxGX0hPU1RFRCIsInN1YiI6IkNvbnNvbGUgQVBJIFBhc3Nwb3J0In0.dummy",
			want: &utils.DifyJWT{
				UserID: "8a893779-ed5d-4f54-9e0c-1b87cca75cc2",
				Exp:    1750157241,
				Iss:    "SELF_HOSTED",
				Sub:    "Console API Passport",
			},
			wantErr: nil,
		},
		{
			name:    "invalid token format",
			token:   "invalid.token",
			want:    nil,
			wantErr: errors.ErrInvalidJWTFormat,
		},
		{
			name:    "invalid base64",
			token:   "header.invalid@base64.signature",
			want:    nil,
			wantErr: errors.ErrInvalidJWTFormat,
		},
		{
			name:    "invalid json payload",
			token:   "eyJhbGciOiJIUzI1NiJ9.invalid-json.signature",
			want:    nil,
			wantErr: errors.ErrInvalidJWTFormat,
		},
		{
			name:  "with bearer prefix",
			token: "Bearer eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJ1c2VyX2lkIjoiOGE4OTM3NzktZWQ1ZC00ZjU0LTllMGMtMWI4N2NjYTc1Y2MyIiwiZXhwIjoxNzUwMTU3MjQxLCJpc3MiOiJTRUxGX0hPU1RFRCIsInN1YiI6IkNvbnNvbGUgQVBJIFBhc3Nwb3J0In0.dummy",
			want: &utils.DifyJWT{
				UserID: "8a893779-ed5d-4f54-9e0c-1b87cca75cc2",
				Exp:    1750157241,
				Iss:    "SELF_HOSTED",
				Sub:    "Console API Passport",
			},
			wantErr: nil,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := utils.ParseDifyJWTToken(tt.token)
			if tt.wantErr != nil {
				assert.Error(t, err)
				assert.ErrorIs(t, err, tt.wantErr)
				assert.Nil(t, got)
			} else {
				assert.NoError(t, err)
				assert.Equal(t, tt.want, got)
			}
		})
	}
}
