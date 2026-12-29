package data

import (
	"context"
	"fmt"

	entsql "entgo.io/ent/dialect/sql"

	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/account"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	basedata "github.com/langgenius/dify-enterprise/pkg/data"
	difyent "github.com/langgenius/dify-enterprise/pkg/data/dify/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/difyapp"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/difyenduser"
	enterprise_ent "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	entoperation "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/deploymentoperation"
	entenv "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/environment"
	"github.com/langgenius/dify-enterprise/pkg/workspace"
)

type workspaceLister interface {
	ListWithoutPagination(ctx context.Context, op workspace.Selector) ([]*workspace.Workspace, error)
}

type accountNameReader interface {
	FindByIDs(ctx context.Context, ids []string) ([]*account.Account, error)
}

type appRunnerLogNameStore struct {
	enterpriseClient *enterprise_ent.Client
	difyClient       *difyent.Client
	workspaces       workspaceLister
	members          accountNameReader
}

func NewAppRunnerLogNameStore(
	enterpriseClient basedata.EnterpriseClient,
	difyClient basedata.DifyClient,
	workspaces workspace.WorkspaceRepo,
	members account.MemberRepo,
) biz.AppRunnerLogNameStore {
	return &appRunnerLogNameStore{
		enterpriseClient: (*enterprise_ent.Client)(enterpriseClient),
		difyClient:       (*difyent.Client)(difyClient),
		workspaces:       workspaces,
		members:          members,
	}
}

func (s *appRunnerLogNameStore) Names(ctx context.Context, kind biz.AppRunnerLogNameKind, ids []uuid.UUID) (map[uuid.UUID]string, error) {
	if len(ids) == 0 {
		return map[uuid.UUID]string{}, nil
	}
	switch kind {
	case biz.AppRunnerLogKindWorkspace:
		return s.workspaceNames(ctx, ids)
	case biz.AppRunnerLogKindEnvironment:
		return s.environmentNames(ctx, ids)
	case biz.AppRunnerLogKindApp:
		return s.appNames(ctx, ids)
	default:
		return nil, fmt.Errorf("app runner log name store: unknown kind %d", kind)
	}
}

func (s *appRunnerLogNameStore) AccountNames(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]string, error) {
	if len(ids) == 0 {
		return map[uuid.UUID]string{}, nil
	}
	rawIDs := make([]string, len(ids))
	for i, id := range ids {
		rawIDs[i] = id.String()
	}
	rows, err := s.members.FindByIDs(ctx, rawIDs)
	if err != nil {
		return nil, fmt.Errorf("list account names: %w", err)
	}
	out := make(map[uuid.UUID]string, len(rows))
	for _, row := range rows {
		id, err := uuid.Parse(row.ID)
		if err == nil {
			out[id] = row.Name
		}
	}
	return out, nil
}

func (s *appRunnerLogNameStore) EndUserNames(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]string, error) {
	if len(ids) == 0 {
		return map[uuid.UUID]string{}, nil
	}
	rows, err := s.difyClient.DifyEndUser.Query().
		Where(difyenduser.IDIn(ids...)).
		Select(difyenduser.FieldID, difyenduser.FieldSessionID).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list end user names: %w", err)
	}
	out := make(map[uuid.UUID]string, len(rows))
	for _, row := range rows {
		out[row.ID] = row.SessionID
	}
	return out, nil
}

func (s *appRunnerLogNameStore) environmentNames(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]string, error) {
	rows, err := s.enterpriseClient.Environment.Query().
		Where(entenv.IDIn(ids...)).
		Select(entenv.FieldID, entenv.FieldName).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list environment names: %w", err)
	}
	out := make(map[uuid.UUID]string, len(rows))
	for _, r := range rows {
		out[r.ID] = r.Name
	}
	return out, nil
}

func (s *appRunnerLogNameStore) workspaceNames(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]string, error) {
	ws, err := s.workspaces.ListWithoutPagination(ctx, workspace.Selector{WorkspaceIDs: ids})
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]string, len(ws))
	for _, w := range ws {
		id, perr := uuid.Parse(w.ID)
		if perr != nil {
			continue
		}
		out[id] = w.Name
	}
	return out, nil
}

// appNames prefers the operations that deployed an app. Operations keep the
// name they recorded, so an app that has been deleted from Dify still resolves.
//
// Only the newest operation per app is fetched. Every deploy and undeploy
// attempt writes a row, so an app accumulates them without bound, and the name
// on the newest is the closest this side holds to the app's current one.
func (s *appRunnerLogNameStore) appNames(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]string, error) {
	if len(ids) == 0 {
		return map[uuid.UUID]string{}, nil
	}
	rows, err := s.enterpriseClient.DeploymentOperation.Query().
		Where(
			entoperation.AppIDIn(ids...),
			func(selector *entsql.Selector) {
				newer := entsql.Table(entoperation.Table).As("newer")
				selector.Where(entsql.NotExists(
					entsql.Select(newer.C(entoperation.FieldID)).
						From(newer).
						Where(entsql.And(
							entsql.ColumnsEQ(newer.C(entoperation.FieldAppID), selector.C(entoperation.FieldAppID)),
							entsql.Or(
								entsql.ColumnsGT(newer.C(entoperation.FieldRequestedAt), selector.C(entoperation.FieldRequestedAt)),
								entsql.And(
									entsql.ColumnsEQ(newer.C(entoperation.FieldRequestedAt), selector.C(entoperation.FieldRequestedAt)),
									entsql.ColumnsGT(newer.C(entoperation.FieldID), selector.C(entoperation.FieldID)),
								),
							),
						)),
				))
			},
		).
		Select(entoperation.FieldAppID, entoperation.FieldAppName).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list app deployment operations: %w", err)
	}
	out := make(map[uuid.UUID]string, len(rows))
	for _, row := range rows {
		if row.AppName != "" {
			out[row.AppID] = row.AppName
		}
	}
	unnamedIDs := make([]uuid.UUID, 0, len(ids)-len(out))
	for _, id := range ids {
		if _, named := out[id]; !named {
			unnamedIDs = append(unnamedIDs, id)
		}
	}
	if len(unnamedIDs) == 0 {
		return out, nil
	}
	difyApps, err := s.difyClient.DifyApp.Query().
		Where(difyapp.IDIn(unnamedIDs...)).
		Select(difyapp.FieldID, difyapp.FieldName).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list Dify app names: %w", err)
	}
	for _, app := range difyApps {
		if app.Name != "" {
			out[app.ID] = app.Name
		}
	}
	return out, nil
}
