package data

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	basedata "github.com/langgenius/dify-enterprise/pkg/data"
	enterprise_ent "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	entdeployment "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/deployment"
	entrevision "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/deploymentrevision"
	entenvironmentapisetting "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/environmentapisetting"
	entenvironmentwebappacl "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/environmentwebappacl"
	entenvironmentwebappsetting "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/environmentwebappsetting"
	entretirement "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/revisionretirement"
	entrunner "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/runner"
)

var _ basedata.TransactionalRepository[biz.EnvironmentDeletionTxRepo] = (*environmentDeletionRepo)(nil)

type environmentDeletionRepo struct {
	client      *enterprise_ent.Client
	transaction basedata.Transaction
}

func NewEnvironmentDeletionRepo(client basedata.EnterpriseClient) biz.EnvironmentDeletionRepo {
	return &environmentDeletionRepo{client: (*enterprise_ent.Client)(client)}
}

func (r *environmentDeletionRepo) Begin(ctx context.Context) (basedata.TransactionalRepository[biz.EnvironmentDeletionTxRepo], error) {
	if r.transaction != nil {
		return nil, errNestedTransaction
	}
	tx, err := r.client.Tx(ctx)
	if err != nil {
		return nil, fmt.Errorf("start environment deletion transaction: %w", err)
	}
	return &environmentDeletionRepo{client: tx.Client(), transaction: tx}, nil
}

func (r *environmentDeletionRepo) GetTx() basedata.Transaction {
	return r.transaction
}

func (r *environmentDeletionRepo) Unwrap() biz.EnvironmentDeletionTxRepo {
	return r
}

func (r *environmentDeletionRepo) FenceEnvironmentDeletion(
	ctx context.Context,
	cmd biz.FenceEnvironmentDeletionCmd,
) (*biz.Environment, error) {
	row, err := lockEnvironmentRow(ctx, r.client, cmd.EnvironmentID)
	if err != nil {
		return nil, err
	}
	blocked, err := environmentDeletionBlocked(ctx, r.client, cmd.EnvironmentID)
	if err != nil {
		return nil, err
	}
	if blocked {
		return nil, biz.ErrEnvironmentHasActiveDeployments
	}
	if row.Status != appdeploy.EnvironmentStatusDeleting {
		row, err = r.client.Environment.UpdateOneID(cmd.EnvironmentID).
			SetStatus(appdeploy.EnvironmentStatusDeleting).
			SetStatusMessage("environment deleting").
			ClearLastError().
			AddVersion(1).
			Save(ctx)
		if err != nil {
			return nil, fmt.Errorf("fence environment deletion: %w", err)
		}
	}
	if _, err := (&deploymentOperationRepo{client: r.client}).FailActiveByEnvironment(ctx, biz.FailDeploymentOperationsByEnvironmentCmd{
		EnvironmentID: cmd.EnvironmentID,
		FinalizedAt:   cmd.FinalizedAt,
	}); err != nil {
		return nil, err
	}
	return (&environmentRepo{}).toEnvironment(row), nil
}

func (r *environmentDeletionRepo) PurgeDeletingEnvironment(
	ctx context.Context,
	cmd biz.PurgeDeletingEnvironmentCmd,
) error {
	row, err := lockEnvironmentRow(ctx, r.client, cmd.EnvironmentID)
	if err != nil {
		if basedata.IsNotFound(err) || errors.Is(err, biz.ErrEnvironmentNotFound) {
			return nil
		}
		return err
	}
	if row.Status != appdeploy.EnvironmentStatusDeleting {
		return biz.ErrEnvironmentConflict
	}
	blocked, err := environmentDeletionBlocked(ctx, r.client, cmd.EnvironmentID)
	if err != nil {
		return err
	}
	if blocked {
		return biz.ErrEnvironmentHasActiveDeployments
	}

	deploymentIDs, err := r.client.Deployment.Query().
		Where(entdeployment.EnvironmentID(cmd.EnvironmentID)).
		Order(enterprise_ent.Asc(entdeployment.FieldID)).
		IDs(ctx)
	if err != nil {
		return fmt.Errorf("list environment deployments for deletion: %w", err)
	}
	if err := r.deleteSettings(ctx, cmd.EnvironmentID); err != nil {
		return err
	}
	if err := deleteChatRowsByEnvironment(ctx, r.client, cmd.EnvironmentID); err != nil {
		return err
	}
	if _, err := r.client.Runner.Delete().Where(
		entrunner.EnvironmentID(cmd.EnvironmentID),
		entrunner.OwnerTypeEQ(entrunner.OwnerTypeEnvironment),
		entrunner.OwnerID(cmd.EnvironmentID),
	).Exec(ctx); err != nil {
		return fmt.Errorf("delete environment runner: %w", err)
	}
	return r.purgeDeploymentsAndEnvironment(ctx, cmd, deploymentIDs)
}

