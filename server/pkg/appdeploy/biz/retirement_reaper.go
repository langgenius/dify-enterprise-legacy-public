package biz

import (
	"context"
	"log/slog"
	"time"

	"github.com/langgenius/dify-enterprise/pkg/data"
)

type RetirementReapResult struct {
	Pruned            int
	PurgedDeployments int
}

type RetirementReaper struct {
	retirements  RevisionRetirementRepo
	deployments  DeploymentRepo
	environments EnvironmentRepo
	converge     EnvironmentConvergeRequester
	logger       *slog.Logger
}

func NewRetirementReaper(
	retirements RevisionRetirementRepo,
	deployments DeploymentRepo,
	environments EnvironmentRepo,
	converge EnvironmentConvergeRequester,
	logger *slog.Logger,
) *RetirementReaper {
	return &RetirementReaper{
		retirements:  retirements,
		deployments:  deployments,
		environments: environments,
		converge:     converge,
		logger:       logger,
	}
}

func (rr *RetirementReaper) Run(ctx context.Context, now time.Time, limit int) (RetirementReapResult, error) {
	var pruned RetirementPruneResult
	var purged int
	err := data.WithTx2(ctx, rr.retirements, rr.deployments, func(
		ctx context.Context,
		txRetirements RevisionRetirementTxRepo,
		txDeployments DeploymentTxRepo,
	) error {
		var err error
		pruned, err = txRetirements.PruneDue(ctx, now, limit)
		if err != nil {
			return err
		}
		purged, err = txDeployments.PurgeInactive(ctx, limit)
		return err
	})
	if err != nil {
		rr.logger.WarnContext(ctx, "appdeploy retirement reaper: failed to prune due retirements", "error", err)
		return RetirementReapResult{}, err
	}
	// A shared runner learns of a pruned retirement from the assignment bump
	// inside the transaction. An isolated runner the prune released is only
	// deleted by a converge, requested after the commit so the worker reads
	// the retirement as pruned.
	for _, environmentID := range pruned.EnvironmentIDs {
		requestIsolatedConvergeByID(ctx, rr.environments, rr.converge, environmentID)
	}
	return RetirementReapResult{Pruned: pruned.Count, PurgedDeployments: purged}, nil
}
