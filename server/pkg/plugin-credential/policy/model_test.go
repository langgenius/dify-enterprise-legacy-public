package policy

import (
	"context"
	"testing"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/plugin-manager/v1"
	"github.com/langgenius/dify-enterprise/pkg/data"
	dify_ent "github.com/langgenius/dify-enterprise/pkg/data/dify/ent"
	pc "github.com/langgenius/dify-enterprise/pkg/plugin-credential"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type stubProviderModelCredentialUsecase struct {
	byTenantID map[string][]*pc.ProviderModelCredential
}

func (s *stubProviderModelCredentialUsecase) List(_ context.Context, sel *pc.ProviderModelCredentialSelector) ([]*pc.ProviderModelCredential, error) {
	if sel.TenantID == nil {
		return nil, nil
	}
	return s.byTenantID[*sel.TenantID], nil
}
func (s *stubProviderModelCredentialUsecase) Get(_ context.Context, _ *pc.ProviderModelCredentialSelector) (*pc.ProviderModelCredential, error) {
	return nil, nil
}
func (s *stubProviderModelCredentialUsecase) ListPaginated(_ context.Context, _ *pc.ProviderModelCredentialSelector, _, _ int) ([]*pc.ProviderModelCredential, error) {
	return nil, nil
}
func (s *stubProviderModelCredentialUsecase) Create(_ context.Context, _ *pc.ProviderModelCredentialFields) (*pc.ProviderModelCredential, error) {
	return nil, nil
}
func (s *stubProviderModelCredentialUsecase) Update(_ context.Context, _ *pc.ProviderModelCredentialSelector, _ *pc.ProviderModelCredentialFields) error {
	return nil
}
func (s *stubProviderModelCredentialUsecase) Delete(_ context.Context, _ *pc.ProviderModelCredentialSelector) error {
	return nil
}
func (s *stubProviderModelCredentialUsecase) Count(_ context.Context, _ *pc.ProviderModelCredentialSelector) (int, error) {
	return 0, nil
}
func (s *stubProviderModelCredentialUsecase) Exists(_ context.Context, _ *pc.ProviderModelCredentialSelector) (bool, error) {
	return false, nil
}

type stubProviderModelUsecase struct {
	byCredentialIDIn map[string][]*pc.ProviderModel
}

func (s *stubProviderModelUsecase) List(_ context.Context, sel *pc.ProviderModelSelector) ([]*pc.ProviderModel, error) {
	if len(sel.CredentialIDIn) == 0 {
		return nil, nil
	}
	var out []*pc.ProviderModel
	for _, id := range sel.CredentialIDIn {
		out = append(out, s.byCredentialIDIn[id]...)
	}
	return out, nil
}
func (s *stubProviderModelUsecase) Get(_ context.Context, _ *pc.ProviderModelSelector) (*pc.ProviderModel, error) {
	return nil, nil
}
func (s *stubProviderModelUsecase) ListPaginated(_ context.Context, _ *pc.ProviderModelSelector, _, _ int) ([]*pc.ProviderModel, error) {
	return nil, nil
}
func (s *stubProviderModelUsecase) Create(_ context.Context, _ *pc.ProviderModelFields) (*pc.ProviderModel, error) {
	return nil, nil
}
func (s *stubProviderModelUsecase) Update(_ context.Context, _ *pc.ProviderModelSelector, _ *pc.ProviderModelFields) error {
	return nil
}
func (s *stubProviderModelUsecase) Delete(_ context.Context, _ *pc.ProviderModelSelector) error {
	return nil
}
func (s *stubProviderModelUsecase) Count(_ context.Context, _ *pc.ProviderModelSelector) (int, error) {
	return 0, nil
}
func (s *stubProviderModelUsecase) Exists(_ context.Context, _ *pc.ProviderModelSelector) (bool, error) {
	return false, nil
}

type stubDifyProviderCredentialRepo struct {
	byTenantID map[string][]*pc.DifyProviderCredential
}

func (s *stubDifyProviderCredentialRepo) ListWithoutPagination(_ context.Context, sel *pc.DifyProviderCredentialSelector) ([]*pc.DifyProviderCredential, error) {
	if sel.TenantID == nil {
		return nil, nil
	}
	return s.byTenantID[*sel.TenantID], nil
}
func (s *stubDifyProviderCredentialRepo) Get(_ context.Context, _ *pc.DifyProviderCredentialSelector) (*pc.DifyProviderCredential, error) {
	return nil, nil
}
func (s *stubDifyProviderCredentialRepo) List(_ context.Context, _ *pc.DifyProviderCredentialSelector, _, _ int) ([]*pc.DifyProviderCredential, error) {
	return nil, nil
}
func (s *stubDifyProviderCredentialRepo) Count(_ context.Context, _ *pc.DifyProviderCredentialSelector) (int, error) {
	return 0, nil
}
func (s *stubDifyProviderCredentialRepo) Exists(_ context.Context, _ *pc.DifyProviderCredentialSelector) (bool, error) {
	return false, nil
}
func (s *stubDifyProviderCredentialRepo) Create(_ context.Context, _ *pc.DifyProviderCredentialFields) (*pc.DifyProviderCredential, error) {
	return nil, nil
}
func (s *stubDifyProviderCredentialRepo) Update(_ context.Context, _ *pc.DifyProviderCredentialSelector, _ *pc.DifyProviderCredentialFields) error {
	return nil
}
func (s *stubDifyProviderCredentialRepo) Delete(_ context.Context, _ *pc.DifyProviderCredentialSelector) error {
	return nil
}
func (s *stubDifyProviderCredentialRepo) Begin(_ context.Context) (data.TransactionalRepository[pc.DifyProviderCredentialRepo], error) {
	return nil, nil
}
func (s *stubDifyProviderCredentialRepo) GetTx() data.Transaction { return nil }
func (s *stubDifyProviderCredentialRepo) Unwrap() pc.DifyProviderCredentialRepo { return s }
func (s *stubDifyProviderCredentialRepo) WithTx(_ context.Context, _ func(*dify_ent.Tx) error) error {
	return nil
}

type stubDifyProviderRepo struct {
	byCredentialIDIn map[string][]*pc.DifyProvider
}

func (s *stubDifyProviderRepo) ListWithoutPagination(_ context.Context, sel *pc.DifyProviderSelector) ([]*pc.DifyProvider, error) {
	var out []*pc.DifyProvider
	for _, id := range sel.CredentialIDIn {
		out = append(out, s.byCredentialIDIn[id]...)
	}
	return out, nil
}
func (s *stubDifyProviderRepo) Get(_ context.Context, _ *pc.DifyProviderSelector) (*pc.DifyProvider, error) {
	return nil, nil
}
func (s *stubDifyProviderRepo) Exists(_ context.Context, _ *pc.DifyProviderSelector) (bool, error) {
	return false, nil
}
func (s *stubDifyProviderRepo) Create(_ context.Context, _ *pc.DifyProviderFields) (*pc.DifyProvider, error) {
	return nil, nil
}
func (s *stubDifyProviderRepo) Update(_ context.Context, _ *pc.DifyProviderSelector, _ *pc.DifyProviderFields) error {
	return nil
}
func (s *stubDifyProviderRepo) Delete(_ context.Context, _ *pc.DifyProviderSelector) error {
	return nil
}
func (s *stubDifyProviderRepo) Begin(_ context.Context) (data.TransactionalRepository[pc.DifyProviderRepo], error) {
	return nil, nil
}
func (s *stubDifyProviderRepo) GetTx() data.Transaction { return nil }
func (s *stubDifyProviderRepo) Unwrap() pc.DifyProviderRepo { return s }

func makeModelManager(
	credUsecase pc.ProviderModelCredentialCommonUsecase,
	modelUsecase pc.ProviderModelCommonUsecase,
	credRepo pc.DifyProviderCredentialRepo,
	provRepo pc.DifyProviderRepo,
) *ModelManager {
	return &ModelManager{
		providerModelCredentialUsecase: credUsecase,
		providerModelUsecase:           modelUsecase,
		difyProviderCredentialRepo:     credRepo,
		difyProviderRepo:               provRepo,
	}
}

func TestModelManager_checkUsageItem_CustomerCredential(t *testing.T) {
	ws := makeWS("ws-0")
	cred := &pc.ProviderModelCredential{ID: "cred-1", TenantID: "ws-0", ProviderName: "openai", CredentialName: "My OpenAI"}
	model := &pc.ProviderModel{ID: "model-1", CredentialID: "cred-1", ProviderName: "openai", ModelName: "gpt-4"}

	mgr := makeModelManager(
		&stubProviderModelCredentialUsecase{byTenantID: map[string][]*pc.ProviderModelCredential{"ws-0": {cred}}},
		&stubProviderModelUsecase{byCredentialIDIn: map[string][]*pc.ProviderModel{"cred-1": {model}}},
		&stubDifyProviderCredentialRepo{byTenantID: nil},
		&stubDifyProviderRepo{byCredentialIDIn: nil},
	)

	items, err := mgr.checkUsageItem(context.Background(), ws, nil, nil, nil)
	require.NoError(t, err)
	require.Len(t, items, 1)
	assert.Equal(t, "cred-1", items[0].CredentialId)
	assert.Equal(t, "gpt-4", items[0].CustomerModelName)
	assert.Equal(t, v1.GeneralModel_GENERAL_MODEL_CUSTOMER, items[0].GeneralModel)
}

func TestModelManager_checkUsageItem_GeneralCredential(t *testing.T) {
	ws := makeWS("ws-0")
	generalCred := &pc.DifyProviderCredential{ID: "gcred-1", TenantID: "ws-0", ProviderName: "anthropic", CredentialName: "Anthropic"}
	provider := &pc.DifyProvider{ID: "prov-1", TenantID: "ws-0", ProviderName: "anthropic", CredentialID: "gcred-1"}

	mgr := makeModelManager(
		&stubProviderModelCredentialUsecase{byTenantID: nil},
		&stubProviderModelUsecase{byCredentialIDIn: nil},
		&stubDifyProviderCredentialRepo{byTenantID: map[string][]*pc.DifyProviderCredential{"ws-0": {generalCred}}},
		&stubDifyProviderRepo{byCredentialIDIn: map[string][]*pc.DifyProvider{"gcred-1": {provider}}},
	)

	items, err := mgr.checkUsageItem(context.Background(), ws, nil, nil, nil)
	require.NoError(t, err)
	require.Len(t, items, 1)
	assert.Equal(t, "gcred-1", items[0].CredentialId)
	assert.Equal(t, v1.GeneralModel_GENERAL_MODEL_GENERAL, items[0].GeneralModel)
}

func TestModelManager_checkUsageItem_BothCredentialTypes(t *testing.T) {
	ws := makeWS("ws-0")
	cred := &pc.ProviderModelCredential{ID: "cred-1", TenantID: "ws-0", ProviderName: "openai", CredentialName: "OpenAI"}
	model := &pc.ProviderModel{ID: "model-1", CredentialID: "cred-1", ProviderName: "openai", ModelName: "gpt-4"}
	generalCred := &pc.DifyProviderCredential{ID: "gcred-1", TenantID: "ws-0", ProviderName: "anthropic", CredentialName: "Anthropic"}
	provider := &pc.DifyProvider{ID: "prov-1", TenantID: "ws-0", ProviderName: "anthropic", CredentialID: "gcred-1"}

	mgr := makeModelManager(
		&stubProviderModelCredentialUsecase{byTenantID: map[string][]*pc.ProviderModelCredential{"ws-0": {cred}}},
		&stubProviderModelUsecase{byCredentialIDIn: map[string][]*pc.ProviderModel{"cred-1": {model}}},
		&stubDifyProviderCredentialRepo{byTenantID: map[string][]*pc.DifyProviderCredential{"ws-0": {generalCred}}},
		&stubDifyProviderRepo{byCredentialIDIn: map[string][]*pc.DifyProvider{"gcred-1": {provider}}},
	)

	items, err := mgr.checkUsageItem(context.Background(), ws, nil, nil, nil)
	require.NoError(t, err)
	assert.Len(t, items, 2, "should return 1 customer item + 1 general item")

	customerItems := filterByGeneralModel(items, v1.GeneralModel_GENERAL_MODEL_CUSTOMER)
	generalItems := filterByGeneralModel(items, v1.GeneralModel_GENERAL_MODEL_GENERAL)
	assert.Len(t, customerItems, 1)
	assert.Len(t, generalItems, 1)
}

func TestModelManager_checkUsageItem_EmptyReturnsNoResults(t *testing.T) {
	ws := makeWS("ws-0")
	mgr := makeModelManager(
		&stubProviderModelCredentialUsecase{byTenantID: nil},
		&stubProviderModelUsecase{byCredentialIDIn: nil},
		&stubDifyProviderCredentialRepo{byTenantID: nil},
		&stubDifyProviderRepo{byCredentialIDIn: nil},
	)

	items, err := mgr.checkUsageItem(context.Background(), ws, nil, nil, nil)
	require.NoError(t, err)
	assert.Empty(t, items)
}

func filterByGeneralModel(items []*v1.CheckCredentialPolicyReplyItem, model v1.GeneralModel) []*v1.CheckCredentialPolicyReplyItem {
	var out []*v1.CheckCredentialPolicyReplyItem
	for _, item := range items {
		if item.GeneralModel == model {
			out = append(out, item)
		}
	}
	return out
}
