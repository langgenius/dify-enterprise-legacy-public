package biz

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/google/uuid"
	"github.com/langgenius/dify-enterprise/pkg/credentialsync"
	"github.com/langgenius/dify-enterprise/pkg/difyclient"
	"github.com/langgenius/dify-enterprise/pkg/difyclient/gen"
	workspaceerrors "github.com/langgenius/dify-enterprise/pkg/enterprise/errors"
	"github.com/langgenius/dify-enterprise/pkg/rbacclient"
	"github.com/langgenius/dify-enterprise/pkg/util/redisutil"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

type workspaceCreateOwners struct {
	AdminMemberRepo
	owner *AdminMember
}

func (r workspaceCreateOwners) Exist(context.Context, string) (bool, *AdminMember, error) {
	return true, r.owner, nil
}

type workspaceCreateReadback struct {
	AdminWorkspaceRepo
	workspaces sync.Map
}

func (r *workspaceCreateReadback) FindByID(_ context.Context, id string) (*AdminWorkspace, error) {
	if w, ok := r.workspaces.Load(id); ok {
		return w.(*AdminWorkspace), nil
	}
	return nil, workspaceerrors.ErrorWorkspaceNotFound
}

type workspaceCreateBindings struct {
	rbacclient.WorkspaceOwnerClient
	bindings sync.Map
}

func (r *workspaceCreateBindings) BootstrapAndBindWorkspaceOwner(_ context.Context, workspaceID, memberID string) error {
	r.bindings.Store(workspaceID, memberID)
	return nil
}

func TestAdminWorkspaceCreateConfirmsConcurrentCommitsAfterUpstreamTimeout(t *testing.T) {
	repo := &workspaceCreateReadback{}
	rbac := &workspaceCreateBindings{}
	owner := &AdminMember{ID: uuid.NewString(), Email: "owner@example.com", Name: "Owner", Status: "active"}
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		var input gen.WorkspaceCreatePayload
		if r.Method != http.MethodPost || r.URL.Path != "/inner/api/enterprise/workspace" ||
			json.NewDecoder(r.Body).Decode(&input) != nil || input.WorkspaceId == nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		id := *input.WorkspaceId
		if _, err := uuid.Parse(id); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}

		repo.workspaces.Store(id, &AdminWorkspace{
			ID: id, Name: input.Name, Status: "normal", OwnerID: owner.ID, OwnerEmail: owner.Email,
		})
		// The write is visible while Dify's HTTP response is still blocked.
		<-r.Context().Done()
	}))
	t.Cleanup(upstream.Close)
	client, err := difyclient.NewForConfig(&difyclient.DifyConfig{Endpoint: upstream.URL, Timeout: 250 * time.Millisecond})
	require.NoError(t, err)

	redisServer := miniredis.RunT(t)
	redisClient := redis.NewClient(&redis.Options{Addr: redisServer.Addr()})
	t.Cleanup(func() { require.NoError(t, redisClient.Close()) })
	uc := &AdminWorkspaceUsecase{
		workspaceRepo: repo, memberRepo: workspaceCreateOwners{owner: owner},
		difyClient: client, rbacBootstrapper: rbac, difyRedis: redisutil.NewDifyRedis(redisClient),
		logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}

	const parallel = 4
	type result struct {
		workspace *AdminWorkspace
		err       error
	}
	results := make(chan result, parallel)
	for range parallel {
		go func() {
			workspace, err := uc.Create(t.Context(), &AdminWorkspace{Name: "Same workspace name"}, owner.Email)
			results <- result{workspace, err}
		}()
	}

	ids := make(map[string]struct{})
	for range parallel {
		result := <-results
		require.NoError(t, result.err)
		require.Equal(t, owner.ID, result.workspace.OwnerID)
		require.Equal(t, "Same workspace name", result.workspace.Name)
		ids[result.workspace.ID] = struct{}{}
		boundOwner, ok := rbac.bindings.Load(result.workspace.ID)
		require.True(t, ok)
		require.Equal(t, owner.ID, boundOwner)
	}
	require.Len(t, ids, parallel)
	require.EqualValues(t, parallel, calls.Load())
	require.EqualValues(t, parallel, redisClient.LLen(t.Context(), credentialsync.WorkspaceSyncQueue).Val())
}

func TestAdminWorkspaceCreateConfirmationDoesNotUseSameNameWorkspace(t *testing.T) {
	repo := &workspaceCreateReadback{}
	ownerID, otherID, requestedID := uuid.NewString(), uuid.NewString(), uuid.NewString()
	repo.workspaces.Store(otherID, &AdminWorkspace{ID: otherID, Name: "Same workspace name", OwnerID: ownerID})
	uc := &AdminWorkspaceUsecase{workspaceRepo: repo}
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Millisecond)
	defer cancel()

	require.Nil(t, uc.confirmCreatedWorkspace(ctx, requestedID, "Same workspace name", ownerID))
}
