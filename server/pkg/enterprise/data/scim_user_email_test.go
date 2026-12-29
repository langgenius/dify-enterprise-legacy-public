package data

import (
	"context"
	"io"
	"log/slog"
	"testing"

	"github.com/elimity-com/scim"
	serrors "github.com/elimity-com/scim/errors"
	"github.com/elimity-com/scim/filter"
	"github.com/elimity-com/scim/schema"
	"github.com/google/uuid"
	scimfilter "github.com/scim2/filter-parser/v2"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/account"
	basedata "github.com/langgenius/dify-enterprise/pkg/data"
	dify_ent "github.com/langgenius/dify-enterprise/pkg/data/dify/ent"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/biz"
	"github.com/langgenius/dify-enterprise/test/testdb"
)

type scimEmailFixture struct {
	difyClient *dify_ent.Client
	adminRepo  biz.AdminMemberRepo
	usecase    *biz.SCIMUserUsecase
}

func newSCIMEmailFixture(t *testing.T) *scimEmailFixture {
	t.Helper()
	ds := testdb.NewUniqueTestDataSource()
	difyClient, err := basedata.NewDifyClientWithMigrateForTest(ds)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, (*dify_ent.Client)(difyClient).Close()) })
	testdb.OpenWithDifyContactTable(t, ds)

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	repoData, err := NewData(nil, difyClient, ds.GetDriver(), logger)
	require.NoError(t, err)
	adminRepo := NewAdminMemberRepo(repoData, logger)
	return &scimEmailFixture{
		difyClient: (*dify_ent.Client)(difyClient),
		adminRepo:  adminRepo,
		usecase:    biz.NewSCIMUserUsecase(adminRepo, logger, nil, nil),
	}
}

func (f *scimEmailFixture) seed(t *testing.T, email string) string {
	t.Helper()
	member, err := f.adminRepo.Create(context.Background(), &biz.AdminMember{Email: email, Name: email})
	require.NoError(t, err)
	return member.ID
}

// seedLegacy seeds an account written before normalized_email was filled in.
func (f *scimEmailFixture) seedLegacy(t *testing.T, email string) string {
	t.Helper()
	id := f.seed(t, email)
	_, err := f.difyClient.DifyAccount.UpdateOneID(uuid.MustParse(id)).ClearNormalizedEmail().Save(context.Background())
	require.NoError(t, err)
	return id
}

func (f *scimEmailFixture) accountCount(t *testing.T) int {
	t.Helper()
	count, err := f.difyClient.DifyAccount.Query().Count(context.Background())
	require.NoError(t, err)
	return count
}

func (f *scimEmailFixture) searchUserName(t *testing.T, userName string) []string {
	t.Helper()
	validator, err := filter.NewValidator(`userName eq "`+userName+`"`, schema.CoreUserSchema())
	require.NoError(t, err)
	page, err := f.usecase.GetAll(context.Background(), scim.ListRequestParams{Count: 10, StartIndex: 1, FilterValidator: &validator})
	require.NoError(t, err)
	ids := make([]string, 0, len(page.Resources))
	for _, resource := range page.Resources {
		ids = append(ids, resource.ID)
	}
	return ids
}

func patchUserName(userName string) []scim.PatchOperation {
	return []scim.PatchOperation{{Op: "replace", Value: map[string]any{"userName": userName}}}
}

func TestSCIMSearch_FindsLegacyMixedCaseAccount(t *testing.T) {
	f := newSCIMEmailFixture(t)
	id := f.seedLegacy(t, "L231532@example.com")

	require.Equal(t, []string{id}, f.searchUserName(t, "L231532@example.com"))
}

func TestSCIMSearch_FindsProviderAlias(t *testing.T) {
	f := newSCIMEmailFixture(t)
	f.seed(t, "other@example.com")
	id := f.seed(t, "john.doe@gmail.com")

	require.Equal(t, []string{id}, f.searchUserName(t, "JohnDoe+x@gmail.com"))
}

