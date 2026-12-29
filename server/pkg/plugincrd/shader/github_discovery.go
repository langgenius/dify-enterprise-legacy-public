package shader

import (
	"context"
	"fmt"
	"time"

	"github.com/google/go-github/v63/github"
)

type listWorkflowRuns func(context.Context, string, string, string, *github.ListWorkflowRunsOptions) (*github.WorkflowRuns, *github.Response, error)

// discoverWorkflowRun polls independently of build completion. A missing run is
// not a build failure: it may appear on a later page or a subsequent query.
func discoverWorkflowRun(parent context.Context, list listWorkflowRuns, owner, repo, workflow, branch, title string, triggeredAt time.Time, timeout, initialDelay time.Duration) (int64, error) {
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	delay := initialDelay
	var lastErr error
	logger.Info("discovering workflow run", "owner", owner, "repo", repo, "workflow", workflow, "branch", branch, "trigger", title, "triggeredAt", triggeredAt, "timeout", timeout)
	for attempt := 1; ; attempt++ {
		for page := 1; page <= 10; {
			if ctx.Err() != nil {
				break
			}
			runs, resp, err := list(ctx, owner, repo, workflow, &github.ListWorkflowRunsOptions{
				Branch: branch, Event: "workflow_dispatch", ExcludePullRequests: true,
				Created:     ">=" + triggeredAt.Add(-time.Minute).UTC().Format(time.RFC3339),
				ListOptions: github.ListOptions{Page: page, PerPage: 100},
			})
			if err != nil {
				lastErr = err
				logger.Warn("workflow discovery query failed", "trigger", title, "attempt", attempt, "page", page, "error", err)
				break
			}
			lastErr = nil
			count := 0
			if runs != nil {
				count = len(runs.WorkflowRuns)
				for _, run := range runs.WorkflowRuns {
					if run == nil {
						continue
					}
					logger.Info("workflow discovery candidate", "trigger", title, "attempt", attempt, "page", page, "runID", run.GetID(), "title", run.GetDisplayTitle(), "status", run.GetStatus())
					if run.GetDisplayTitle() == title && run.GetID() != 0 {
						logger.Info("workflow run associated", "trigger", title, "runID", run.GetID(), "url", run.GetHTMLURL(), "attempt", attempt, "page", page)
						return run.GetID(), nil
					}
				}
			}
			logger.Info("workflow discovery query completed", "trigger", title, "attempt", attempt, "page", page, "count", count)
			if resp == nil || resp.NextPage == 0 {
				break
			}
			if resp.NextPage <= page {
				break
			}
			if resp.NextPage > 10 {
				logger.Warn("workflow discovery page limit reached", "trigger", title, "attempt", attempt, "maxPages", 10)
				break
			}
			page = resp.NextPage
		}
		logger.Info("workflow run not found, waiting to retry", "trigger", title, "attempt", attempt, "retryIn", delay)
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			if parent.Err() != nil {
				return 0, fmt.Errorf("workflow discovery cancelled for %q: %w", title, parent.Err())
			}
			if lastErr != nil {
				return 0, fmt.Errorf("workflow discovery timed out after %s for %q (last query error: %v): %w", timeout, title, lastErr, ctx.Err())
			}
			return 0, fmt.Errorf("workflow discovery timed out after %s for %q: %w", timeout, title, ctx.Err())
		case <-timer.C:
		}
		if delay < 20*time.Second {
			delay = min(delay*2, 20*time.Second)
		}
	}
}
