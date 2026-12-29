package biz

import (
	"context"
	"encoding/base64"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"
	adminapi "github.com/langgenius/dify-enterprise/pkg/apis/adminapi/v1"
	"github.com/langgenius/dify-enterprise/pkg/kms"
	"github.com/stretchr/testify/require"
)

type capturedModelCredentialJobStore struct {
	ModelCredentialJobStore
	job   ModelCredentialJob
	items []ModelCredentialJobItem
	full  bool
}

func (s *capturedModelCredentialJobStore) CheckAdmission(_ context.Context, key string, _ int) (*ModelCredentialJob, error) {
	if s.job.ID != uuid.Nil && s.job.IdempotencyKey == key {
		return &s.job, nil
	}
	if s.full {
		return nil, ErrCredentialJobQueueFull
	}
	return nil, nil
}

func (s *capturedModelCredentialJobStore) Submit(_ context.Context, job ModelCredentialJob, items []ModelCredentialJobItem) (ModelCredentialJob, error) {
	if s.job.ID == uuid.Nil {
		s.job, s.items = job, items
	}
	return s.job, nil
}

type itemTestKeyProvider struct {
	kms.KeyProvider
	onEncrypt func()
}

func (p itemTestKeyProvider) Encrypt(context.Context, string, string) (string, error) {
	if p.onEncrypt != nil {
		p.onEncrypt()
	}
	return base64.StdEncoding.EncodeToString([]byte("sealed")), nil
}

func TestModelCredentialJobs_SubmitIdempotencyAndEncryptedInput(t *testing.T) {
	store := &capturedModelCredentialJobStore{}
	usecase := &ModelCredentialJobs{store: store, key: itemTestKeyProvider{}, hashKey: []byte("test-hmac-key")}
	request := ModelCredentialJobRequest{
		Operation: createAndAssign, PluginID: "school/model", PluginVersion: "1.2.3",
		Items: []ModelCredentialInput{{
			ItemRef: "student-42", Scope: "provider", WorkspaceID: uuid.NewString(),
			Credentials: map[string]any{"api_key": "example-secret"},
		}},
	}

	first, err := usecase.Submit(t.Context(), "request-1", request)
	require.NoError(t, err)
	require.Len(t, store.items, 1)
	require.NotContains(t, store.items[0].EncryptedInput, "example-secret")
	require.NotContains(t, store.items[0].PayloadHash, "example-secret")

	replay, err := usecase.Submit(t.Context(), "request-1", request)
	require.NoError(t, err)
	require.Equal(t, first.ID, replay.ID)

	request.Items[0].Credentials["api_key"] = "replacement-secret"
	_, err = usecase.Submit(t.Context(), "request-1", request)
	require.ErrorIs(t, err, ErrCredentialJobConflict)
}

func TestModelCredentialJobs_LargeSubmissionAndReplayAtCapacity(t *testing.T) {
	store := &capturedModelCredentialJobStore{}
	encrypted := 0
	usecase := &ModelCredentialJobs{
		store: store, key: itemTestKeyProvider{onEncrypt: func() { encrypted++ }}, hashKey: []byte("test-hmac-key"),
	}
	request := ModelCredentialJobRequest{Operation: rotate, PluginID: "school/model", PluginVersion: "1.2.3"}
	for i := range adminapi.MaxModelCredentialJobItems {
		request.Items = append(request.Items, ModelCredentialInput{
			ItemRef: fmt.Sprintf("student-%d", i), WorkspaceID: uuid.NewString(),
			Credentials: map[string]any{"api_key": "test-value"},
		})
	}
	job, err := usecase.Submit(t.Context(), "large", request)
	require.NoError(t, err)
	require.Len(t, store.items, 500)
	require.Equal(t, 500, encrypted)

	store.full = true
	replayed, err := usecase.Submit(t.Context(), "large", request)
	require.NoError(t, err)
	require.Equal(t, job.ID, replayed.ID)
	request.Items[0].Credentials = map[string]any{"api_key": "changed-test-value"}
	_, err = usecase.Submit(t.Context(), "large", request)
	require.ErrorIs(t, err, ErrCredentialJobConflict)
	_, err = usecase.Submit(t.Context(), "another", request)
	require.ErrorIs(t, err, ErrCredentialJobQueueFull)
	require.Equal(t, 500, encrypted, "replay and queue rejection do not re-encrypt items")

	request.Items = append(request.Items, request.Items[0])
	_, err = usecase.Submit(t.Context(), "another", request)
	require.ErrorContains(t, err, "1 to 500 items")
}

func TestModelCredentialJobs_RejectsTotalPayloadBeforeEncryption(t *testing.T) {
	store := &capturedModelCredentialJobStore{}
	usecase := &ModelCredentialJobs{
		store: store, key: itemTestKeyProvider{onEncrypt: func() { t.Error("oversized job reached encryption") }},
		hashKey: []byte("test-hmac-key"),
	}
	request := ModelCredentialJobRequest{Operation: createAndAssign, PluginID: "school/model", PluginVersion: "1.2.3"}
	for i := range 90 {
		request.Items = append(request.Items, ModelCredentialInput{
			ItemRef: fmt.Sprintf("student-%d", i), WorkspaceID: uuid.NewString(),
			Credentials: map[string]any{"api_key": strings.Repeat("x", 12<<10)},
		})
	}
	_, err := usecase.Submit(t.Context(), "oversized", request)
	require.ErrorIs(t, err, adminapi.ModelCredentialJobBodyTooLarge())
	require.Equal(t, uuid.Nil, store.job.ID)
}

func TestModelCredentialJob_RejectsRotationActivationAndScopeChanges(t *testing.T) {
	valid := ModelCredentialInput{
		CredentialID: uuid.NewString(), ExpectedRevision: "2026-01-01T00:00:00Z",
		Credentials: map[string]any{"api_key": "example-secret"},
	}
	job := ModelCredentialJob{Operation: rotate}
	require.Nil(t, validateCredentialJobInput(job, valid))
	input := valid
	input.Activate = true
	require.Equal(t, "INVALID_ROTATION_INPUT", validateCredentialJobInput(job, input).code)
	input = valid
	input.ModelName = "different-model"
	require.Equal(t, "INVALID_ROTATION_INPUT", validateCredentialJobInput(job, input).code)
}
