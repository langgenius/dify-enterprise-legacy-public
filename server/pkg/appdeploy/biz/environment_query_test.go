package biz_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
)

func TestEnvironmentQueryUsecase_List(t *testing.T) {
	db := newEnvironmentTestDB(t)
	query := biz.NewEnvironmentQueryUsecase(db.environments, testEnvironmentPlacement)
	ctx := context.Background()
	prod := newTestEnvironment(uuid.New(), "prod", appdeploy.EnvironmentStatusReady)
	staging := newTestEnvironment(uuid.New(), "staging", appdeploy.EnvironmentStatusReady)
	db.createEnvironment(t, prod)
	db.createEnvironment(t, staging)

	environments, err := query.List(ctx, biz.ListEnvironmentsFilter{Name: "prod"})

	require.NoError(t, err)
	assert.Len(t, environments, 1)
	assert.Equal(t, prod.ID, environments[0].ID)
}

func TestEnvironmentQueryUsecase_GetHidesDeleting(t *testing.T) {
	db := newEnvironmentTestDB(t)
	query := biz.NewEnvironmentQueryUsecase(db.environments, testEnvironmentPlacement)
	ctx := context.Background()
	environment := newTestEnvironment(uuid.New(), "prod", appdeploy.EnvironmentStatusReady)
	db.createEnvironment(t, environment)

	got, err := query.Get(ctx, environment.ID)
	require.NoError(t, err)
	assert.Equal(t, environment.ID, got.ID)

	db.fenceEnvironmentDeletion(t, environment.ID)

	_, err = query.Get(ctx, environment.ID)
	assert.True(t, errors.Is(err, biz.ErrEnvironmentNotFound))

	stillThere, err := query.GetIncludingDeleting(ctx, environment.ID)
	require.NoError(t, err)
	assert.Equal(t, appdeploy.EnvironmentStatusDeleting, stillThere.Status)
}
