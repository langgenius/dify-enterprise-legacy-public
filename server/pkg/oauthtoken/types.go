package oauthtoken

import (
	"time"

	"github.com/google/uuid"
)

// AccessToken is the persistence-layer projection callers consume. AccountID
// is non-nil for dfoa_ (account-bound) tokens and nil for dfoe_ (external SSO)
// tokens — that null-ness is the variant signal.
type AccessToken struct {
	ID            uuid.UUID
	SubjectEmail  string
	SubjectIssuer string
	AccountID     *uuid.UUID
	Prefix        string
	ExpiresAt     time.Time
}
