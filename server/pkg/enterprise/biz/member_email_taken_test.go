package biz

import (
	"context"
	"log/slog"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/account"
	eerrors "github.com/langgenius/dify-enterprise/pkg/enterprise/errors"
)

func TestMemberCreate_RejectsProviderAliasOfExistingAccount(t *testing.T) {
	f := newSSOLoginFixture(t, false)
	f.seedCoreAccount(t, "john.doe@gmail.com", "active")

	_, err := f.usecase.Create(context.Background(), AccountMeta{Email: "JohnDoe+x@Gmail.com", Name: "x", Status: "active"})
	require.ErrorIs(t, err, eerrors.ErrorMemberAlreadyExists)
	require.Equal(t, 1, f.accountCount(t))
}

func TestMemberCreate_RejectsCaseVariantOfRowWithoutNormalizedEmail(t *testing.T) {
	f := newSSOLoginFixture(t, false)
	f.seedAccount(t, "L231532@example.com", "active", "", false)

	_, err := f.usecase.Create(context.Background(), AccountMeta{Email: "l231532@example.com", Name: "x", Status: "active"})
	require.ErrorIs(t, err, eerrors.ErrorMemberAlreadyExists)
	require.Equal(t, 1, f.accountCount(t))
}

func TestMemberUpdate_RejectsEmailHeldByAnotherAccount(t *testing.T) {
	for name, newEmail := range map[string]string{
		"identical":      "taken@example.com",
		"case variant":   "Taken@Example.com",
		"provider alias": "t.aken+x@gmail.com",
	} {
		t.Run(name, func(t *testing.T) {
			f := newSSOLoginFixture(t, false)
			f.seedCoreAccount(t, "taken@example.com", "active")
			f.seedCoreAccount(t, "taken@gmail.com", "active")
			id := f.seedCoreAccount(t, "mine@example.com", "active")

			err := f.usecase.Update(context.Background(), &account.Account{ID: id, Name: "n", Email: newEmail, Status: "active"})
			require.ErrorIs(t, err, eerrors.ErrorEmailAlreadyExists)
			row, err := f.difyEnt.DifyAccount.Get(context.Background(), uuid.MustParse(id))
			require.NoError(t, err)
			require.Equal(t, "mine@example.com", row.Email)
		})
	}
}

func TestMemberUpdate_AllowsChangingOwnSpelling(t *testing.T) {
	f := newSSOLoginFixture(t, false)
	id := f.seedAccount(t, "L231532@example.com", "active", "", false)

	err := f.usecase.Update(context.Background(), &account.Account{ID: id, Name: "n", Email: "l231532@example.com", Status: "active"})
	require.NoError(t, err)
}

func TestMemberUpdate_KeepsDuplicatePairEditableWhenEmailUnchanged(t *testing.T) {
	f := newSSOLoginFixture(t, false)
	id := f.seedAccount(t, "L231532@example.com", "active", "", false)
	f.seedCoreAccount(t, "l231532@example.com", "pending")

	err := f.usecase.Update(context.Background(), &account.Account{ID: id, Name: "renamed", Email: "L231532@example.com", Status: "active"})
	require.NoError(t, err)
	row, err := f.difyEnt.DifyAccount.Get(context.Background(), uuid.MustParse(id))
	require.NoError(t, err)
	require.Equal(t, "renamed", row.Name)
}

type emailTakenAdminMemberRepo struct {
	mockAdminMemberRepo
	taken          bool
	checkedExcept  []string
	createdMembers int
}

func (r *emailTakenAdminMemberRepo) EmailTakenByOther(_ context.Context, _, exceptID string) (bool, error) {
	r.checkedExcept = append(r.checkedExcept, exceptID)
	return r.taken, nil
}

func (r *emailTakenAdminMemberRepo) Create(ctx context.Context, ac *AdminMember) (*AdminMember, error) {
	r.createdMembers++
	return r.mockAdminMemberRepo.Create(ctx, ac)
}

func TestAdminMemberCreate_RejectsTakenEmail(t *testing.T) {
	repo := &emailTakenAdminMemberRepo{taken: true}
	uc := &AdminMemberUsecase{memberRepo: repo, licenseUc: unlimitedLicenseUc(t), logger: slog.Default()}

	_, err := uc.Create(context.Background(), &AdminMember{
		Email: "John.Doe@Gmail.com", Name: "x", Password: "Passw0rd!Passw0rd", InterfaceLanguage: "en-US", Timezone: "Pacific/Niue",
	})
	require.ErrorIs(t, err, eerrors.ErrorEmailAlreadyExists)
	require.Equal(t, []string{""}, repo.checkedExcept)
	require.Zero(t, repo.createdMembers)
}

func TestAdminMemberUpdate_ChecksChangedEmailAgainstOtherAccounts(t *testing.T) {
	repo := &emailTakenAdminMemberRepo{
		mockAdminMemberRepo: mockAdminMemberRepo{members: map[string]*AdminMember{"m1": {ID: "m1", Email: "mine@example.com"}}},
		taken:               true,
	}
	uc := &AdminMemberUsecase{memberRepo: repo, logger: slog.Default()}

	_, err := uc.Update(context.Background(), &AdminMember{ID: "m1", Email: "Taken@Example.com"})
	require.ErrorIs(t, err, eerrors.ErrorEmailAlreadyExists)
	require.Equal(t, []string{"m1"}, repo.checkedExcept)
}
