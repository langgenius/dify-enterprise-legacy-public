package biz

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"time"

	kerrors "github.com/go-kratos/kratos/v3/errors"
	"github.com/google/uuid"
	adminapi "github.com/langgenius/dify-enterprise/pkg/apis/adminapi/v1"
	"github.com/langgenius/dify-enterprise/pkg/data"
	"github.com/langgenius/dify-enterprise/pkg/kms"
	"github.com/langgenius/dify-enterprise/pkg/plugin"
	"github.com/langgenius/dify-enterprise/pkg/util/redisutil"
)

const (
	createAndAssign = "create_and_assign"
	assignExisting  = "assign_existing"
	// Persist the target type in the operation so workers and idempotent
	// replays can distinguish the two APIs without depending on HTTP context.
	assignExistingTool = "assign_existing_tool"
	rotate             = "rotate"
	jobWorkers         = 4
	jobItemTimeout     = 45 * time.Second
	jobItemLease       = time.Minute
)

var (
	credentialJobKey          = regexp.MustCompile("^[A-Za-z0-9_.:-]{1,128}$")
	ErrCredentialJobNotFound  = kerrors.NotFound("MODEL_CREDENTIAL_JOB_NOT_FOUND", "model credential job not found")
	ErrCredentialJobConflict  = kerrors.Conflict("IDEMPOTENCY_KEY_CONFLICT", "idempotency key already identifies a different request")
	ErrCredentialJobQueueFull = kerrors.TooManyRequests("MODEL_CREDENTIAL_JOB_QUEUE_FULL", "credential job queue is at capacity, retry later")
)

type ModelCredentialJobRequest struct {
	Operation, PluginID, PluginVersion string
	Tool                               bool
	Items                              []ModelCredentialInput
}

func (job ModelCredentialJob) IsTool() bool { return job.Operation == assignExistingTool }

func (job ModelCredentialJob) PublicOperation() string {
	if job.IsTool() {
		return assignExisting
	}
	return job.Operation
}

type ModelCredentialInput struct {
	ItemRef, WorkspaceID              string
	Name, Scope, ModelType, ModelName string
	Credentials                       map[string]any
	Activate                          bool
	CredentialID, ExpectedRevision    string
}

type ModelCredentialActivator interface {
	Activate(ctx context.Context, workspaceID, provider, credentialID, modelType, modelName string) error
	Enabled() bool
}

type ModelCredentialJobs struct {
	store       ModelCredentialJobStore
	credentials *CredentialUsecase
	joins       *CredentialTenantJoinUsecase
	plugins     *plugin.PluginDeclarationUsecase
	activator   ModelCredentialActivator
	key         kms.KeyProvider
	hashKey     []byte
	redis       *redisutil.DifyRedis
	logger      *slog.Logger
}

func NewModelCredentialJobs(
	store ModelCredentialJobStore,
	credentials *CredentialUsecase,
	joins *CredentialTenantJoinUsecase,
	plugins *plugin.PluginDeclarationUsecase,
	activator ModelCredentialActivator,
	keys *kms.Providers,
	redis *redisutil.DifyRedis,
	config ModelCredentialJobConfig,
	logger *slog.Logger,
) *ModelCredentialJobs {
	return &ModelCredentialJobs{
		store: store, credentials: credentials, joins: joins, plugins: plugins,
		activator: activator, key: keys.Global, hashKey: []byte(config.IdempotencySecret),
		redis: redis, logger: logger,
	}
}

type ModelCredentialJobConfig struct {
	IdempotencySecret string
}

func ValidModelCredentialJobKey(key string) bool {
	return credentialJobKey.MatchString(key)
}

