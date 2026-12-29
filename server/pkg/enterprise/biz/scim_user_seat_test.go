package biz

import (
	"context"
	"log/slog"
	"net/http"
	"testing"

	"github.com/elimity-com/scim"
	serrors "github.com/elimity-com/scim/errors"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestSCIMCreateBlockedWhenSeatsExhausted pins the seat gate on the SCIM
// auto-provisioning path: when licensed seats are full, SCIM user creation must
// be refused before any account is created (same cap as the dashboard and
// admin-api member-create paths).
func TestSCIMCreateBlockedWhenSeatsExhausted(t *testing.T) {
	u := &SCIMUserUsecase{
		licenseUc:       seatExhaustedLicenseUc(t),
		adminMemberRepo: &fakeAdminMemberRepo{},
		logger:          slog.Default(),
	}

	_, err := u.Create(context.Background(), scim.ResourceAttributes{userNameAttr: "seat@example.com"})

	var scimErr serrors.ScimError
	require.ErrorAs(t, err, &scimErr)
	assert.Equal(t, http.StatusForbidden, scimErr.Status)
	assert.Equal(t, "licensed seats limit exceeded", scimErr.Detail)
}

// TestSCIMCreateExistingUserReturnsUniquenessNotSeatError pins gate-after-existence ordering: an existing-user re-POST hits uniqueness, not the seat gate, even when seats are exhausted.
func TestSCIMCreateExistingUserReturnsUniquenessNotSeatError(t *testing.T) {
	u := &SCIMUserUsecase{
		licenseUc:       seatExhaustedLicenseUc(t),
		adminMemberRepo: &fakeAdminMemberRepo{existingMember: &AdminMember{ID: "existing-id", Email: "seat@example.com"}},
		logger:          slog.Default(),
	}

	_, err := u.Create(context.Background(), scim.ResourceAttributes{userNameAttr: "seat@example.com"})

	assert.ErrorIs(t, err, serrors.ScimErrorUniqueness)
}
