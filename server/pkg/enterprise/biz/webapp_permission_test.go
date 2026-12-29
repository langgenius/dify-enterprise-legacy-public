package biz

import (
	"context"
	"errors"
	"testing"

	"github.com/langgenius/dify-enterprise/pkg/access"
	"github.com/langgenius/dify-enterprise/pkg/account"
)

type fakeWebAppPermissionMemberRepo struct {
	account.MemberRepo
	findByIDCalls int
}

func (f *fakeWebAppPermissionMemberRepo) FindByID(context.Context, string) (*account.Account, error) {
	f.findByIDCalls++
	return nil, errors.New("unexpected member lookup")
}

type fakeActiveMemberRepo struct {
	account.MemberRepo
}

func (fakeActiveMemberRepo) FindByID(_ context.Context, id string) (*account.Account, error) {
	return &account.Account{ID: id, Status: account.MemberStatusActive.String()}, nil
}

type fakeAllowedListRepo struct {
	WebAppACLRepo
}

func (fakeAllowedListRepo) Exist(context.Context, *WebAppACLSelector) (bool, error) {
	return true, nil
}

type fakeWebAppPermissionSettingRepo struct {
	WebAppSettingRepo
	accessMode string
}

func (f fakeWebAppPermissionSettingRepo) Get(context.Context, *WebAppSettingSelector) (*WebAppSetting, error) {
	return &WebAppSetting{AccessMode: f.accessMode}, nil
}

func TestIsUserAllowedToAccessWebAppByAppIDRejectsNonAccountUsers(t *testing.T) {
	tests := map[string]struct {
		accessMode  string
		userID      string
		wantAllowed bool
	}{
		"external user on private app": {
			accessMode: "private",
			userID:     webSSOExternalUserID,
		},
		"external user on private-all app": {
			accessMode: "private_all",
			userID:     webSSOExternalUserID,
		},
		"external user on public app": {
			accessMode:  "public",
			userID:      webSSOExternalUserID,
			wantAllowed: true,
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			memberRepo := &fakeWebAppPermissionMemberRepo{}
			uc := &WebAppUsecase{
				webappSettingRepo: fakeWebAppPermissionSettingRepo{accessMode: test.accessMode},
				memberRepo:        memberRepo,
			}

			allowed, err := uc.IsUserAllowedToAccessWebAppByAppID(context.Background(), "app-1", test.userID)
			if err != nil {
				t.Fatalf("check permission: %v", err)
			}
			if allowed != test.wantAllowed {
				t.Fatalf("allowed = %v, want %v", allowed, test.wantAllowed)
			}
			if memberRepo.findByIDCalls != 0 {
				t.Fatalf("member lookup calls = %d, want 0", memberRepo.findByIDCalls)
			}
		})
	}
}

func TestTheAllowedListAdmitsMembersOnlyInPrivateMode(t *testing.T) {
	tests := map[string]bool{
		access.ModePublic.String():      true,
		access.ModePrivateAll.String():  true,
		access.ModePrivate.String():     true,
		access.ModeSSOVerified.String(): false,
		"a_future_mode":                 false,
	}

	for mode, want := range tests {
		t.Run(mode, func(t *testing.T) {
			uc := &WebAppUsecase{
				webappSettingRepo: fakeWebAppPermissionSettingRepo{accessMode: mode},
				memberRepo:        fakeActiveMemberRepo{},
				webAppACLRepo:     fakeAllowedListRepo{},
			}

			allowed, err := uc.IsUserAllowedToAccessWebAppByAppID(context.Background(), "app-1", "listed-member")
			if err != nil {
				t.Fatalf("check permission: %v", err)
			}
			if allowed != want {
				t.Fatalf("allowed = %v, want %v", allowed, want)
			}
		})
	}
}
