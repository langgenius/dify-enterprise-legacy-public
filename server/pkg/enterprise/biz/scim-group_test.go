package biz

import (
	"context"
	"log/slog"
	"testing"

	"github.com/elimity-com/scim"
	filter "github.com/scim2/filter-parser/v2"
)

// ============================================================================
// Mock implementations
// ============================================================================

// mockAdminGroupMemberRepo records all method calls for verification
type mockAdminGroupMemberRepo struct {
	deleteCalls        []mockDeleteCall
	deleteByGroupCalls []string
}

type mockDeleteCall struct {
	groupID  string
	memberID string
}

func (m *mockAdminGroupMemberRepo) List(_ context.Context, _ ListOption) ([]AdminGroupMember, int, error) {
	return nil, 0, nil
}

func (m *mockAdminGroupMemberRepo) Exists(_ context.Context, _ string) (bool, error) {
	return true, nil
}

func (m *mockAdminGroupMemberRepo) FindByGroupID(_ context.Context, _ string) ([]*AdminGroupMember, error) {
	return nil, nil
}

func (m *mockAdminGroupMemberRepo) FindByGroupIDAndMemberID(_ context.Context, _ string, _ string) (*AdminGroupMember, error) {
	return nil, nil
}

func (m *mockAdminGroupMemberRepo) Add(_ context.Context, _ string, _ string) (AdminGroupMember, error) {
	return AdminGroupMember{}, nil
}

func (m *mockAdminGroupMemberRepo) AddBatch(_ context.Context, _ string, _ []string) ([]AdminGroupMember, error) {
	return nil, nil
}

func (m *mockAdminGroupMemberRepo) Delete(_ context.Context, groupID string, memberID string) error {
	m.deleteCalls = append(m.deleteCalls, mockDeleteCall{groupID: groupID, memberID: memberID})
	return nil
}

func (m *mockAdminGroupMemberRepo) DeleteByMemberID(_ context.Context, _ string) error {
	return nil
}

func (m *mockAdminGroupMemberRepo) DeleteByGroupID(_ context.Context, groupID string) error {
	m.deleteByGroupCalls = append(m.deleteByGroupCalls, groupID)
	return nil
}

// ============================================================================
// Test Cases
// ============================================================================

// TestRemoveSingleMemberWithValueArray reproduces the bug reported by customer.
//
// Customer's request:
//
//	{
//	  "schemas": ["urn:ietf:params:scim:api:messages:2.0:PatchOp"],
//	  "Operations": [{
//	    "op": "remove",
//	    "path": "members",
//	    "value": [{"value": "852ff246-5beb-4fcc-8135-6553705447c8"}]
//	  }]
//	}
//
// Expected behavior: Only delete the specified member
// Actual behavior (BUG): Deletes ALL members in the group
func TestRemoveSingleMemberWithValueArray(t *testing.T) {
	ctx := context.Background()
	groupID := "test-group-id"
	memberToRemove := "852ff246-5beb-4fcc-8135-6553705447c8"

	// Create mock repo
	mockRepo := &mockAdminGroupMemberRepo{}

	// Create usecase with mock
	usecase := &SCIMGroupUsecase{
		adminGroupMemberRepo: mockRepo,
		logger:               slog.Default(),
	}

	// Parse path "members" (this is what Azure Entra ID sends)
	path, err := filter.ParsePath([]byte("members"))
	if err != nil {
		t.Fatalf("Failed to parse path: %v", err)
	}

	// Construct the PatchOperation exactly as Azure Entra ID sends it
	op := scim.PatchOperation{
		Op:   "remove",
		Path: &path,
		Value: []any{
			map[string]any{
				"value": memberToRemove,
			},
		},
	}

	// Execute the operation
	err = usecase.handleRemoveOperation(ctx, op, groupID)
	if err != nil {
		t.Fatalf("handleRemoveOperation returned error: %v", err)
	}

	// Verify the results
	t.Logf("Delete() calls: %d", len(mockRepo.deleteCalls))
	t.Logf("DeleteByGroupID() calls: %d", len(mockRepo.deleteByGroupCalls))

	// Check if BUG is reproduced
	if len(mockRepo.deleteByGroupCalls) > 0 {
		t.Errorf("\n"+
			"=======================================================\n"+
			"BUG REPRODUCED!\n"+
			"=======================================================\n"+
			"Expected: Delete(groupID, \"%s\") to be called\n"+
			"Actual:   DeleteByGroupID(\"%s\") was called instead\n"+
			"\n"+
			"This means ALL members in the group were deleted,\n"+
			"instead of just the specified member.\n"+
			"=======================================================",
			memberToRemove, mockRepo.deleteByGroupCalls[0])
		return
	}

	// If we reach here, the bug is NOT present (or has been fixed)
	if len(mockRepo.deleteCalls) == 1 && mockRepo.deleteCalls[0].memberID == memberToRemove {
		t.Logf("CORRECT: Only member %s was deleted", memberToRemove)
	} else {
		t.Errorf("Unexpected behavior: deleteCalls=%v", mockRepo.deleteCalls)
	}
}

