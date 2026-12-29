package runtime

import (
	"context"
	"errors"

	rg "github.com/langgenius/dify-enterprise/pkg/resource-group"
	"github.com/langgenius/dify-enterprise/pkg/resource-group/enforcement"
	"github.com/langgenius/dify-enterprise/pkg/resource-group/group"
)

type groupTokenStateAdapter struct {
	repo group.Repo
}

// NewGroupTokenStateAdapter returns a TokenStateReader backed by group.Repo.
func NewGroupTokenStateAdapter(repo group.Repo) enforcement.TokenStateReader {
	return &groupTokenStateAdapter{repo: repo}
}

func (a *groupTokenStateAdapter) IsTokenLimitReached(ctx context.Context, groupID string) (bool, error) {
	g, err := a.repo.Get(ctx, groupID)
	if err != nil {
		if errors.Is(err, rg.ErrGroupNotFound) {
			return false, nil
		}
		return false, err
	}
	return g.TokenLimitReachedAt != nil, nil
}
