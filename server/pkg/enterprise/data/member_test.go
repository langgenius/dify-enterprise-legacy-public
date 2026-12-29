package data

import (
	"context"
	"database/sql"
	"io"
	"log/slog"
	"testing"

	"github.com/google/uuid"
	"github.com/langgenius/dify-enterprise/pkg/account"
	"github.com/langgenius/dify-enterprise/pkg/apis/common"
	basedata "github.com/langgenius/dify-enterprise/pkg/data"
	dify_ent "github.com/langgenius/dify-enterprise/pkg/data/dify/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/difyaccount"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/humaninputcontactidentity"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/biz"
	"github.com/langgenius/dify-enterprise/test/testdb"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMemberRepo_Create(t *testing.T) {
	ctx := context.Background()
	ds := testdb.NewUniqueTestDataSource()
	difyClient, err := basedata.NewDifyClientWithMigrateForTest(ds)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, (*dify_ent.Client)(difyClient).Close()) })

	db := testdb.OpenWithDifyContactTable(t, ds)

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	memberRepo := account.NewMemberRepo(difyClient, nil, ds.GetDriver(), logger)
	repoData, err := NewData(nil, difyClient, ds.GetDriver(), logger)
	require.NoError(t, err)
	adminRepo := NewAdminMemberRepo(repoData, logger)
	const name = "Test User"
	const status = "active"

	creators := []struct {
		name   string
		create func(email string) (string, error)
	}{
		{
			name: "member",
			create: func(email string) (string, error) {
				member, err := memberRepo.Create(ctx, &account.Account{Email: email, Name: name, Status: status})
				if err != nil {
					return "", err
				}
				return member.ID, nil
			},
		},
		{
			name: "admin member",
			create: func(email string) (string, error) {
				member, err := adminRepo.Create(ctx, &biz.AdminMember{Email: email, Name: name})
				if err != nil {
					return "", err
				}
				return member.ID, nil
			},
		},
	}
	t.Run("creates a contact for the account", func(t *testing.T) {
		for _, creator := range creators {
			t.Run(creator.name, func(t *testing.T) {
				email := uuid.NewString() + "@example.com"
				accountID, err := creator.create(email)
				require.NoError(t, err)
				member, err := difyClient.DifyAccount.Query().Where(difyaccount.EmailEQ(email)).Only(ctx)
				require.NoError(t, err)
				assert.Equal(t, accountID, member.ID.String())
				assert.Equal(t, name, member.Name)
				assert.Equal(t, status, member.Status)

				contact, err := difyClient.HumanInputContactIdentity.Query().
					Where(humaninputcontactidentity.AccountIDEQ(member.ID)).
					Only(ctx)
				require.NoError(t, err)
				assert.NotEqual(t, uuid.Nil, contact.ID)
				assert.NotEqual(t, member.ID, contact.ID)
				assert.Equal(t, humaninputcontactidentity.SubjectTypeAccount, contact.SubjectType)
			})
		}
	})

	t.Run("rolls back the account when contact creation fails", func(t *testing.T) {
		installRejectContactInsertTrigger(t, ctx, db, ds.GetDriver())
		for _, creator := range creators {
			t.Run(creator.name, func(t *testing.T) {
				email := uuid.NewString() + "@example.com"
				_, err := creator.create(email)
				require.ErrorContains(t, err, "contact write failed")

				exists, err := difyClient.DifyAccount.Query().Where(difyaccount.EmailEQ(email)).Exist(ctx)
				require.NoError(t, err)
				assert.False(t, exists)
			})
		}
	})
}

func installRejectContactInsertTrigger(t *testing.T, ctx context.Context, db *sql.DB, driver common.DBDriver) {
	t.Helper()

	switch driver {
	case common.EnginePostgres:
		_, err := db.ExecContext(ctx, `CREATE OR REPLACE FUNCTION reject_contact_insert_fn() RETURNS TRIGGER AS $$
		BEGIN
			RAISE EXCEPTION 'contact write failed';
		END;
		$$ LANGUAGE plpgsql`)
		require.NoError(t, err)
		_, err = db.ExecContext(ctx, `CREATE TRIGGER reject_contact_insert
			BEFORE INSERT ON human_input_contact_identities
			FOR EACH ROW EXECUTE FUNCTION reject_contact_insert_fn()`)
		require.NoError(t, err)
	case common.EngineMySQL, common.EngineTiDB:
		_, err := db.ExecContext(ctx, `CREATE TRIGGER reject_contact_insert
			BEFORE INSERT ON human_input_contact_identities
			FOR EACH ROW
			SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT = 'contact write failed'`)
		require.NoError(t, err)
	default:
		_, err := db.ExecContext(ctx, `CREATE TRIGGER reject_contact_insert
			BEFORE INSERT ON human_input_contact_identities
			BEGIN SELECT RAISE(ABORT, 'contact write failed'); END`)
		require.NoError(t, err)
	}
}
