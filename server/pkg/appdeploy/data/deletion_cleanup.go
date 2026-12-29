package data

import (
	"context"
	"fmt"

	entsql "entgo.io/ent/dialect/sql"
	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	basedata "github.com/langgenius/dify-enterprise/pkg/data"
	enterprise_ent "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	entapikey "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/apikey"
	entlog "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/apprunnerlog"
	entdeployment "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/deployment"
	entdeploymentartifact "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/deploymentartifact"
	entrevision "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/deploymentrevision"
	entenvironmentapisetting "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/environmentapisetting"
	entenvironmentwebappacl "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/environmentwebappacl"
	entenvironmentwebappsetting "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/environmentwebappsetting"
	entretirement "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/revisionretirement"
	entrunner "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/runner"
)

var _ basedata.TransactionalRepository[biz.DeletionCleanupTxRepo] = (*deletionCleanupRepo)(nil)

type deletionCleanupRepo struct {
	client      *enterprise_ent.Client
	transaction basedata.Transaction
}

func NewDeletionCleanupRepo(client basedata.EnterpriseClient) biz.DeletionCleanupRepo {
	return &deletionCleanupRepo{client: (*enterprise_ent.Client)(client)}
}

func (r *deletionCleanupRepo) Begin(ctx context.Context) (basedata.TransactionalRepository[biz.DeletionCleanupTxRepo], error) {
	if r.transaction != nil {
		return nil, errNestedTransaction
	}
	tx, err := r.client.Tx(ctx)
	if err != nil {
		return nil, fmt.Errorf("start deletion cleanup transaction: %w", err)
	}
	return &deletionCleanupRepo{client: tx.Client(), transaction: tx}, nil
}

func (r *deletionCleanupRepo) GetTx() basedata.Transaction {
	return r.transaction
}

func (r *deletionCleanupRepo) Unwrap() biz.DeletionCleanupTxRepo {
	return r
}

func (r *deletionCleanupRepo) DeleteByApp(ctx context.Context, tenantID, appID uuid.UUID) error {
	return r.delete(ctx, tenantID, &appID)
}

func (r *deletionCleanupRepo) DeleteByTenant(ctx context.Context, tenantID uuid.UUID) error {
	return r.delete(ctx, tenantID, nil)
}

func (r *deletionCleanupRepo) delete(ctx context.Context, tenantID uuid.UUID, appID *uuid.UUID) error {
	client := r.client
	logDelete := client.AppRunnerLog.Delete().Where(entlog.TenantID(tenantID.String()))
	deploymentQuery := client.Deployment.Query().Where(entdeployment.TenantID(tenantID))
	apiKeyDelete := client.ApiKey.Delete().Where(entapikey.TenantID(tenantID))
	apiSettingDelete := client.EnvironmentAPISetting.Delete().Where(entenvironmentapisetting.TenantID(tenantID))
	webAppSettingQuery := client.EnvironmentWebAppSetting.Query().Where(entenvironmentwebappsetting.TenantID(tenantID))
	if appID != nil {
		logDelete.Where(entlog.AppID(*appID))
		deploymentQuery.Where(entdeployment.AppID(*appID))
		apiKeyDelete.Where(entapikey.AppID(*appID))
		apiSettingDelete.Where(entenvironmentapisetting.AppID(*appID))
		webAppSettingQuery.Where(entenvironmentwebappsetting.AppID(*appID))
	}
	if _, err := logDelete.Exec(ctx); err != nil {
		return fmt.Errorf("delete app runner logs: %w", err)
	}
	if err := deleteChatRowsByOwner(ctx, client, tenantID, appID); err != nil {
		return err
	}
	deploymentIDs, err := deploymentQuery.IDs(ctx)
	if err != nil {
		return fmt.Errorf("list deletion cleanup deployment ids: %w", err)
	}
	if len(deploymentIDs) > 0 {
		revisionIDs, queryErr := client.DeploymentRevision.Query().
			Where(entrevision.DeploymentIDIn(deploymentIDs...)).
			IDs(ctx)
		if queryErr != nil {
			return fmt.Errorf("list deletion cleanup revision ids: %w", queryErr)
		}
		if err := deleteRevisionsByIDs(ctx, client, revisionIDs); err != nil {
			return err
		}
		if _, err := client.RevisionRetirement.Delete().
			Where(entretirement.DeploymentIDIn(deploymentIDs...)).
			Exec(ctx); err != nil {
			return fmt.Errorf("delete owner revision retirements: %w", err)
		}
		if _, err := client.Runner.Delete().
			Where(
				entrunner.OwnerTypeEQ(entrunner.OwnerTypeDeployment),
				entrunner.OwnerIDIn(deploymentIDs...),
			).
			Exec(ctx); err != nil {
			return fmt.Errorf("delete deployment runners: %w", err)
		}
		if _, err := client.Deployment.Delete().Where(entdeployment.IDIn(deploymentIDs...)).Exec(ctx); err != nil {
			return fmt.Errorf("delete deployments: %w", err)
		}
	}
	artifactQuery := client.DeploymentArtifact.Query().Where(
		entdeploymentartifact.TenantID(tenantID),
		func(selector *entsql.Selector) { lockSelector(selector) },
	)
	artifactDelete := client.DeploymentArtifact.Delete().Where(entdeploymentartifact.TenantID(tenantID))
	if appID != nil {
		artifactQuery.Where(entdeploymentartifact.AppID(*appID))
		artifactDelete.Where(entdeploymentartifact.AppID(*appID))
	}
	if _, err := artifactQuery.Order(enterprise_ent.Asc(entdeploymentartifact.FieldID)).IDs(ctx); err != nil {
		return fmt.Errorf("lock owner deployment artifacts: %w", err)
	}
	if _, err := artifactDelete.Exec(ctx); err != nil {
		return fmt.Errorf("delete owner deployment artifacts: %w", err)
	}
	if _, err := apiKeyDelete.Exec(ctx); err != nil {
		return fmt.Errorf("delete api keys: %w", err)
	}
	if _, err := apiSettingDelete.Exec(ctx); err != nil {
		return fmt.Errorf("delete environment api settings: %w", err)
	}
	webAppSettingIDs, err := webAppSettingQuery.IDs(ctx)
	if err != nil {
		return fmt.Errorf("list environment web app setting ids: %w", err)
	}
	if len(webAppSettingIDs) > 0 {
		if err := forEachUUIDBatch(webAppSettingIDs, func(ids []uuid.UUID) error {
			if _, err := client.EnvironmentWebAppACL.Delete().Where(entenvironmentwebappacl.WebAppSettingIDIn(ids...)).Exec(ctx); err != nil {
				return fmt.Errorf("delete environment web app ACLs: %w", err)
			}
			if _, err := client.EnvironmentWebAppSetting.Delete().Where(entenvironmentwebappsetting.IDIn(ids...)).Exec(ctx); err != nil {
				return fmt.Errorf("delete environment web app settings: %w", err)
			}
			return nil
		}); err != nil {
			return err
		}
	}
	return nil
}