// TestRemoveMultipleMembersWithValueArray tests removing multiple specific members
func TestRemoveMultipleMembersWithValueArray(t *testing.T) {
	ctx := context.Background()
	groupID := "test-group-id"
	membersToRemove := []string{"user-1", "user-2", "user-3"}

	mockRepo := &mockAdminGroupMemberRepo{}
	usecase := &SCIMGroupUsecase{
		adminGroupMemberRepo: mockRepo,
		logger:               slog.Default(),
	}

	path, _ := filter.ParsePath([]byte("members"))

	// Build value array with multiple members
	valueArray := make([]any, len(membersToRemove))
	for i, m := range membersToRemove {
		valueArray[i] = map[string]any{"value": m}
	}

	op := scim.PatchOperation{
		Op:    "remove",
		Path:  &path,
		Value: valueArray,
	}

	err := usecase.handleRemoveOperation(ctx, op, groupID)
	if err != nil {
		t.Fatalf("handleRemoveOperation returned error: %v", err)
	}

	t.Logf("Delete() calls: %d", len(mockRepo.deleteCalls))
	t.Logf("DeleteByGroupID() calls: %d", len(mockRepo.deleteByGroupCalls))

	if len(mockRepo.deleteByGroupCalls) > 0 {
		t.Errorf("\n"+
			"BUG: DeleteByGroupID was called instead of Delete for each member\n"+
			"Expected: %d Delete() calls for members %v\n"+
			"Actual: DeleteByGroupID() was called",
			len(membersToRemove), membersToRemove)
		return
	}

	if len(mockRepo.deleteCalls) != len(membersToRemove) {
		t.Errorf("Expected %d Delete() calls, got %d", len(membersToRemove), len(mockRepo.deleteCalls))
	}
}

// TestRemoveSingleMemberWithPathFilter tests the path filter format (this should work correctly)
func TestRemoveSingleMemberWithPathFilter(t *testing.T) {
	ctx := context.Background()
	groupID := "test-group-id"
	memberToRemove := "user-123"

	mockRepo := &mockAdminGroupMemberRepo{}
	usecase := &SCIMGroupUsecase{
		adminGroupMemberRepo: mockRepo,
		logger:               slog.Default(),
	}

	// Parse path with filter: members[value eq "user-123"]
	pathStr := `members[value eq "` + memberToRemove + `"]`
	path, err := filter.ParsePath([]byte(pathStr))
	if err != nil {
		t.Fatalf("Failed to parse path: %v", err)
	}

	op := scim.PatchOperation{
		Op:   "remove",
		Path: &path,
	}

	err = usecase.handleRemoveOperation(ctx, op, groupID)
	if err != nil {
		t.Fatalf("handleRemoveOperation returned error: %v", err)
	}

	t.Logf("Delete() calls: %d", len(mockRepo.deleteCalls))
	t.Logf("DeleteByGroupID() calls: %d", len(mockRepo.deleteByGroupCalls))

	if len(mockRepo.deleteByGroupCalls) > 0 {
		t.Errorf("BUG: DeleteByGroupID was called instead of Delete")
		return
	}

	if len(mockRepo.deleteCalls) == 1 && mockRepo.deleteCalls[0].memberID == memberToRemove {
		t.Logf("CORRECT: Only member %s was deleted via path filter", memberToRemove)
	} else {
		t.Errorf("Unexpected behavior: deleteCalls=%v", mockRepo.deleteCalls)
	}
}

// TestRemoveAllMembersExplicit tests explicit removal of all members (no value)
func TestRemoveAllMembersExplicit(t *testing.T) {
	ctx := context.Background()
	groupID := "test-group-id"

	mockRepo := &mockAdminGroupMemberRepo{}
	usecase := &SCIMGroupUsecase{
		adminGroupMemberRepo: mockRepo,
		logger:               slog.Default(),
	}

	path, _ := filter.ParsePath([]byte("members"))

	// No value - should delete all members
	op := scim.PatchOperation{
		Op:    "remove",
		Path:  &path,
		Value: nil,
	}

	err := usecase.handleRemoveOperation(ctx, op, groupID)
	if err != nil {
		t.Fatalf("handleRemoveOperation returned error: %v", err)
	}

	t.Logf("Delete() calls: %d", len(mockRepo.deleteCalls))
	t.Logf("DeleteByGroupID() calls: %d", len(mockRepo.deleteByGroupCalls))

	if len(mockRepo.deleteByGroupCalls) == 1 {
		t.Logf("CORRECT: DeleteByGroupID was called (intentional removal of all members)")
	} else {
		t.Errorf("Expected DeleteByGroupID to be called once, got %d calls", len(mockRepo.deleteByGroupCalls))
	}
}

// TestRemoveAllMembersEmptyArray tests removal with empty value array
func TestRemoveAllMembersEmptyArray(t *testing.T) {
	ctx := context.Background()
	groupID := "test-group-id"

	mockRepo := &mockAdminGroupMemberRepo{}
	usecase := &SCIMGroupUsecase{
		adminGroupMemberRepo: mockRepo,
		logger:               slog.Default(),
	}

	path, _ := filter.ParsePath([]byte("members"))

	// Empty array - should delete all members
	op := scim.PatchOperation{
		Op:    "remove",
		Path:  &path,
		Value: []any{},
	}

	err := usecase.handleRemoveOperation(ctx, op, groupID)
	if err != nil {
		t.Fatalf("handleRemoveOperation returned error: %v", err)
	}

	t.Logf("Delete() calls: %d", len(mockRepo.deleteCalls))
	t.Logf("DeleteByGroupID() calls: %d", len(mockRepo.deleteByGroupCalls))

	if len(mockRepo.deleteByGroupCalls) == 1 {
		t.Logf("CORRECT: DeleteByGroupID was called (empty array means remove all)")
	} else {
		t.Errorf("Expected DeleteByGroupID to be called once, got %d calls", len(mockRepo.deleteByGroupCalls))
	}
}