func (u *ModelCredentialJobs) Submit(ctx context.Context, key string, request ModelCredentialJobRequest) (ModelCredentialJob, error) {
	if !ValidModelCredentialJobKey(key) {
		return ModelCredentialJob{}, kerrors.BadRequest("INVALID_IDEMPOTENCY_KEY", "provide an Idempotency-Key of 1 to 128 ASCII letters, digits, or _ . : -")
	}
	if len(u.hashKey) == 0 {
		return ModelCredentialJob{}, kerrors.ServiceUnavailable("MODEL_CREDENTIAL_JOBS_UNAVAILABLE", "model credential jobs are unavailable")
	}
	supported := request.Operation == assignExisting ||
		(!request.Tool && (request.Operation == createAndAssign || request.Operation == rotate))
	if !supported || len(request.Items) == 0 || len(request.Items) > adminapi.MaxModelCredentialJobItems {
		return ModelCredentialJob{}, kerrors.BadRequest("INVALID_MODEL_CREDENTIAL_JOB", fmt.Sprintf("provide a supported operation and 1 to %d items", adminapi.MaxModelCredentialJobItems))
	}
	job := ModelCredentialJob{
		ID: uuid.New(), IdempotencyKey: key, Operation: request.Operation,
		PluginID: request.PluginID, PluginVersion: request.PluginVersion,
		Total: len(request.Items),
	}
	if request.Tool {
		job.Operation = assignExistingTool
	}
	items := make([]ModelCredentialJobItem, 0, job.Total)
	refs := make(map[string]bool, job.Total)
	hashes := make([]string, 0, job.Total)
	inputs := make([][]byte, 0, job.Total)
	totalBytes := 0
	for i, input := range request.Items {
		workspaceID, err := uuid.Parse(input.WorkspaceID)
		if err != nil || strings.TrimSpace(input.ItemRef) == "" || strings.ContainsRune(input.ItemRef, 0) || refs[input.ItemRef] {
			return ModelCredentialJob{}, kerrors.BadRequest("INVALID_MODEL_CREDENTIAL_JOB_ITEM", "each item needs a valid workspace ID and a unique item_ref")
		}
		input.WorkspaceID = workspaceID.String()
		refs[input.ItemRef] = true
		if id, err := uuid.Parse(input.CredentialID); err == nil {
			input.CredentialID = id.String()
		}
		if request.Operation == assignExisting {
			if failed := validateCredentialJobInput(job, input); failed != nil {
				return ModelCredentialJob{}, kerrors.BadRequest(failed.code, "assign_existing requires a credential_id and accepts only item_ref, workspace_id, credential_id and activate")
			}
		} else if input.Credentials == nil {
			return ModelCredentialJob{}, kerrors.BadRequest("EMPTY_CREDENTIALS", "credentials are required for creation and rotation")
		}
		raw, err := json.Marshal(input)
		if err != nil || len(raw) > 32*1024 {
			return ModelCredentialJob{}, kerrors.BadRequest("INVALID_MODEL_CREDENTIAL_JOB_ITEM", "each item must fit in 32 KiB")
		}
		totalBytes += len(raw)
		if totalBytes > adminapi.MaxModelCredentialJobBodyBytes {
			return ModelCredentialJob{}, adminapi.ModelCredentialJobBodyTooLarge()
		}
		inputs = append(inputs, raw)
		operationID := uuid.NewSHA1(uuid.NameSpaceOID, []byte(strings.Join(
			[]string{"model-credential-job", job.Operation, input.WorkspaceID, job.PluginID, input.CredentialID, input.ItemRef}, "\x00",
		)))
		payloadHash := u.fingerprint(job.Operation, job.PluginID, job.PluginVersion, string(raw))
		hashes = append(hashes, payloadHash)
		items = append(items, ModelCredentialJobItem{
			ID: uuid.New(), JobID: job.ID, OperationID: operationID, WorkspaceID: workspaceID,
			Ordinal: i + 1, ItemRef: input.ItemRef, PayloadHash: payloadHash,
		})
	}
	job.RequestHash = u.fingerprint(hashes...)
	existing, err := u.store.CheckAdmission(ctx, key, job.Total)
	if err != nil {
		return ModelCredentialJob{}, credentialJobSubmissionError(err)
	}
	if existing == nil {
		for i, raw := range inputs {
			encrypted, err := u.key.Encrypt(ctx, "", string(raw))
			if err != nil || encrypted == "" {
				return ModelCredentialJob{}, kerrors.ServiceUnavailable("MODEL_CREDENTIAL_ENCRYPTION_UNAVAILABLE", "unable to securely queue model credentials")
			}
			items[i].EncryptedInput = encrypted
		}
		stored, err := u.store.Submit(ctx, job, items)
		if err != nil {
			return ModelCredentialJob{}, credentialJobSubmissionError(err)
		}
		existing = &stored
	}
	if !hmac.Equal([]byte(existing.RequestHash), []byte(job.RequestHash)) {
		return ModelCredentialJob{}, ErrCredentialJobConflict
	}
	return *existing, nil
}

