package biz

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/apprunnerroute"
	"github.com/langgenius/dify-enterprise/pkg/data"
)

type RegisteredRunner struct {
	RunnerID        uuid.UUID
	JoinToken       string
	ControlEndpoint string
}

type AppRunnerControlEndpoint string

type RunnerRegistrationUsecase struct {
	environments    EnvironmentRepo
	runners         RunnerRepo
	joinTokens      *RunnerJoinTokenUsecase
	apiKeys         *APIKeyUsecase
	controlEndpoint string
}

func NewRunnerRegistrationUsecase(
	environments EnvironmentRepo,
	runners RunnerRepo,
	joinTokens *RunnerJoinTokenUsecase,
	apiKeys *APIKeyUsecase,
	controlEndpoint AppRunnerControlEndpoint,
) *RunnerRegistrationUsecase {
	return &RunnerRegistrationUsecase{
		environments:    environments,
		runners:         runners,
		joinTokens:      joinTokens,
		apiKeys:         apiKeys,
		controlEndpoint: strings.TrimSpace(string(controlEndpoint)),
	}
}

func (uc *RunnerRegistrationUsecase) IssueBundleRegistration(ctx context.Context, environmentID uuid.UUID, endpoint string) (*RegisteredRunner, error) {
	env, err := uc.registrationEnvironment(ctx, environmentID)
	if err != nil {
		return nil, err
	}
	endpoint = strings.TrimSpace(endpoint)
	if apprunnerroute.ValidateDirectUpstream(endpoint) != nil {
		return nil, ErrInvalidArgument
	}
	if uc.controlEndpoint == "" {
		return nil, ErrRunnerControlNotConfigured
	}
	runnerID := uuid.New()
	var runner *Runner
	err = data.WithTx(ctx, uc.runners, func(ctx context.Context, txRunners RunnerTxRepo) error {
		var err error
		runner, err = txRunners.GetOrCreate(ctx, CreateRunnerCmd{
			ID:            runnerID,
			OwnerType:     RunnerOwnerTypeEnvironment,
			OwnerID:       env.ID,
			EnvironmentID: env.ID,
			Endpoint:      endpoint,
		})
		return err
	})
	if err != nil {
		if !errors.Is(err, ErrRunnerConflict) {
			return nil, err
		}
		runner, err = uc.runners.GetByOwner(ctx, RunnerOwnerTypeEnvironment, env.ID)
		if err != nil {
			return nil, err
		}
	}
	if runner.JoinTokenDigest != "" {
		return uc.rotateJoinToken(ctx, runner)
	}
	if strings.TrimSpace(runner.Endpoint) != endpoint {
		return nil, fmt.Errorf("app-runner registered under a different endpoint: %w", ErrRunnerConflict)
	}
	if err := uc.apiKeys.InvalidateEnvironmentRoutes(ctx, environmentID); err != nil {
		return nil, err
	}
	issued, err := NewRunnerJoinToken(runner.ID)
	if err != nil {
		return nil, err
	}
	if err := uc.runners.InitializeJoinTokenDigest(ctx, runner.ID, issued.Digest); err != nil {
		// A concurrent bundle request initialized the digest first. Rotate from
		// the stored runner so this request still receives a usable token.
		if errors.Is(err, ErrRunnerConflict) {
			return uc.rotateJoinToken(ctx, runner)
		}
		return nil, err
	}
	return &RegisteredRunner{
		RunnerID:        runner.ID,
		JoinToken:       issued.Token,
		ControlEndpoint: uc.controlEndpoint,
	}, nil
}

func (uc *RunnerRegistrationUsecase) rotateJoinToken(ctx context.Context, runner *Runner) (*RegisteredRunner, error) {
	joinToken, err := uc.joinTokens.IssueJoinToken(ctx, runner.ID)
	if err != nil {
		return nil, err
	}
	return &RegisteredRunner{
		RunnerID:        runner.ID,
		JoinToken:       joinToken,
		ControlEndpoint: uc.controlEndpoint,
	}, nil
}

func (uc *RunnerRegistrationUsecase) registrationEnvironment(
	ctx context.Context,
	environmentID uuid.UUID,
) (*Environment, error) {
	if environmentID == uuid.Nil {
		return nil, ErrInvalidArgument
	}
	env, err := uc.environments.Get(ctx, environmentID)
	if err != nil {
		return nil, err
	}
	if env.Mode != appdeploy.EnvironmentModeShared || env.Backend != appdeploy.EnvironmentBackendExternal {
		return nil, ErrRunnerRegistrationNotAllowed
	}
	if !environmentAcceptsRuntime(env) {
		return nil, ErrEnvironmentNotReady
	}
	return env, nil
}
