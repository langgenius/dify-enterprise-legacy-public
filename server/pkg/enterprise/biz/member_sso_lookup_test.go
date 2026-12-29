package biz

import (
	"context"
	"testing"
	"time"

	"github.com/elimity-com/scim"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/account"
)

// seedCoreAccount seeds an account the way Dify core writes it, with normalized_email filled in.
func (f *ssoLoginFixture) seedCoreAccount(t *testing.T, email, status string) string {
	t.Helper()
	id := f.seedAccount(t, email, status, "", false)
	_, err := f.difyEnt.DifyAccount.UpdateOneID(uuid.MustParse(id)).
		SetNormalizedEmail(account.NormalizeEmail(email)).
		Save(context.Background())
	require.NoError(t, err)
	return id
}

func (f *ssoLoginFixture) setCreatedAt(t *testing.T, id string, at time.Time) {
	t.Helper()
	_, err := f.difyEnt.DifyAccount.UpdateOneID(uuid.MustParse(id)).SetCreatedAt(at).Save(context.Background())
	require.NoError(t, err)
}

func (f *ssoLoginFixture) accountCount(t *testing.T) int {
	t.Helper()
	count, err := f.difyEnt.DifyAccount.Query().Count(context.Background())
	require.NoError(t, err)
	return count
}

func TestSSOLoginWithEmail_PrefersExactMatchOverNormalizedMatch(t *testing.T) {
	f := newSSOLoginFixture(t, false)
	f.seedCoreAccount(t, "John.Doe@gmail.com", "active")
	exactID := f.seedCoreAccount(t, "johndoe@gmail.com", "active")

	res, err := f.usecase.SSOLoginWithEmail(ctxWithRemoteIP(), "johndoe@gmail.com", true, true, false, time.Hour)
	require.NoError(t, err)
	require.Equal(t, exactID, res.Account.ID)
}

func TestSSOLoginWithEmail_PicksOldestNormalizedMatch(t *testing.T) {
	f := newSSOLoginFixture(t, false)
	newerID := f.seedCoreAccount(t, "john.doe@gmail.com", "active")
	olderID := f.seedCoreAccount(t, "j.ohndoe@gmail.com", "active")
	f.setCreatedAt(t, newerID, time.Now().UTC())
	f.setCreatedAt(t, olderID, time.Now().UTC().Add(-time.Hour))

	res, err := f.usecase.SSOLoginWithEmail(ctxWithRemoteIP(), "johndoe+work@gmail.com", true, true, false, time.Hour)
	require.NoError(t, err)
	require.Equal(t, olderID, res.Account.ID)
}

func TestSSOLoginWithEmail_PrefersNormalizedMatchOverCaseInsensitiveMatch(t *testing.T) {
	f := newSSOLoginFixture(t, false)
	legacyID := f.seedAccount(t, "JohnDoe@gmail.com", "active", "", false)
	normalizedID := f.seedCoreAccount(t, "john.doe@gmail.com", "active")
	f.setCreatedAt(t, legacyID, time.Now().UTC().Add(-time.Hour))

	res, err := f.usecase.SSOLoginWithEmail(ctxWithRemoteIP(), "johndoe@gmail.com", true, true, false, time.Hour)
	require.NoError(t, err)
	require.Equal(t, normalizedID, res.Account.ID)
}

func TestSSOLoginWithEmail_FindsProviderAliasThroughNormalizedEmail(t *testing.T) {
	f := newSSOLoginFixture(t, false)
	id := f.seedCoreAccount(t, "john.doe@gmail.com", "active")

	res, err := f.usecase.SSOLoginWithEmail(ctxWithRemoteIP(), "JohnDoe+work@gmail.com", true, true, false, time.Hour)
	require.NoError(t, err)
	require.Equal(t, id, res.Account.ID)
	require.False(t, res.IsAccountNew)
	require.Equal(t, 1, f.accountCount(t))
}

type scimSSOMemberRepo struct {
	mockAdminMemberRepo
	repo account.MemberRepo
}

func (r *scimSSOMemberRepo) Create(ctx context.Context, member *AdminMember) (*AdminMember, error) {
	acc, err := r.repo.Create(ctx, &account.Account{Email: member.Email, Name: member.Name, Status: member.Status})
	if err != nil {
		return nil, err
	}
	member.ID = acc.ID
	return member, nil
}