func (r *environmentDeletionRepo) deleteSettings(ctx context.Context, environmentID uuid.UUID) error {
	settingIDs, err := r.client.EnvironmentWebAppSetting.Query().
		Where(entenvironmentwebappsetting.EnvironmentID(environmentID)).
		IDs(ctx)
	if err != nil {
		return fmt.Errorf("list environment web app settings for deletion: %w", err)
	}
	if len(settingIDs) > 0 {
		if _, err := r.client.EnvironmentWebAppACL.Delete().
			Where(entenvironmentwebappacl.WebAppSettingIDIn(settingIDs...)).
			Exec(ctx); err != nil {
			return fmt.Errorf("delete environment web app ACLs: %w", err)
		}
		if _, err := r.client.EnvironmentWebAppSetting.Delete().
			Where(entenvironmentwebappsetting.IDIn(settingIDs...)).
			Exec(ctx); err != nil {
			return fmt.Errorf("delete environment web app settings: %w", err)
		}
	}
	if _, err := r.client.EnvironmentAPISetting.Delete().
		Where(entenvironmentapisetting.EnvironmentID(environmentID)).
		Exec(ctx); err != nil {
		return fmt.Errorf("delete environment API settings: %w", err)
	}
	return nil
}

func (r *environmentDeletionRepo) purgeDeploymentsAndEnvironment(
	ctx context.Context,
	cmd biz.PurgeDeletingEnvironmentCmd,
	deploymentIDs []uuid.UUID,
) error {
	if len(deploymentIDs) > 0 {
		revisionIDs, err := r.client.DeploymentRevision.Query().
			Where(entrevision.DeploymentIDIn(deploymentIDs...)).
			Order(enterprise_ent.Asc(entrevision.FieldID)).
			IDs(ctx)
		if err != nil {
			return fmt.Errorf("list environment revisions for deletion: %w", err)
		}
		if err := deleteRevisionsByIDs(ctx, r.client, revisionIDs); err != nil {
			return err
		}
		if _, err := r.client.RevisionRetirement.Delete().
			Where(entretirement.DeploymentIDIn(deploymentIDs...)).
			Exec(ctx); err != nil {
			return fmt.Errorf("delete environment revision retirements: %w", err)
		}
		if _, err := r.client.Runner.Delete().
			Where(
				entrunner.OwnerTypeEQ(entrunner.OwnerTypeDeployment),
				entrunner.OwnerIDIn(deploymentIDs...),
			).
			Exec(ctx); err != nil {
			return fmt.Errorf("delete environment deployment runners: %w", err)
		}
		if _, err := r.client.Deployment.Delete().
			Where(entdeployment.IDIn(deploymentIDs...)).
			Exec(ctx); err != nil {
			return fmt.Errorf("delete environment deployments: %w", err)
		}
	}
	if _, err := (&deploymentOperationRepo{client: r.client}).FailActiveByEnvironment(ctx, biz.FailDeploymentOperationsByEnvironmentCmd{
		EnvironmentID: cmd.EnvironmentID,
		FinalizedAt:   cmd.FinalizedAt,
	}); err != nil {
		return err
	}
	if err := r.client.Environment.DeleteOneID(cmd.EnvironmentID).Exec(ctx); err != nil {
		if basedata.IsNotFound(err) {
			return nil
		}
		return fmt.Errorf("delete environment: %w", err)
	}
	return nil
}
