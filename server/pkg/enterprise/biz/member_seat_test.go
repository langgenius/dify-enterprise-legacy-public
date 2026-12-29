package biz

import (
	"context"
	"testing"

	"github.com/langgenius/dify-enterprise/pkg/apis/license"
	eerrors "github.com/langgenius/dify-enterprise/pkg/enterprise/errors"
	"github.com/stretchr/testify/assert"
)

// seatExhaustedLicenseUc builds a real LicenseUsecase over faked repos whose
// SEAT license has every licensed seat in use.
func seatExhaustedLicenseUc(t *testing.T) *LicenseUsecase {
	t.Helper()
	return &LicenseUsecase{
		repo:       &fakeSeatLicenseRepo{raw: signedRaw(t, license.LICENSE_PRODUCT_SEAT, &license.LimitFields{LicensedSeats: 5})},
		memberRepo: &fakeAdminMemberRepo{count: 5},
	}
}

// unlimitedLicenseUc builds a real LicenseUsecase whose license never caps
// seats (legacy unlimited product).
func unlimitedLicenseUc(t *testing.T) *LicenseUsecase {
	t.Helper()
	return &LicenseUsecase{
		repo: &fakeSeatLicenseRepo{raw: signedRaw(t, license.LICENSE_PRODUCT_UNLIMITED, nil)},
	}
}

func TestMemberCreateBlockedWhenSeatsExhausted(t *testing.T) {
	m := &MemberUsecase{licenseUc: seatExhaustedLicenseUc(t)}

	_, err := m.Create(context.Background(), AccountMeta{Email: "seat@example.com", Name: "seat", Status: "active"})
	assert.ErrorIs(t, err, eerrors.ErrorLicensedSeatLimitExceeded)
}

func TestAdminMemberCreateBlockedWhenSeatsExhausted(t *testing.T) {
	uc := &AdminMemberUsecase{licenseUc: seatExhaustedLicenseUc(t)}

	_, err := uc.Create(context.Background(), &AdminMember{Email: "seat@example.com", Name: "seat"})
	assert.ErrorIs(t, err, eerrors.ErrorLicensedSeatLimitExceeded)
}
