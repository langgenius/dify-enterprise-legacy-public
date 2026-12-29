package biz

import (
	"context"

	"github.com/langgenius/dify-enterprise/pkg/rbacclient"
)

type transferCall struct {
	tenantID string
	oldID    string
	newID    string
}

type fakeOwnerClient struct {
	transferErr   error
	isOwnerErr    error
	rbacOwners    map[string]bool
	onTransfer    func()
	transferCalls []transferCall
}

var _ rbacclient.WorkspaceOwnerClient = (*fakeOwnerClient)(nil)

func (f *fakeOwnerClient) BootstrapAndBindWorkspaceOwner(context.Context, string, string) error {
	return nil
}

func (f *fakeOwnerClient) IsOwnerRole(context.Context, string, string) (bool, error) {
	return false, nil
}

func (f *fakeOwnerClient) IsWorkspaceOwner(_ context.Context, _, accountID string) (bool, error) {
	if f.isOwnerErr != nil {
		return false, f.isOwnerErr
	}
	return f.rbacOwners[accountID], nil
}

func (f *fakeOwnerClient) TransferOwner(_ context.Context, tenantID, oldID, newID string) error {
	if f.onTransfer != nil {
		f.onTransfer()
	}
	f.transferCalls = append(f.transferCalls, transferCall{tenantID: tenantID, oldID: oldID, newID: newID})
	return f.transferErr
}