func credentialJobSubmissionError(err error) error {
	if errors.Is(err, ErrCredentialJobQueueFull) {
		return ErrCredentialJobQueueFull
	}
	return kerrors.ServiceUnavailable("MODEL_CREDENTIAL_JOBS_UNAVAILABLE", "unable to queue model credential job")
}

func (u *ModelCredentialJobs) fingerprint(values ...string) string {
	h := hmac.New(sha256.New, u.hashKey)
	// Length-prefix each value so the boundaries cannot collide.
	_ = json.NewEncoder(h).Encode(values)
	return hex.EncodeToString(h.Sum(nil))
}

func (u *ModelCredentialJobs) Status(ctx context.Context, id uuid.UUID, itemStatus string, cursor, limit int) (ModelCredentialJob, map[string]int, []ModelCredentialJobItem, error) {
	job, err := u.store.Job(ctx, id)
	if err != nil {
		return job, nil, nil, err
	}
	counts, err := u.store.Counts(ctx, id)
	if err != nil {
		return job, nil, nil, err
	}
	items, err := u.store.Items(ctx, id, itemStatus, cursor, limit)
	return job, counts, items, err
}

func (u *ModelCredentialJobs) ListEnterpriseCredentials(ctx context.Context, filter EnterpriseCredentialFilter) ([]EnterpriseCredentialSummary, error) {
	return u.store.ListEnterpriseCredentials(ctx, filter)
}

