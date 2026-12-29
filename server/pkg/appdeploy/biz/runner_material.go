package biz

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/controltoken"
)

type RevisionBundle struct {
	TenantID               uuid.UUID
	WorkspaceName          string
	AppID                  uuid.UUID
	AppName                string
	EnvironmentID          uuid.UUID
	DeploymentID           uuid.UUID
	RevisionID             uuid.UUID
	SourceVersionID        uuid.UUID
	SourceVersion          string
	Kind                   appdeploy.Kind
	AssignmentGeneration   int64
	Artifact               appdeploy.Artifact
	Env                    []RuntimeEnvValue
	SecretEnvNames         []string
	TemplateSecretEnvNames []TemplateSecretEnvName
	FilePolicy             *appdeploy.FilePolicy
}

type RunnerMaterialUsecaseParams struct {
	Environments EnvironmentRepo
	Deployments  DeploymentRepo
	Revisions    DeploymentRevisionRepo
	Operations   DeploymentOperationRepo
	Retirements  RevisionRetirementRepo
	Materializer *RuntimeMaterializer
}

type RunnerMaterialUsecase struct {
	environments EnvironmentRepo
	deployments  DeploymentRepo
	revisions    DeploymentRevisionRepo
	operations   DeploymentOperationRepo
	retirements  RevisionRetirementRepo
	materializer *RuntimeMaterializer
}

func NewRunnerMaterialUsecase(params RunnerMaterialUsecaseParams) *RunnerMaterialUsecase {
	return &RunnerMaterialUsecase{
		environments: params.Environments,
		deployments:  params.Deployments,
		revisions:    params.Revisions,
		operations:   params.Operations,
		retirements:  params.Retirements,
		materializer: params.Materializer,
	}
}

func (uc *RunnerMaterialUsecase) FetchRevisionBundle(
	ctx context.Context,
	scope RunnerScope,
	ref AssignedRevisionRef,
) (*RevisionBundle, error) {
	deployment, revision, err := uc.authorizedRevision(ctx, scope, ref)
	if err != nil {
		return nil, err
	}
	artifact, env, err := uc.materializer.Materialize(ctx, revision)
	if err != nil {
		return nil, err
	}
	if err := uc.confirmRevisionStillAssigned(ctx, scope, ref); err != nil {
		return nil, err
	}
	operation, err := uc.operations.Get(ctx, revision.OperationID)
	if err != nil {
		return nil, fmt.Errorf("get deployment operation for revision bundle: %w", err)
	}
	if operation.SourceVersion == nil || strings.TrimSpace(*operation.SourceVersion) == "" {
		return nil, fmt.Errorf("deployment operation source version is required")
	}
	return &RevisionBundle{
		TenantID:               deployment.TenantID,
		WorkspaceName:          operation.TenantName,
		AppID:                  deployment.AppID,
		AppName:                operation.AppName,
		EnvironmentID:          deployment.EnvironmentID,
		DeploymentID:           deployment.ID,
		RevisionID:             revision.ID,
		SourceVersionID:        revision.Target.SourceVersionID,
		SourceVersion:          *operation.SourceVersion,
		Kind:                   revision.Target.Kind,
		AssignmentGeneration:   ref.AssignmentGeneration,
		Artifact:               artifact,
		Env:                    env.Values,
		SecretEnvNames:         env.SecretNames,
		TemplateSecretEnvNames: env.TemplateSecretNames,
		FilePolicy:             revision.Target.FilePolicy,
	}, nil
}

func (uc *RunnerMaterialUsecase) ResolveRevisionSecrets(
	ctx context.Context,
	scope RunnerScope,
	ref AssignedRevisionRef,
) (*RunSecrets, error) {
	deployment, revision, err := uc.authorizedRevision(ctx, scope, ref)
	if err != nil {
		return nil, err
	}
	secrets, err := uc.materializer.MaterializeSecrets(
		ctx,
		deployment.TenantID,
		revision.ID,
		revision.Target.ArtifactID,
	)
	if err != nil {
		return nil, err
	}
	if err := uc.confirmRevisionStillAssigned(ctx, scope, ref); err != nil {
		return nil, err
	}
	return secrets, nil
}

func (uc *RunnerMaterialUsecase) authorizedRevision(
	ctx context.Context,
	scope RunnerScope,
	ref AssignedRevisionRef,
) (*Deployment, *DeploymentRevision, error) {
	if scope.Isolated() && ref.DeploymentID != scope.DeploymentID {
		return nil, nil, controltoken.ErrInvalidControlTokenScope
	}
	if err := requireRuntimeEnvironment(ctx, uc.environments, scope.EnvironmentID); err != nil {
		return nil, nil, err
	}
	deployment, revision, err := resolveAssignedRevision(ctx, uc.deployments, uc.revisions, scope, ref)
	if err != nil {
		return nil, nil, err
	}
	if err := authorizeAssignedRevision(ctx, uc.retirements, deployment, revision, ref, true); err != nil {
		return nil, nil, err
	}
	return deployment, revision, nil
}

func (uc *RunnerMaterialUsecase) confirmRevisionStillAssigned(
	ctx context.Context,
	scope RunnerScope,
	ref AssignedRevisionRef,
) error {
	return confirmRevisionStillAssigned(
		ctx,
		uc.environments,
		uc.deployments,
		uc.revisions,
		uc.retirements,
		scope.EnvironmentID,
		ref,
		true,
	)
}
