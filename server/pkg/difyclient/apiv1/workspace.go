package apiv1

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/difyclient/gen"
	"github.com/langgenius/dify-enterprise/pkg/difyclient/utils"
)

type CreateToolCredentialRequest struct {
	TenantID    string            `json:"tenant_id"`
	UserID      string            `json:"user_id"`
	Provider    string            `json:"provider"`
	Credentials map[string]string `json:"credentials"`
	Name        string            `json:"name"`
	Type        string            `json:"type"`
}

type CreateToolCredentialResponse struct {
	Result string `json:"result"`
	ID     string `json:"id"`
}

type UpdateToolCredentialRequest struct {
	TenantID     string            `json:"tenant_id"`
	UserID       string            `json:"user_id"`
	Provider     string            `json:"provider"`
	Credentials  map[string]string `json:"credentials"`
	Name         string            `json:"name"`
	CredentialID string            `json:"credential_id"`
}

type UpdateToolCredentialResponse struct {
	Result string `json:"result"`
}

type Workspace interface {
	CleanupResources(ctx context.Context, workspaceID string) error
	Create(ctx context.Context, req gen.WorkspaceCreatePayload) (*gen.WorkspaceResponse, error)
	JoinMember(ctx context.Context, req gen.WorkspaceMemberPayload) error
	CreateToolCredential(ctx context.Context, ws *CreateToolCredentialRequest) (*CreateToolCredentialResponse, error)
	UpdateToolCredential(ctx context.Context, ws *UpdateToolCredentialRequest) (*UpdateToolCredentialResponse, error)
}

type WorkspaceV1Client struct {
	Client *utils.Client
}

const (
	workspaceCleanupTimeout  = 15 * time.Second
	workspaceCleanupAttempts = 3
)

// CleanupResources deletes resource records and schedules Dify's existing
// cleanup tasks. The workspace and its memberships are deleted by the caller.
func (w *WorkspaceV1Client) CleanupResources(ctx context.Context, workspaceID string) error {
	id, err := uuid.Parse(workspaceID)
	if err != nil {
		return fmt.Errorf("invalid workspace ID: %w", err)
	}
	client := w.Client.WithTimeout(workspaceCleanupTimeout)
	path := "/inner/api/enterprise/workspace/" + id.String() + "/resources"
	for attempt := 0; attempt < workspaceCleanupAttempts; attempt++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		resp, err := client.Delete(ctx, path, nil, nil)
		if err == nil {
			resp.Body.Close()
			if resp.StatusCode == http.StatusNotFound {
				return nil
			}
			if resp.StatusCode >= http.StatusOK && resp.StatusCode < http.StatusMultipleChoices {
				return nil
			}
			return fmt.Errorf("workspace cleanup returned unexpected HTTP status: %d", resp.StatusCode)
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		var httpErr *utils.HTTPError
		if errors.As(err, &httpErr) {
			if httpErr.StatusCode == http.StatusNotFound {
				return nil
			}
		}
		if !retryWorkspaceCleanup(err) || attempt == workspaceCleanupAttempts-1 {
			return fmt.Errorf("workspace resource cleanup failed after %d attempt(s): %w", attempt+1, err)
		}
		timer := time.NewTimer(time.Duration(1<<attempt) * time.Second)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
	return nil
}

func retryWorkspaceCleanup(err error) bool {
	var httpErr *utils.HTTPError
	if errors.As(err, &httpErr) {
		return httpErr.StatusCode == http.StatusRequestTimeout ||
			httpErr.StatusCode == http.StatusTooManyRequests || httpErr.StatusCode >= http.StatusInternalServerError
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return true
	}
	var opErr *net.OpError
	return errors.As(err, &opErr) || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF)
}

func (w *WorkspaceV1Client) Create(ctx context.Context, req gen.WorkspaceCreatePayload) (*gen.WorkspaceResponse, error) {
	res, err := w.Client.Inner.CreateEnterpriseWorkspaceWithResponse(ctx, req)
	if err := checkInner(res, err); err != nil {
		return nil, err
	}
	body, err := expectJSON(res, res.JSON200)
	if err != nil {
		return nil, err
	}
	return &body.Tenant, nil
}

func (w *WorkspaceV1Client) JoinMember(ctx context.Context, req gen.WorkspaceMemberPayload) error {
	res, err := w.Client.Inner.JoinEnterpriseWorkspaceMemberWithResponse(ctx, req)
	return checkInner(res, err)
}

// CreateToolCredential is hand-written, like the other tool credential methods.
// TODO: the tool credential endpoints are not in the inner API spec yet; move
// them to the generated client once they are.
func (w *WorkspaceV1Client) CreateToolCredential(ctx context.Context, ws *CreateToolCredentialRequest) (*CreateToolCredentialResponse, error) {
	resp, err := w.Client.Post(ctx, "/inner/api/enterprise/workspace/tool/credential", ws)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var r CreateToolCredentialResponse
	if err := json.NewDecoder(resp.Body).Decode(&r); err != nil {
		return nil, err
	}
	return &r, nil
}

func (w *WorkspaceV1Client) UpdateToolCredential(ctx context.Context, ws *UpdateToolCredentialRequest) (*UpdateToolCredentialResponse, error) {
	resp, err := w.Client.Post(ctx, "/inner/api/enterprise/workspace/tool/credential/update", ws)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var r UpdateToolCredentialResponse
	if err := json.NewDecoder(resp.Body).Decode(&r); err != nil {
		return nil, err
	}
	return &r, nil
}