func (u *ModelCredentialJobs) Allocations(ctx context.Context, workspaceID uuid.UUID, pluginID string, cursor uuid.UUID, limit int) ([]ModelCredentialAllocation, error) {
	active, err := u.credentials.workspaceUsecase.IsActive(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	if !active {
		return nil, kerrors.NotFound("WORKSPACE_NOT_FOUND", "workspace is unavailable")
	}
	return u.store.Allocations(ctx, workspaceID, pluginID, cursor, limit)
}

func (u *ModelCredentialJobs) Run(ctx context.Context) {
	for range jobWorkers {
		go u.runWorker(ctx)
	}
}

func (u *ModelCredentialJobs) runWorker(ctx context.Context) {
	for ctx.Err() == nil {
		item, err := u.store.Claim(ctx, time.Now().UTC(), jobItemLease)
		if err != nil {
			u.logger.WarnContext(ctx, "could not claim a model credential job item")
		}
		if item == nil || err != nil {
			timer := time.NewTimer(time.Second)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
			continue
		}
		u.processItem(ctx, item)
	}
}

func (u *ModelCredentialJobs) processItem(ctx context.Context, item *ModelCredentialJobItem) {
	run, cancel := context.WithTimeout(ctx, jobItemTimeout)
	defer cancel()

	result := u.runItem(run, item)
	// Keep the lease alive on shutdown so another worker can safely pick up the item.
	if ctx.Err() != nil {
		return
	}
	item.Status = credentialJobSucceeded
	item.ErrorCode = ""
	item.Retryable = false
	if result != nil {
		item.Status = credentialJobFailed
		item.ErrorCode = result.code
		item.Retryable = result.retryable
		if result.code != "WORKSPACE_BUSY" && result.code != "CREDENTIAL_BUSY" {
			item.Attempts++
		}
		if result.retryable && item.Attempts < MaxModelCredentialJobAttempts {
			item.Status = credentialJobQueued
			item.NextRun = time.Now().UTC().Add(time.Duration(item.Attempts+1) * 2 * time.Second)
		}
		u.logger.InfoContext(ctx, "model credential job item deferred or failed",
			"job_id", item.JobID, "workspace_id", item.WorkspaceID, "stage", item.Stage,
			"status", item.Status, "error_code", item.ErrorCode)
	}
	finish, stop := context.WithTimeout(ctx, 5*time.Second)
	defer stop()
	if err := u.store.Finish(finish, *item); err != nil {
		u.logger.WarnContext(ctx, "could not save a model credential job item result", "job_id", item.JobID, "item_id", item.ID)
	}
}

type credentialItemFailure struct {
	code      string
	retryable bool
}

func failCredentialItem(code string, retryable bool) *credentialItemFailure {
	return &credentialItemFailure{code: code, retryable: retryable}
}

func (u *ModelCredentialJobs) runItem(ctx context.Context, item *ModelCredentialJobItem) *credentialItemFailure {
	// A workspace can have several pending items across jobs or replicas.
	// Serialize validation, projection, and activation while the item is leased.
	lock := u.redis.NewDistributedLock("admin:model-credential-job:"+item.WorkspaceID.String(), jobItemLease)
	if err := lock.Lock(ctx); err != nil {
		if errors.Is(err, redisutil.ErrorLockAlreadyExists) {
			return failCredentialItem("WORKSPACE_BUSY", true)
		}
		return failCredentialItem("WORKSPACE_LOCK_UNAVAILABLE", true)
	}
	defer func() {
		release, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
		defer cancel()
		_ = lock.Unlock(release)
	}()

	item.Stage = "validate"
	job, err := u.store.Job(ctx, item.JobID)
	if err != nil {
		return failCredentialItem("JOB_UNAVAILABLE", true)
	}
	if _, err := base64.StdEncoding.DecodeString(item.EncryptedInput); err != nil || item.EncryptedInput == "" {
		return failCredentialItem("CREDENTIAL_INPUT_UNAVAILABLE", false)
	}
	plaintext, err := u.key.Decrypt(ctx, "", item.EncryptedInput)
	var input ModelCredentialInput
	if err != nil || json.Unmarshal([]byte(plaintext), &input) != nil || input.WorkspaceID != item.WorkspaceID.String() {
		return failCredentialItem("CREDENTIAL_INPUT_UNAVAILABLE", true)
	}
	if failed := validateCredentialJobInput(job, input); failed != nil {
		return failed
	}
	if input.Activate && !job.IsTool() && (u.activator == nil || !u.activator.Enabled()) {
		return failCredentialItem("ACTIVATION_UNAVAILABLE", true)
	}

	workspaceID := item.WorkspaceID
	ws, err := u.credentials.workspaceUsecase.Get(ctx, workspaceID.String())
	if data.IsNotFound(err) {
		return failCredentialItem("WORKSPACE_NOT_FOUND", false)
	}
	if err != nil {
		return failCredentialItem("WORKSPACE_LOOKUP_UNAVAILABLE", true)
	}
	if !ws.IsActive() {
		return failCredentialItem("WORKSPACE_NOT_FOUND", false)
	}

	getInstalled := u.plugins.GetInstalledModelIdentifiersForTenant
	kind := "MODEL"
	if job.IsTool() {
		getInstalled = u.plugins.GetInstalledToolIdentifiersForTenant
		kind = "TOOL"
	}
	installed, err := getInstalled(ctx, workspaceID, job.PluginID)
	if err != nil {
		return failCredentialItem(kind+"_PLUGIN_LOOKUP_UNAVAILABLE", true)
	}
	prefix := job.PluginID + ":" + job.PluginVersion + "@"
	if !slices.ContainsFunc(installed, func(identifier string) bool { return strings.HasPrefix(identifier, prefix) }) {
		return failCredentialItem(kind+"_PLUGIN_VERSION_NOT_INSTALLED", true)
	}
	switch job.Operation {
	case assignExisting, assignExistingTool:
		return u.assignExisting(ctx, job, item, input, ws)
	case rotate:
		unlock, failed := u.lockCredential(ctx, input.CredentialID)
		if failed != nil {
			return failed
		}
		defer unlock()
		return u.rotateCredential(ctx, job, item, input)
	case createAndAssign:
		return u.createAndAssign(ctx, job, item, input)
	default:
		return failCredentialItem("INVALID_CREDENTIAL_OPERATION", false)
	}
}
