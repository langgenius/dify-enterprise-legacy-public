package policy

import (
	"context"
	"testing"

	"github.com/google/uuid"
	v1 "github.com/langgenius/dify-enterprise/pkg/apis/plugin-manager/v1"
	"github.com/langgenius/dify-enterprise/pkg/app"
	pc "github.com/langgenius/dify-enterprise/pkg/plugin-credential"
	wfpkg "github.com/langgenius/dify-enterprise/pkg/workflow"
	"github.com/langgenius/dify-enterprise/pkg/workspace"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type stubBuiltinToolProviderUsecase struct {
	providers map[string][]*pc.BuiltinToolProvider
}

func (s *stubBuiltinToolProviderUsecase) List(_ context.Context, sel *pc.BuiltinToolProviderSelector) ([]*pc.BuiltinToolProvider, error) {
	if sel.TenantID == nil {
		return nil, nil
	}
	return s.providers[*sel.TenantID], nil
}
func (s *stubBuiltinToolProviderUsecase) Get(_ context.Context, _ *pc.BuiltinToolProviderSelector) (*pc.BuiltinToolProvider, error) {
	return nil, nil
}
func (s *stubBuiltinToolProviderUsecase) ListPaginated(_ context.Context, _ *pc.BuiltinToolProviderSelector, _, _ int) ([]*pc.BuiltinToolProvider, error) {
	return nil, nil
}
func (s *stubBuiltinToolProviderUsecase) Create(_ context.Context, _ *pc.BuiltinToolProviderFields) (*pc.BuiltinToolProvider, error) {
	return nil, nil
}
func (s *stubBuiltinToolProviderUsecase) Update(_ context.Context, _ *pc.BuiltinToolProviderSelector, _ *pc.BuiltinToolProviderFields) error {
	return nil
}
func (s *stubBuiltinToolProviderUsecase) Delete(_ context.Context, _ *pc.BuiltinToolProviderSelector) error {
	return nil
}
func (s *stubBuiltinToolProviderUsecase) Count(_ context.Context, _ *pc.BuiltinToolProviderSelector) (int, error) {
	return 0, nil
}
func (s *stubBuiltinToolProviderUsecase) Exists(_ context.Context, _ *pc.BuiltinToolProviderSelector) (bool, error) {
	return false, nil
}

type stubWorkflowUsecase struct {
	byCredentialID map[string][]*wfpkg.DifyWorkflow
}

func (s *stubWorkflowUsecase) GetWorkflowsByCredentialID(_ context.Context, sel *wfpkg.DifyWorkflowSelector) ([]*wfpkg.DifyWorkflow, error) {
	return s.byCredentialID[sel.CredentialID], nil
}
func (s *stubWorkflowUsecase) ListVersionsByIDs(_ context.Context, _ []uuid.UUID) ([]*wfpkg.DifyWorkflow, error) {
	return nil, nil
}
func (s *stubWorkflowUsecase) ListWorkflowsByPluginId(_ context.Context, _, _ string) ([]*wfpkg.DifyWorkflow, error) {
	return nil, nil
}
func (s *stubWorkflowUsecase) CreateWorkflow(_ context.Context, _ *wfpkg.DifyWorkflow) (*wfpkg.DifyWorkflow, error) {
	return nil, nil
}
func (s *stubWorkflowUsecase) UpdateWorkflow(_ context.Context, _ *wfpkg.DifyWorkflow) error {
	return nil
}
func (s *stubWorkflowUsecase) DeleteWorkflow(_ context.Context, _ string) error { return nil }
func (s *stubWorkflowUsecase) GetPublished(_ context.Context, _, _, _ uuid.UUID) (*wfpkg.DifyWorkflow, error) {
	return nil, nil
}
func (s *stubWorkflowUsecase) ListPublishedByIDs(_ context.Context, _, _ uuid.UUID, _ []uuid.UUID) ([]*wfpkg.DifyWorkflow, error) {
	return nil, nil
}
func (s *stubWorkflowUsecase) ListPublishedByApp(_ context.Context, _, _ uuid.UUID) ([]*wfpkg.DifyWorkflow, error) {
	return nil, nil
}
func (s *stubWorkflowUsecase) ListByApp(_ context.Context, _, _ uuid.UUID) ([]*wfpkg.DifyWorkflow, error) {
	return nil, nil
}

type stubAppModelConfigUsecase struct {
	byAgentMode map[string][]*pc.DifyAppModelConfig
}

func (s *stubAppModelConfigUsecase) List(_ context.Context, sel *pc.DifyAppModelConfigSelector) ([]*pc.DifyAppModelConfig, error) {
	return s.byAgentMode[sel.AgentModeContains], nil
}
func (s *stubAppModelConfigUsecase) Get(_ context.Context, _ *pc.DifyAppModelConfigSelector) (*pc.DifyAppModelConfig, error) {
	return nil, nil
}
func (s *stubAppModelConfigUsecase) ListPaginated(_ context.Context, _ *pc.DifyAppModelConfigSelector, _, _ int) ([]*pc.DifyAppModelConfig, error) {
	return nil, nil
}

func makeWS(id string) *workspace.Workspace {
	return &workspace.Workspace{ID: id, Name: "WS " + id}
}

func TestToolManager_checkUsageItem_DefaultProvider(t *testing.T) {
	btp := &pc.BuiltinToolProvider{ID: "btp-1", Name: "my-tool", Provider: "vendor/plugin/tool", IsDefault: true}
	ws := makeWS("ws-0")

	mgr := &ToolManager{
		builtinToolProviderUsecase: &stubBuiltinToolProviderUsecase{
			providers: map[string][]*pc.BuiltinToolProvider{"ws-0": {btp}},
		},
		difyWorkflowUsecase:       &stubWorkflowUsecase{byCredentialID: nil},
		difyAppModelConfigUsecase: &stubAppModelConfigUsecase{byAgentMode: nil},
	}

	items, err := mgr.checkUsageItem(
		context.Background(), ws, nil, nil, nil,
		[]*app.DifyApp{}, []*app.DifyApp{},
	)
	require.NoError(t, err)
	require.Len(t, items, 1)
	assert.Equal(t, btp.ID, items[0].CredentialId)
	assert.True(t, items[0].IsDefault)
	assert.Nil(t, items[0].Workflow, "default provider should not include workflow detail")
}

func TestToolManager_checkUsageItem_NonDefaultWithWorkflow(t *testing.T) {
	btp := &pc.BuiltinToolProvider{ID: "btp-2", Name: "search", Provider: "vendor/plugin/search", IsDefault: false}
	ws := makeWS("ws-0")

	appsWF := []*app.DifyApp{{WorkflowID: "wf-1"}}

	mgr := &ToolManager{
		builtinToolProviderUsecase: &stubBuiltinToolProviderUsecase{
			providers: map[string][]*pc.BuiltinToolProvider{"ws-0": {btp}},
		},
		difyWorkflowUsecase: &stubWorkflowUsecase{
			byCredentialID: map[string][]*wfpkg.DifyWorkflow{
				"btp-2": {{ID: "wf-1", AppID: "app-1", AppName: "My App", AppIcon: "🔍", AppIconBackground: "#fff"}},
			},
		},
		difyAppModelConfigUsecase: &stubAppModelConfigUsecase{byAgentMode: nil},
	}

	items, err := mgr.checkUsageItem(
		context.Background(), ws, nil, nil, nil,
		appsWF, []*app.DifyApp{},
	)
	require.NoError(t, err)
	require.Len(t, items, 1)
	assert.Equal(t, btp.ID, items[0].CredentialId)
	assert.False(t, items[0].IsDefault)
	require.NotNil(t, items[0].Workflow)
	assert.Equal(t, "app-1", items[0].Workflow.AppId)
}

func TestToolManager_checkUsageItem_NonDefaultWithAgentConfig(t *testing.T) {
	btp := &pc.BuiltinToolProvider{ID: "btp-3", Name: "calc", Provider: "vendor/plugin/calc", IsDefault: false}
	ws := makeWS("ws-0")

	appsAgent := []*app.DifyApp{{AppModelConfigID: "amc-1"}}

	mgr := &ToolManager{
		builtinToolProviderUsecase: &stubBuiltinToolProviderUsecase{
			providers: map[string][]*pc.BuiltinToolProvider{"ws-0": {btp}},
		},
		difyWorkflowUsecase: &stubWorkflowUsecase{byCredentialID: nil},
		difyAppModelConfigUsecase: &stubAppModelConfigUsecase{
			byAgentMode: map[string][]*pc.DifyAppModelConfig{
				"btp-3": {{ID: "amc-1", AppID: "app-2", Model: "Agent App", AppIcon: "🤖", AppIconBackground: "#eee"}},
			},
		},
	}

	items, err := mgr.checkUsageItem(
		context.Background(), ws, nil, nil, nil,
		[]*app.DifyApp{}, appsAgent,
	)
	require.NoError(t, err)
	require.Len(t, items, 1)
	assert.Equal(t, btp.ID, items[0].CredentialId)
	require.NotNil(t, items[0].Workflow)
	assert.Equal(t, "app-2", items[0].Workflow.AppId)
}

func TestToolManager_checkUsageItem_UnusedNonDefaultProducesNoItem(t *testing.T) {
	btp := &pc.BuiltinToolProvider{ID: "btp-4", Name: "unused", Provider: "vendor/plugin/unused", IsDefault: false}
	ws := makeWS("ws-0")

	mgr := &ToolManager{
		builtinToolProviderUsecase: &stubBuiltinToolProviderUsecase{
			providers: map[string][]*pc.BuiltinToolProvider{"ws-0": {btp}},
		},
		difyWorkflowUsecase:       &stubWorkflowUsecase{byCredentialID: nil},
		difyAppModelConfigUsecase: &stubAppModelConfigUsecase{byAgentMode: nil},
	}

	items, err := mgr.checkUsageItem(
		context.Background(), ws, nil, nil, nil,
		[]*app.DifyApp{}, []*app.DifyApp{},
	)
	require.NoError(t, err)
	assert.Empty(t, items)
}

func TestToolManager_checkUsageItem_MultipleProvidersAllReturned(t *testing.T) {
	providers := []*pc.BuiltinToolProvider{
		{ID: "p1", Name: "tool1", Provider: "v/plugin/tool1", IsDefault: false},
		{ID: "p2", Name: "tool2", Provider: "v/plugin/tool2", IsDefault: false},
		{ID: "p3", Name: "tool3", Provider: "v/plugin/tool3", IsDefault: false},
	}
	ws := makeWS("ws-0")
	appsWF := []*app.DifyApp{{WorkflowID: "wf-x"}}

	wfByCredID := map[string][]*wfpkg.DifyWorkflow{}
	for _, p := range providers {
		wfByCredID[p.ID] = []*wfpkg.DifyWorkflow{
			{ID: "wf-" + p.ID, AppID: "app-" + p.ID, AppName: p.Name},
		}
	}

	mgr := &ToolManager{
		builtinToolProviderUsecase: &stubBuiltinToolProviderUsecase{
			providers: map[string][]*pc.BuiltinToolProvider{"ws-0": providers},
		},
		difyWorkflowUsecase:       &stubWorkflowUsecase{byCredentialID: wfByCredID},
		difyAppModelConfigUsecase: &stubAppModelConfigUsecase{byAgentMode: nil},
	}

	items, err := mgr.checkUsageItem(
		context.Background(), ws, nil, nil, nil,
		appsWF, []*app.DifyApp{},
	)
	require.NoError(t, err)
	assert.Len(t, items, 3, "all 3 non-default providers should produce results")
	ids := make(map[string]bool)
	for _, item := range items {
		ids[item.CredentialId] = true
	}
	for _, p := range providers {
		assert.True(t, ids[p.ID], "result missing for provider %s", p.ID)
	}
}

func TestToolManager_checkUsageItem_MixedDefaultAndNonDefault(t *testing.T) {
	defaultBTP := &pc.BuiltinToolProvider{ID: "def-1", Name: "default", Provider: "v/p/d", IsDefault: true}
	nonDefaultBTP := &pc.BuiltinToolProvider{ID: "nd-1", Name: "custom", Provider: "v/p/c", IsDefault: false}
	ws := makeWS("ws-0")
	appsWF := []*app.DifyApp{{WorkflowID: "wf-1"}}

	mgr := &ToolManager{
		builtinToolProviderUsecase: &stubBuiltinToolProviderUsecase{
			providers: map[string][]*pc.BuiltinToolProvider{
				"ws-0": {defaultBTP, nonDefaultBTP},
			},
		},
		difyWorkflowUsecase: &stubWorkflowUsecase{
			byCredentialID: map[string][]*wfpkg.DifyWorkflow{
				"nd-1": {{ID: "wf-1", AppID: "app-1", AppName: "Workflow App"}},
			},
		},
		difyAppModelConfigUsecase: &stubAppModelConfigUsecase{byAgentMode: nil},
	}

	items, err := mgr.checkUsageItem(
		context.Background(), ws, nil, nil, nil,
		appsWF, []*app.DifyApp{},
	)
	require.NoError(t, err)
	require.Len(t, items, 2)

	defaultItems := filterByDefault(items, true)
	nonDefaultItems := filterByDefault(items, false)
	require.Len(t, defaultItems, 1)
	require.Len(t, nonDefaultItems, 1)
	assert.Equal(t, "def-1", defaultItems[0].CredentialId)
	assert.Equal(t, "nd-1", nonDefaultItems[0].CredentialId)
}

func filterByDefault(items []*v1.CheckCredentialPolicyReplyItem, isDefault bool) []*v1.CheckCredentialPolicyReplyItem {
	var out []*v1.CheckCredentialPolicyReplyItem
	for _, item := range items {
		if item.IsDefault == isDefault {
			out = append(out, item)
		}
	}
	return out
}
