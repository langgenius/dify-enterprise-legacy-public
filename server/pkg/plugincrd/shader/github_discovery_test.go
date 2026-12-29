package shader

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/go-github/v63/github"
)

func TestDiscoverWorkflowRunDelayed(t *testing.T) {
	calls := 0
	list := func(ctx context.Context, owner, repo, workflow string, opts *github.ListWorkflowRunsOptions) (*github.WorkflowRuns, *github.Response, error) {
		calls++
		if opts.Page != 1 || opts.PerPage != 100 || opts.Event != "workflow_dispatch" || opts.Created == "" {
			t.Fatalf("unexpected filters: %+v", opts)
		}
		runs := &github.WorkflowRuns{}
		if calls == 2 {
			runs.WorkflowRuns = []*github.WorkflowRun{{ID: github.Int64(42), DisplayTitle: github.String("trigger-test")}}
		}
		return runs, &github.Response{}, nil
	}
	id, err := discoverWorkflowRun(context.Background(), list, "owner", "repo", "compile.yml", "main", "trigger-test", time.Now(), time.Second, time.Millisecond)
	if err != nil || id != 42 || calls != 2 {
		t.Fatalf("id=%d calls=%d err=%v", id, calls, err)
	}
}

func TestDiscoverWorkflowRunSecondPage(t *testing.T) {
	calls := 0
	list := func(ctx context.Context, owner, repo, workflow string, opts *github.ListWorkflowRunsOptions) (*github.WorkflowRuns, *github.Response, error) {
		calls++
		if opts.Page == 1 {
			return &github.WorkflowRuns{WorkflowRuns: []*github.WorkflowRun{{ID: github.Int64(1), DisplayTitle: github.String("other")}}}, &github.Response{NextPage: 2}, nil
		}
		if opts.Page != 2 {
			t.Fatalf("unexpected page %d", opts.Page)
		}
		return &github.WorkflowRuns{WorkflowRuns: []*github.WorkflowRun{{ID: github.Int64(42), DisplayTitle: github.String("trigger-test")}}}, &github.Response{}, nil
	}
	id, err := discoverWorkflowRun(context.Background(), list, "owner", "repo", "compile.yml", "main", "trigger-test", time.Now(), time.Second, time.Millisecond)
	if err != nil || id != 42 || calls != 2 {
		t.Fatalf("id=%d calls=%d err=%v", id, calls, err)
	}
}

func TestDiscoverWorkflowRunTimeout(t *testing.T) {
	calls := 0
	list := func(ctx context.Context, owner, repo, workflow string, opts *github.ListWorkflowRunsOptions) (*github.WorkflowRuns, *github.Response, error) {
		calls++
		return &github.WorkflowRuns{}, &github.Response{}, nil
	}
	_, err := discoverWorkflowRun(context.Background(), list, "owner", "repo", "compile.yml", "main", "trigger-test", time.Now(), 30*time.Millisecond, time.Millisecond)
	if !errors.Is(err, context.DeadlineExceeded) || calls < 2 {
		t.Fatalf("calls=%d err=%v", calls, err)
	}
}

func TestDiscoverWorkflowRunCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	list := func(context.Context, string, string, string, *github.ListWorkflowRunsOptions) (*github.WorkflowRuns, *github.Response, error) {
		t.Fatal("must not query after cancellation")
		return nil, nil, nil
	}
	_, err := discoverWorkflowRun(ctx, list, "owner", "repo", "compile.yml", "main", "trigger-test", time.Now(), time.Second, time.Millisecond)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err=%v", err)
	}
}
