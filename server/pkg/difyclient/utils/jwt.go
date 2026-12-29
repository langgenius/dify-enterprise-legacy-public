package utils

import (
	"encoding/base64"
	"encoding/json"
	"strings"

	"github.com/langgenius/dify-enterprise/pkg/difyclient/errors"
)

// {"user_id":"8a893779-ed5d-4f54-9e0c-1b87cca75cc2","exp":1750157241,"iss":"SELF_HOSTED","sub":"Console API Passport"}
type DifyJWT struct {
	UserID string `json:"user_id"`
	Exp    int64  `json:"exp"`
	Iss    string `json:"iss"`
	Sub    string `json:"sub"`
}

func ParseDifyJWTToken(token string) (*DifyJWT, error) {
	token = strings.TrimPrefix(token, "Bearer ")
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return nil, errors.ErrInvalidJWTFormat
	}
	payloadSegment := parts[1]

	payloadBytes, err := base64.RawURLEncoding.DecodeString(payloadSegment)
	if err != nil {
		return nil, errors.ErrInvalidJWTFormat.WithCause(err)
	}

	var p DifyJWT
	if err := json.Unmarshal(payloadBytes, &p); err != nil {
		return nil, errors.ErrInvalidJWTFormat.WithCause(err)
	}
	return &p, nil
}
