package biz

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy/controltoken"
)

type AppRunnerControlSigningKey string

type ControlToken struct {
	AccessToken string
	ExpiresAt   time.Time
}

type RunnerSessionUsecase struct {
	runners      RunnerRepo
	environments EnvironmentRepo
	joinTokens   *RunnerJoinTokenUsecase
	deployments  DeploymentRepo
	signer       *controltoken.Signer
}

func NewRunnerSessionUsecase(
	signingKey AppRunnerControlSigningKey,
	runners RunnerRepo,
	environments EnvironmentRepo,
	joinTokens *RunnerJoinTokenUsecase,
	deployments DeploymentRepo,
) *RunnerSessionUsecase {
	return &RunnerSessionUsecase{
		runners:      runners,
		environments: environments,
		joinTokens:   joinTokens,
		deployments:  deployments,
		signer:       controltoken.NewSigner(controltoken.NewKeySet(controltoken.SigningKey(signingKey))),
	}
}

func (uc *RunnerSessionUsecase) ExchangeToken(ctx context.Context, joinToken string) (*ControlToken, error) {
	if strings.TrimSpace(joinToken) == "" {
		return nil, ErrRunnerJoinTokenRequired
	}
	runner, err := uc.joinTokens.AuthenticateRunner(ctx, joinToken)
	if err != nil {
		return nil, err
	}
	if err := requireRuntimeEnvironment(ctx, uc.environments, runner.EnvironmentID); err != nil {
		return nil, err
	}
	scope, err := uc.runnerScope(ctx, runner)
	if err != nil {
		return nil, err
	}
	signed, expiresAt, err := uc.signer.IssueControlToken(scope)
	if err != nil {
		return nil, err
	}
	// The first exchange seeds last_connected_at; every reconcile advances it from
	// then on, and the console reads it as the last-reconcile time.
	if runner.LastConnectedAt == nil {
		if err := uc.runners.TouchConnection(ctx, runner.ID, timeNow()); err != nil {
			return nil, err
		}
	}
	return &ControlToken{AccessToken: signed, ExpiresAt: expiresAt}, nil
}

func (uc *RunnerSessionUsecase) runnerScope(ctx context.Context, runner *Runner) (RunnerScope, error) {
	scope := RunnerScope{
		EnvironmentID: runner.EnvironmentID,
		RunnerID:      runner.ID,
	}
	switch runner.OwnerType {
	case RunnerOwnerTypeEnvironment:
		if runner.OwnerID != runner.EnvironmentID {
			return RunnerScope{}, ErrInvalidRunnerJoinToken
		}
	case RunnerOwnerTypeDeployment:
		deployment, err := uc.deployments.Get(ctx, runner.OwnerID)
		if err != nil {
			if errors.Is(err, ErrDeploymentNotFound) {
				return RunnerScope{}, ErrInvalidRunnerJoinToken
			}
			return RunnerScope{}, err
		}
		if deployment.EnvironmentID != runner.EnvironmentID {
			return RunnerScope{}, ErrInvalidRunnerJoinToken
		}
		scope.TenantID = deployment.TenantID
		scope.DeploymentID = deployment.ID
	default:
		return RunnerScope{}, ErrInvalidRunnerJoinToken
	}
	return scope, nil
}
