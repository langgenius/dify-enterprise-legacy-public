package biz

import (
	"context"
	b64 "encoding/base64"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/langgenius/dify-enterprise/pkg/apis/license"
	eerrors "github.com/langgenius/dify-enterprise/pkg/enterprise/errors"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeSeatLicenseRepo struct {
	raw []byte
}

func (f *fakeSeatLicenseRepo) FindRaw(ctx context.Context, clusterID string) ([]byte, error) {
	return f.raw, nil
}

func (f *fakeSeatLicenseRepo) Update(ctx context.Context, clusterID string, data []byte) error {
	return nil
}

type fakeAdminMemberRepo struct {
	AdminMemberRepo
	count          int
	existingMember *AdminMember
}

func (f *fakeAdminMemberRepo) CountAll(ctx context.Context) (int, error) {
	return f.count, nil
}

func (f *fakeAdminMemberRepo) FindBySameEmail(ctx context.Context, email string) (*AdminMember, error) {
	if f.existingMember == nil {
		return nil, eerrors.ErrorMemberNotFound
	}
	return f.existingMember, nil
}

func (f *fakeAdminMemberRepo) EmailTakenByOther(ctx context.Context, email, exceptID string) (bool, error) {
	return f.existingMember != nil && f.existingMember.ID != exceptID, nil
}

type fakeAdminWorkspaceRepo struct {
	AdminWorkspaceRepo
	count int
}

func (f *fakeAdminWorkspaceRepo) CountAll(ctx context.Context) (int, error) {
	return f.count, nil
}

func signedRaw(t *testing.T, product string, limits *license.LimitFields) []byte {
	t.Helper()
	lic := license.License{
		UUID:      uuid.New(),
		ExpireAt:  time.Now().Add(time.Hour),
		ClusterID: "testclusterid",
		Product:   product,
		Limits:    limits,
	}
	payload, err := json.Marshal(lic)
	require.NoError(t, err)
	raw := append(append(payload, []byte(":::")...), []byte("sig")...)
	return []byte(b64.StdEncoding.EncodeToString(raw))
}

func TestGetLicensedSeatQuota(t *testing.T) {
	tests := []struct {
		name        string
		product     string
		limits      *license.LimitFields
		memberCount int
		wantAllowed bool
		wantEnabled bool
	}{
		{
			name:        "unlimited product ignores seats",
			product:     license.LICENSE_PRODUCT_UNLIMITED,
			limits:      &license.LimitFields{LicensedSeats: 5},
			memberCount: 100,
			wantAllowed: true,
			wantEnabled: false,
		},
		{
			name:        "standard product ignores seats",
			product:     license.LICENSE_PRODUCT_STANDARD,
			limits:      &license.LimitFields{Workspaces: 10, WorkspaceMembers: 10, LicensedSeats: 5},
			memberCount: 100,
			wantAllowed: true,
			wantEnabled: false,
		},
		{
			name:        "seat product below limit",
			product:     license.LICENSE_PRODUCT_SEAT,
			limits:      &license.LimitFields{LicensedSeats: 5},
			memberCount: 4,
			wantAllowed: true,
			wantEnabled: true,
		},
		{
			name:        "seat product at limit",
			product:     license.LICENSE_PRODUCT_SEAT,
			limits:      &license.LimitFields{LicensedSeats: 5},
			memberCount: 5,
			wantAllowed: false,
			wantEnabled: true,
		},
		{
			name:        "seat product over limit",
			product:     license.LICENSE_PRODUCT_SEAT,
			limits:      &license.LimitFields{LicensedSeats: 5},
			memberCount: 6,
			wantAllowed: false,
			wantEnabled: true,
		},
		{
			// The issuing side guarantees SEAT licenses carry limits; treat a
			// malformed one as unlimited instead of locking out member creation.
			name:        "seat product without limits falls back to unlimited",
			product:     license.LICENSE_PRODUCT_SEAT,
			limits:      nil,
			memberCount: 100,
			wantAllowed: true,
			wantEnabled: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			uc := &LicenseUsecase{
				repo:       &fakeSeatLicenseRepo{raw: signedRaw(t, tt.product, tt.limits)},
				memberRepo: &fakeAdminMemberRepo{count: tt.memberCount},
			}

			quota, err := uc.GetLicensedSeatQuota(context.Background())
			require.NoError(t, err)
			assert.Equal(t, tt.wantAllowed, quota.IsAllowed())
			assert.Equal(t, tt.wantEnabled, quota.Enabled)
		})
	}
}

func TestGetWorkspaceQuota(t *testing.T) {
	tests := []struct {
		name        string
		product     string
		limits      *license.LimitFields
		wsCount     int
		wantAllowed bool
		wantEnabled bool
		wantLimit   int
	}{
		{
			name:        "seat product below limit",
			product:     license.LICENSE_PRODUCT_SEAT,
			limits:      &license.LimitFields{Workspaces: 5},
			wsCount:     4,
			wantAllowed: true,
			wantEnabled: true,
			wantLimit:   5,
		},
		{
			name:        "seat product at limit blocks the next",
			product:     license.LICENSE_PRODUCT_SEAT,
			limits:      &license.LimitFields{Workspaces: 5},
			wsCount:     5,
			wantAllowed: false,
			wantEnabled: true,
			wantLimit:   5,
		},
		{
			name:        "seat product over limit",
			product:     license.LICENSE_PRODUCT_SEAT,
			limits:      &license.LimitFields{Workspaces: 5},
			wsCount:     6,
			wantAllowed: false,
			wantEnabled: true,
			wantLimit:   5,
		},
		{
			name:        "seat product workspaces=0 means unlimited",
			product:     license.LICENSE_PRODUCT_SEAT,
			limits:      &license.LimitFields{Workspaces: 0},
			wsCount:     100,
			wantAllowed: true,
			wantEnabled: true,
			wantLimit:   0,
		},
		{
			name:        "seat product without limits falls back to unlimited",
			product:     license.LICENSE_PRODUCT_SEAT,
			limits:      nil,
			wsCount:     100,
			wantAllowed: true,
			wantEnabled: false,
			wantLimit:   0,
		},
		{
			name:        "unlimited product ignores workspaces",
			product:     license.LICENSE_PRODUCT_UNLIMITED,
			limits:      &license.LimitFields{Workspaces: 5},
			wsCount:     100,
			wantAllowed: true,
			wantEnabled: false,
			wantLimit:   0,
		},
		{
			name:        "standard product enforces workspaces",
			product:     license.LICENSE_PRODUCT_STANDARD,
			limits:      &license.LimitFields{Workspaces: 5, WorkspaceMembers: 10},
			wsCount:     6,
			wantAllowed: false,
			wantEnabled: true,
			wantLimit:   5,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			uc := &LicenseUsecase{
				repo:          &fakeSeatLicenseRepo{raw: signedRaw(t, tt.product, tt.limits)},
				workspaceRepo: &fakeAdminWorkspaceRepo{count: tt.wsCount},
			}

			quota, err := uc.GetWorkspaceQuota(context.Background())
			require.NoError(t, err)
			assert.Equal(t, tt.wantAllowed, quota.IsAllowed())
			assert.Equal(t, tt.wantEnabled, quota.Enabled)
			assert.Equal(t, tt.wantLimit, quota.Limit)
		})
	}
}