// Go lowercases "İ" to "i" while Dify core's normalization keeps a combining dot, so the
// normalized_email SCIM wrote does not match the one SSO computes.
func TestSSOLoginWithEmail_FindsSCIMAccountWithDottedI(t *testing.T) {
	const email = "İpek@example.com"
	f := newSSOLoginFixture(t, false)
	uc := f.usecase
	users := NewSCIMUserUsecase(&scimSSOMemberRepo{repo: uc.repo}, uc.logger, uc.defaultWorkspace, uc.licenseUc)
	resource, err := users.Create(context.Background(), scim.ResourceAttributes{userNameAttr: email, activeAttr: true})
	require.NoError(t, err)
	row, err := f.difyEnt.DifyAccount.Get(context.Background(), uuid.MustParse(resource.ID))
	require.NoError(t, err)
	require.Equal(t, "ipek@example.com", row.Email)
	require.Equal(t, &row.Email, row.NormalizedEmail)

	res, err := uc.SSOLoginWithEmail(ctxWithRemoteIP(), email, true, true, false, time.Hour)
	require.NoError(t, err)
	require.Equal(t, resource.ID, res.Account.ID)
	require.False(t, res.IsAccountNew)
	require.Equal(t, 1, f.accountCount(t))
}

func TestSSOLoginWithEmail_FindsStaleNormalizedEmailIgnoredByDuplicateCheck(t *testing.T) {
	const email = "current@example.com"
	f := newSSOLoginFixture(t, false)
	id := f.seedCoreAccount(t, "old@example.com", account.MemberStatusActive.String())
	err := f.difyEnt.DifyAccount.UpdateOneID(uuid.MustParse(id)).SetEmail("Current@example.com").Exec(context.Background())
	require.NoError(t, err)

	taken, err := f.usecase.repo.EmailTakenByOther(context.Background(), email, "")
	require.NoError(t, err)
	require.False(t, taken)

	res, err := f.usecase.SSOLoginWithEmail(ctxWithRemoteIP(), email, true, true, false, time.Hour)
	require.NoError(t, err)
	require.Equal(t, id, res.Account.ID)
	require.False(t, res.IsAccountNew)
	require.Equal(t, 1, f.accountCount(t))
}

// Rows Dify Enterprise wrote before it filled normalized_email stay reachable by case.
func TestSSOLoginWithEmail_FindsLegacyRowWithoutNormalizedEmail(t *testing.T) {
	f := newSSOLoginFixture(t, false)
	id := f.seedAccount(t, "L231532@zju.edu.cn", "active", "", false)

	res, err := f.usecase.SSOLoginWithEmail(ctxWithRemoteIP(), "l231532@zju.edu.cn", true, true, false, time.Hour)
	require.NoError(t, err)
	require.Equal(t, id, res.Account.ID)
	require.Equal(t, 1, f.accountCount(t))
}

func TestSSOLoginWithEmail_ActivatesPendingInviteFoundByNormalizedEmail(t *testing.T) {
	f := newSSOLoginFixture(t, false)
	invitedID := f.seedCoreAccount(t, "john.doe@gmail.com", "pending")

	res, err := f.usecase.SSOLoginWithEmail(ctxWithRemoteIP(), "JohnDoe+sso@gmail.com", true, true, false, time.Hour)
	require.NoError(t, err)
	require.Equal(t, invitedID, res.Account.ID)
	row, err := f.difyEnt.DifyAccount.Get(context.Background(), uuid.MustParse(invitedID))
	require.NoError(t, err)
	require.Equal(t, "active", row.Status)
}

func TestSSOLoginWithEmail_NewUserGetsNormalizedEmail(t *testing.T) {
	f := newSSOLoginFixture(t, false)

	res, err := f.usecase.SSOLoginWithEmail(ctxWithRemoteIP(), "New.User@Example.com", true, true, false, time.Hour)
	require.NoError(t, err)
	require.True(t, res.IsAccountNew)
	row, err := f.difyEnt.DifyAccount.Get(context.Background(), uuid.MustParse(res.Account.ID))
	require.NoError(t, err)
	require.Equal(t, "New.User@Example.com", row.Email)
	require.NotNil(t, row.NormalizedEmail)
	require.Equal(t, "new.user@example.com", *row.NormalizedEmail)
}

func TestMemberUpdate_RefreshesNormalizedEmail(t *testing.T) {
	f := newSSOLoginFixture(t, false)
	id := f.seedAccount(t, "old@example.com", "active", "", false)

	err := f.usecase.Update(context.Background(), &account.Account{ID: id, Name: "n", Email: "J.Doe+x@Gmail.com", Status: "active"})
	require.NoError(t, err)
	row, err := f.difyEnt.DifyAccount.Get(context.Background(), uuid.MustParse(id))
	require.NoError(t, err)
	require.Equal(t, "J.Doe+x@Gmail.com", row.Email)
	require.Equal(t, "jdoe@gmail.com", *row.NormalizedEmail)
}
