package data

import (
	"context"
	"errors"
	"log/slog"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/access"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/biz"
)

type savedAccess struct {
	mode     string
	subjects map[string]string
}

func readAccess(t *testing.T, repoData *Data, appID string) savedAccess {
	t.Helper()
	logger := slog.New(slog.DiscardHandler)
	setting, err := NewWebAppSettingRepo(repoData, logger).Get(t.Context(), &biz.WebAppSettingSelector{AppID: &appID})
	require.NoError(t, err)
	acls, err := NewWebAppACLRepo(repoData, logger).List(t.Context(), &biz.WebAppACLSelector{AppID: &appID}, 0, -1)
	require.NoError(t, err)
	subjects := map[string]string{}
	for _, acl := range acls {
		subjects[acl.SubjectID] = acl.SubjectType
	}
	return savedAccess{mode: setting.AccessMode, subjects: subjects}
}

func member() *biz.Subject {
	return &biz.Subject{SubjectID: uuid.NewString(), SubjectType: access.SubjectTypeAccount.String()}
}

func group() *biz.Subject {
	return &biz.Subject{SubjectID: uuid.NewString(), SubjectType: access.SubjectTypeGroup.String()}
}

func TestSaveAccess_ReplacesOnlyAPrivateAppsList(t *testing.T) {
	repo, repoData := newTestWebAppSettingRepo(t)
	appID, otherID := uuid.NewString(), uuid.NewString()
	first, second, others := member(), group(), member()
	save := func(id string, mode access.Mode, subjects ...*biz.Subject) {
		require.NoError(t, repo.SaveAccess(t.Context(), &biz.WebAppAccess{AppID: id, AppCode: "code", Mode: mode, Subjects: subjects}))
	}

	save(otherID, access.ModePrivate, others)
	save(appID, access.ModePrivate, first)
	save(appID, access.ModePrivate, second)
	list := map[string]string{second.SubjectID: "group"}
	require.Equal(t, savedAccess{mode: "private", subjects: list}, readAccess(t, repoData, appID))

	for _, mode := range []access.Mode{access.ModePublic, access.ModePrivateAll, access.ModeSSOVerified} {
		save(appID, mode)
		require.Equal(t, savedAccess{mode: mode.String(), subjects: list}, readAccess(t, repoData, appID))
	}

	save(appID, access.ModePrivate)
	require.Equal(t, savedAccess{mode: "private", subjects: map[string]string{}}, readAccess(t, repoData, appID))
	require.Equal(t, savedAccess{mode: "private", subjects: map[string]string{others.SubjectID: "account"}}, readAccess(t, repoData, otherID))
}

func TestSaveAccess_AFailedSaveChangesNothing(t *testing.T) {
	badID := &biz.Subject{SubjectID: "not-a-uuid", SubjectType: access.SubjectTypeAccount.String()}
	for name, tt := range map[string]struct {
		subject *biz.Subject
		broken  bool
	}{
		"invalid subject id":   {subject: badID},
		"list cannot be saved": {subject: member(), broken: true},
	} {
		t.Run(name, func(t *testing.T) {
			repo, repoData := newTestWebAppSettingRepo(t)
			appID, old := uuid.NewString(), member()
			change := &biz.WebAppAccess{AppID: appID, AppCode: "code", Mode: access.ModePrivate, Subjects: []*biz.Subject{old}}
			require.NoError(t, repo.SaveAccess(t.Context(), change))
			change = &biz.WebAppAccess{AppID: appID, AppCode: "code", Mode: access.ModePublic}
			require.NoError(t, repo.SaveAccess(t.Context(), change))
			before := readAccess(t, repoData, appID)
			if tt.broken {
				repoData.enterpriseClient.WebAppACL.Use(func(next ent.Mutator) ent.Mutator {
					return ent.MutateFunc(func(ctx context.Context, m ent.Mutation) (ent.Value, error) {
						if m.Op().Is(ent.OpCreate) {
							return nil, errors.New("database is down")
						}
						return next.Mutate(ctx, m)
					})
				})
			}

			err := repo.SaveAccess(t.Context(), &biz.WebAppAccess{
				AppID: appID, AppCode: "code", Mode: access.ModePrivate, Subjects: []*biz.Subject{tt.subject},
			})

			require.Error(t, err)
			require.Equal(t, before, readAccess(t, repoData, appID))
		})
	}
}

func TestFindAllGroupsByAppID_SkipsDeletedGroupsButReportsFailedReads(t *testing.T) {
	settings, repoData := newTestWebAppSettingRepo(t)
	kept, err := repoData.enterpriseClient.MemberGroup.Create().SetName("Support").SetSortOrder(0).Save(t.Context())
	require.NoError(t, err)
	appID := uuid.NewString()
	require.NoError(t, settings.SaveAccess(t.Context(), &biz.WebAppAccess{
		AppID: appID, AppCode: "code", Mode: access.ModePrivate,
		Subjects: []*biz.Subject{{SubjectID: kept.ID.String(), SubjectType: access.SubjectTypeGroup.String()}, group()},
	}))
	repo := NewWebAppACLRepo(repoData, slog.New(slog.DiscardHandler))

	groups, err := repo.FindAllGroupsByAppID(t.Context(), appID)
	require.NoError(t, err)
	require.Equal(t, []*biz.MemberGroup{{ID: kept.ID.String(), Name: "Support"}}, groups)

	repoData.enterpriseClient.MemberGroup.Intercept(ent.InterceptFunc(func(ent.Querier) ent.Querier {
		return ent.QuerierFunc(func(context.Context, ent.Query) (ent.Value, error) {
			return nil, errors.New("database is down")
		})
	}))
	_, err = repo.FindAllGroupsByAppID(t.Context(), appID)
	require.Error(t, err)
}
