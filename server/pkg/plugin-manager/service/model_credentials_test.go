package service

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	nethttp "net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	khttp "github.com/go-kratos/kratos/v3/transport/http"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/structpb"

	adminapi "github.com/langgenius/dify-enterprise/pkg/apis/adminapi/v1"
	difydata "github.com/langgenius/dify-enterprise/pkg/data"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/modelcredentialjobitem"
	"github.com/langgenius/dify-enterprise/pkg/kms"
	"github.com/langgenius/dify-enterprise/pkg/plugin-manager/biz"
	"github.com/langgenius/dify-enterprise/pkg/plugin-manager/data"
	"github.com/langgenius/dify-enterprise/test/testdb"
)

type testBatchKeyProvider struct {
	kms.KeyProvider
}

func (testBatchKeyProvider) Encrypt(context.Context, string, string) (string, error) {
	return "encrypted-fixture", nil
}

type delayedCredentialJobResponse struct {
	*ModelCredentialService
	delayed  atomic.Bool
	accepted chan string
}

func (s *delayedCredentialJobResponse) SubmitModelCredentialJob(ctx context.Context, req *adminapi.SubmitModelCredentialJobReq) (*adminapi.SubmitModelCredentialJobReply, error) {
	reply, err := s.ModelCredentialService.SubmitModelCredentialJob(ctx, req)
	if err == nil && s.delayed.CompareAndSwap(false, true) {
		s.accepted <- reply.JobId
		<-ctx.Done()
		return nil, ctx.Err()
	}
	return reply, err
}

func newCredentialJobTestService(t *testing.T) (*ModelCredentialService, *ent.Client) {
	t.Helper()
	client, err := difydata.NewEnterpriseClientWithMigrateForTest(testdb.New(t))
	require.NoError(t, err)
	db := (*ent.Client)(client)
	t.Cleanup(func() { require.NoError(t, db.Close()) })

	store := data.NewModelCredentialJobStore(db, nil)
	jobs := biz.NewModelCredentialJobs(
		store, nil, nil, nil, nil, &kms.Providers{Global: testBatchKeyProvider{}}, nil,
		biz.ModelCredentialJobConfig{IdempotencySecret: "synthetic-test-only"},
		slog.New(slog.NewTextHandler(io.Discard, nil)),
	)
	return NewModelCredentialService(jobs), db
}

func TestLargeCredentialJobSurvivesLostResponseAndPaginates(t *testing.T) {
	credentialService, db := newCredentialJobTestService(t)
	service := &delayedCredentialJobResponse{ModelCredentialService: credentialService, accepted: make(chan string, 1)}
	server := khttp.NewServer(khttp.RequestDecoder(adminapi.DecodeRequestWithCredentialJobLimit))
	adminapi.RegisterModelCredentialServiceHTTPServer(server, service)
	endpoint := httptest.NewServer(server)
	defer endpoint.Close()

	credential, err := structpb.NewStruct(map[string]any{"api_key": "fixture-key"})
	require.NoError(t, err)
	payload := &adminapi.SubmitModelCredentialJobReq{Operation: "rotate", PluginId: "school/model", PluginVersion: "1.2.3"}
	for i := range 500 {
		payload.Items = append(payload.Items, &adminapi.ModelCredentialJobInput{
			ItemRef: fmt.Sprintf("item-%03d", i+1), WorkspaceId: uuid.NewString(),
			CredentialId: uuid.NewString(), ExpectedRevision: "2026-12-18T00:00:00Z", Credentials: credential,
		})
	}
	body, err := json.Marshal(payload)
	require.NoError(t, err)
	base := endpoint.URL + "/admin-api/v1/model-credential-jobs"
	client := &nethttp.Client{Timeout: 10 * time.Second}
	submit := func(ctx context.Context) (*nethttp.Response, error) {
		req, err := nethttp.NewRequestWithContext(ctx, nethttp.MethodPost, base, bytes.NewReader(body))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", "large-response-timeout")
		return client.Do(req)
	}

	clientContext, cancel := context.WithCancelCause(t.Context())
	defer cancel(nil)
	responseError := make(chan error, 1)
	go func() {
		response, err := submit(clientContext)
		if response != nil {
			_ = response.Body.Close()
		}
		responseError <- err
	}()
	var accepted string
	select {
	case accepted = <-service.accepted:
	case err := <-responseError:
		t.Fatalf("request ended before committing: %v", err)
	case <-time.After(10 * time.Second):
		t.Fatal("batch was not accepted")
	}
	// Expire the client only after the server has committed the job.
	cancel(context.DeadlineExceeded)
	require.ErrorIs(t, <-responseError, context.DeadlineExceeded)

	response, err := submit(t.Context())
	require.NoError(t, err)
	defer response.Body.Close()
	require.Equal(t, nethttp.StatusOK, response.StatusCode)
	var replay adminapi.SubmitModelCredentialJobReply
	require.NoError(t, json.NewDecoder(response.Body).Decode(&replay))
	require.Equal(t, accepted, replay.JobId)
	require.Equal(t, 1, db.ModelCredentialJob.Query().CountX(t.Context()))
	require.Equal(t, 500, db.ModelCredentialJobItem.Query().CountX(t.Context()))

	paginate := func(status string, firstOrdinal, lastOrdinal int) {
		t.Helper()
		cursor := ""
		for first := firstOrdinal; first <= lastOrdinal; first += 100 {
			query := url.Values{"limit": {"100"}}
			if cursor != "" {
				query.Set("cursor", cursor)
			}
			if status != "" {
				query.Set("item_status", status)
			}
			response, err := client.Get(base + "/" + accepted + "?" + query.Encode())
			require.NoError(t, err)
			require.Equal(t, nethttp.StatusOK, response.StatusCode)
			var page adminapi.GetModelCredentialJobReply
			err = json.NewDecoder(response.Body).Decode(&page)
			_ = response.Body.Close()
			require.NoError(t, err)
			require.EqualValues(t, 500, page.Total)
			last := min(first+99, lastOrdinal)
			require.Len(t, page.Items, last-first+1)
			for i, row := range page.Items {
				require.Equal(t, fmt.Sprintf("item-%03d", first+i), row.ItemRef)
			}
			cursor = page.NextCursor
			if last < lastOrdinal {
				require.Equal(t, strconv.Itoa(last), cursor)
			} else {
				require.Empty(t, cursor)
			}
		}
	}
	paginate("", 1, 500)
	_, err = db.ModelCredentialJobItem.Update().Where(modelcredentialjobitem.OrdinalGT(200)).SetStatus("failed").Save(t.Context())
	require.NoError(t, err)
	paginate("failed", 201, 500)
}