func TestSCIMCreate_ReturnsExistingAccountWithSameEmail(t *testing.T) {
	f := newSCIMEmailFixture(t)
	id := f.seedLegacy(t, "L231532@example.com")

	resource, err := f.usecase.Create(context.Background(), scim.ResourceAttributes{"userName": "L231532@example.com"})
	require.ErrorIs(t, err, serrors.ScimErrorUniqueness)
	require.Equal(t, id, resource.ID)
	require.Equal(t, 1, f.accountCount(t))
}

func TestSCIMPatch_RejectsUserNameHeldByAnotherAccount(t *testing.T) {
	f := newSCIMEmailFixture(t)
	f.seedLegacy(t, "L231532@example.com")
	id := f.seed(t, "mine@example.com")

	_, err := f.usecase.Patch(context.Background(), id, patchUserName("l231532@example.com"))
	require.ErrorIs(t, err, serrors.ScimErrorUniqueness)
	row, err := f.difyClient.DifyAccount.Get(context.Background(), uuid.MustParse(id))
	require.NoError(t, err)
	require.Equal(t, "mine@example.com", row.Email)
}

func TestSCIMPatch_AllowsChangingOwnSpelling(t *testing.T) {
	f := newSCIMEmailFixture(t)
	id := f.seedLegacy(t, "L231532@example.com")

	_, err := f.usecase.Patch(context.Background(), id, patchUserName("L231532@example.com"))
	require.NoError(t, err)
	row, err := f.difyClient.DifyAccount.Get(context.Background(), uuid.MustParse(id))
	require.NoError(t, err)
	require.Equal(t, "l231532@example.com", row.Email)
	require.Equal(t, "l231532@example.com", *row.NormalizedEmail)
}

func TestSCIMPatch_PathFormRejectsUserNameHeldByAnotherAccount(t *testing.T) {
	f := newSCIMEmailFixture(t)
	f.seed(t, "john.doe@gmail.com")
	id := f.seed(t, "mine@example.com")
	path, err := scimfilter.ParsePath([]byte("userName"))
	require.NoError(t, err)

	_, err = f.usecase.Patch(context.Background(), id, []scim.PatchOperation{{Op: "replace", Path: &path, Value: "JohnDoe+x@gmail.com"}})
	require.ErrorIs(t, err, serrors.ScimErrorUniqueness)
	row, err := f.difyClient.DifyAccount.Get(context.Background(), uuid.MustParse(id))
	require.NoError(t, err)
	require.Equal(t, "mine@example.com", row.Email)
}

func TestSCIMReplace_Active(t *testing.T) {
	const activeAttr = "active"
	active, banned := account.MemberStatusActive.String(), account.MemberStatusBanned.String()
	for _, initial := range []string{active, banned} {
		for _, tt := range []struct {
			name       string
			active     any
			wantStatus string
			wantErr    error
		}{
			{"missing", nil, initial, nil},
			{"true", true, active, nil},
			{"false", false, banned, nil},
			{"non-bool", "false", initial, serrors.ScimErrorBadParams([]string{activeAttr})},
		} {
			t.Run(initial+"/"+tt.name, func(t *testing.T) {
				ctx := context.Background()
				f := newSCIMEmailFixture(t)
				id := f.seed(t, "mine@example.com")
				before, err := f.difyClient.DifyAccount.UpdateOneID(uuid.MustParse(id)).SetStatus(initial).Save(ctx)
				require.NoError(t, err)

				attrs := scim.ResourceAttributes{"userName": "new@example.com", "displayName": "Renamed"}
				if tt.active != nil {
					attrs[activeAttr] = tt.active
				}
				_, err = f.usecase.Replace(ctx, id, attrs)
				require.ErrorIs(t, err, tt.wantErr)
				row, err := f.difyClient.DifyAccount.Get(ctx, before.ID)
				require.NoError(t, err)
				require.Equal(t, tt.wantStatus, row.Status)
				if tt.wantErr != nil {
					require.Equal(t, before.Email, row.Email)
					require.Equal(t, before.NormalizedEmail, row.NormalizedEmail)
					require.Equal(t, before.Name, row.Name)
					require.Equal(t, before.UpdatedAt, row.UpdatedAt)
					return
				}
				require.Equal(t, attrs["userName"], row.Email)
				require.Equal(t, attrs["displayName"], row.Name)
			})
		}
	}
}
