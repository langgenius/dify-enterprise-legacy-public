package biz

import (
	"context"
	"crypto/hmac"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	v1 "github.com/langgenius/dify-enterprise/pkg/apis/plugin-manager/v1"
	pc "github.com/langgenius/dify-enterprise/pkg/plugin-credential"
	credential "github.com/langgenius/dify-enterprise/pkg/plugin-credential/credential"
	pcerrors "github.com/langgenius/dify-enterprise/pkg/plugin-credential/errors"
	"github.com/langgenius/dify-enterprise/pkg/plugin-credential/handler"
	"github.com/langgenius/dify-plugin-daemon/pkg/entities/plugin_entities"
)

func validateCredentialJobInput(job ModelCredentialJob, input ModelCredentialInput) *credentialItemFailure {
	if job.Operation == assignExisting || job.IsTool() {
		id, err := uuid.Parse(input.CredentialID)
		if err != nil || id == uuid.Nil || input.Credentials != nil || input.ExpectedRevision != "" ||
			input.Name != "" || input.Scope != "" || input.ModelType != "" || input.ModelName != "" {
			return failCredentialItem("INVALID_ASSIGNMENT_INPUT", false)
		}
		return nil
	}
	if len(input.Credentials) == 0 {
		return failCredentialItem("EMPTY_CREDENTIALS", false)
	}
	if job.Operation == rotate {
		if _, err := time.Parse(time.RFC3339Nano, input.ExpectedRevision); err != nil ||
			input.CredentialID == "" || input.Activate || input.Scope != "" ||
			input.Name != "" || input.ModelType != "" || input.ModelName != "" {
			return failCredentialItem("INVALID_ROTATION_INPUT", false)
		}
		return nil
	}

	if input.CredentialID != "" || input.ExpectedRevision != "" {
		return failCredentialItem("INVALID_CREATE_INPUT", false)
	}
	switch input.Scope {
	case "provider":
		if input.ModelType == "" && input.ModelName == "" {
			return nil
		}
	case "model":
		if pc.IsValidModelType(pc.NormalizeModelType(pc.ModelType(input.ModelType))) && strings.TrimSpace(input.ModelName) != "" {
			return nil
		}
	}
	return failCredentialItem("INVALID_CREDENTIAL_SCOPE", false)
}

func (u *ModelCredentialJobs) createAndAssign(ctx context.Context, job ModelCredentialJob, item *ModelCredentialJobItem, input ModelCredentialInput) *credentialItemFailure {
	item.Stage = "create"
	credentialID := item.OperationID.String()
	current, err := u.credentials.credentialRepo.Get(ctx, credentialID)
	if errors.Is(err, credential.ErrCredentialNotFound) {
		name := strings.TrimSpace(input.Name)
		if name == "" {
			name = "Model credential " + credentialID
		}
		desired := &pc.Credential{
			ID: credentialID, PluginID: job.PluginID, PluginVersion: job.PluginVersion,
			DisplayName: name, PluginArgs: input.Credentials, ProvisioningHash: item.PayloadHash,
			Type: v1.CredentialType_CREDENTIAL_TYPE_MODEL, GeneralModel: v1.GeneralModel_GENERAL_MODEL_GENERAL,
			ValidationTenantID: item.WorkspaceID.String(),
		}
		if input.Scope == "model" {
			desired.GeneralModel = v1.GeneralModel_GENERAL_MODEL_CUSTOMER
			desired.CustomerModelName = input.ModelName
			desired.CustomerModelType = plugin_entities.ModelType(pc.NormalizeModelType(pc.ModelType(input.ModelType)))
		} else {
			// Match the empty object stored by the Dashboard for provider credentials.
			desired.CustomModelArgs = map[string]any{}
		}
		if _, failed := u.checkedHandler(ctx, desired); failed != nil {
			item.Stage = "validate"
			return failed
		}
		current, err = u.credentials.CreateCredential(ctx, desired)
	}
	if err != nil {
		return credentialWriteFailure(err, "CREDENTIAL_CREATE_FAILED")
	}
	if !hmac.Equal([]byte(current.ProvisioningHash), []byte(item.PayloadHash)) {
		return failCredentialItem("ITEM_REF_CONFLICT", false)
	}
	item.CredentialID = current.ID
	item.Revision = current.UpdatedAt.UTC().Format(time.RFC3339Nano)

	item.Stage = "assign"
	join, failed := u.ensureJobJoin(ctx, current, item.WorkspaceID.String(), false)
	if failed != nil {
		return failed
	}
	return u.syncAndActivate(ctx, current, join, item, input.Activate, "")
}

func (u *ModelCredentialJobs) syncAndActivate(ctx context.Context, current *pc.Credential, join *pc.CredentialTenantJoin, item *ModelCredentialJobItem, activate bool, toolProvider string) *credentialItemFailure {
	if failed := u.syncAssignment(ctx, current, join, toolProvider); failed != nil {
		return failed
	}
	if !activate {
		return nil
	}
	item.Stage = "activate"
	if toolProvider != "" {
		tool := u.credentials.handlerRegistry.GetToolHandler()
		if err := tool.SetDefaultInWorkspace(ctx, join.AllocatedTenant, toolProvider, join.DifyCredentialId); err != nil {
			return failCredentialItem("ACTIVATION_FAILED", true)
		}
		return nil
	}
	target, err := u.credentials.handlerRegistry.GetHandler(current)
	if err != nil {
		return failCredentialItem("MODEL_CREDENTIAL_UNSUPPORTED", false)
	}
	provider, err := target.GetProvider(ctx, current)
	if err != nil {
		return failCredentialItem("MODEL_PLUGIN_LOOKUP_UNAVAILABLE", true)
	}
	if err := u.activator.Activate(ctx, join.AllocatedTenant, current.PluginID+"/"+provider, join.DifyCredentialId,
		string(current.CustomerModelType), current.CustomerModelName); err != nil {
		return failCredentialItem("ACTIVATION_FAILED", true)
	}
	return nil
}

func (u *ModelCredentialJobs) ensureJobJoin(ctx context.Context, current *pc.Credential, workspaceID string, reuse bool) (*pc.CredentialTenantJoin, *credentialItemFailure) {
	repo := u.credentials.credentialTenantJoinRepo
	var joins []*pc.CredentialTenantJoin
	var err error
	if reuse {
		// A shared credential may be allocated to thousands of other spaces.
		joins, err = repo.ListByCredentialIDsAndTenantIDs(ctx, []string{current.ID}, []string{workspaceID})
	} else {
		joins, err = repo.GetByCredentialId(ctx, current.ID)
	}
	if err != nil {
		return nil, failCredentialItem("CREDENTIAL_ALLOCATION_UNAVAILABLE", true)
	}
	if (!reuse && current.IsAllTenant) || len(joins) > 1 || (len(joins) == 1 && joins[0].AllocatedTenant != workspaceID) {
		return nil, failCredentialItem("CREDENTIAL_WORKSPACE_MISMATCH", false)
	}
	var join *pc.CredentialTenantJoin
	if len(joins) == 0 {
		join, err = repo.Create(ctx, &pc.CredentialTenantJoin{
			CredentialID: current.ID, AllocatedTenant: workspaceID, DisplayName: current.DisplayName,
		})
		if err != nil {
			return nil, failCredentialItem("CREDENTIAL_ALLOCATION_FAILED", true)
		}
	} else {
		join = joins[0]
	}
	return join, nil
}

func (u *ModelCredentialJobs) syncAssignment(ctx context.Context, current *pc.Credential, join *pc.CredentialTenantJoin, toolProvider string) *credentialItemFailure {
	if join.DifyCredentialId != "" {
		var exists bool
		var err error
		if toolProvider != "" {
			exists, err = u.store.ToolProjectionExists(ctx, join.AllocatedTenant, join.DifyCredentialId, toolProvider)
		} else {
			exists, err = u.store.ProjectionExists(ctx, join.AllocatedTenant, join.DifyCredentialId,
				current.GeneralModel == v1.GeneralModel_GENERAL_MODEL_CUSTOMER)
		}
		if err != nil {
			return failCredentialItem("CREDENTIAL_SYNC_FAILED", true)
		}
		if exists {
			return nil
		}
		if toolProvider != "" {
			// A stale link may point at an OAuth row. Never replace or adopt it.
			return failCredentialItem("TOOL_CREDENTIAL_PROJECTION_MISMATCH", false)
		}
	}
	// Credentials originally created in the dashboard have no provisioning
	// hash. Give them the same retry-safe IDs and opt-in activation semantics.
	join.UseStableProjectionID = true
	difyID, err := u.joins.syncHelper.SyncToWorkspace(ctx, current, join)
	if err != nil || difyID == "" {
		return failCredentialItem("CREDENTIAL_SYNC_FAILED", true)
	}
	if err := u.credentials.credentialTenantJoinRepo.UpdateDifyCredentialId(ctx, join.ID, difyID); err != nil {
		return failCredentialItem("CREDENTIAL_SYNC_FAILED", true)
	}
	join.DifyCredentialId = difyID
	return nil
}

func (u *ModelCredentialJobs) rotateCredential(ctx context.Context, job ModelCredentialJob, item *ModelCredentialJobItem, input ModelCredentialInput) *credentialItemFailure {
	current, err := u.credentials.credentialRepo.Get(ctx, input.CredentialID)
	if errors.Is(err, credential.ErrCredentialNotFound) {
		return failCredentialItem("CREDENTIAL_NOT_FOUND", false)
	}
	if err != nil {
		return failCredentialItem("CREDENTIAL_LOOKUP_UNAVAILABLE", true)
	}
	if current.Type != v1.CredentialType_CREDENTIAL_TYPE_MODEL ||
		current.PluginID != job.PluginID || current.PluginVersion != job.PluginVersion {
		return failCredentialItem("CREDENTIAL_WORKSPACE_MISMATCH", false)
	}
	if current.IsAllTenant {
		return failCredentialItem("SHARED_CREDENTIAL_ROTATION_NOT_SUPPORTED", false)
	}
	joins, err := u.credentials.credentialTenantJoinRepo.GetByCredentialId(ctx, current.ID)
	if err != nil {
		return failCredentialItem("CREDENTIAL_ALLOCATION_UNAVAILABLE", true)
	}
	if len(joins) > 1 {
		return failCredentialItem("SHARED_CREDENTIAL_ROTATION_NOT_SUPPORTED", false)
	}
	if len(joins) != 1 || joins[0].AllocatedTenant != item.WorkspaceID.String() || joins[0].DifyCredentialId == "" {
		return failCredentialItem("CREDENTIAL_WORKSPACE_MISMATCH", false)
	}

	exists, err := u.store.ProjectionExists(ctx, item.WorkspaceID.String(), joins[0].DifyCredentialId,
		current.GeneralModel == v1.GeneralModel_GENERAL_MODEL_CUSTOMER)
	if err != nil {
		return failCredentialItem("CREDENTIAL_LOOKUP_UNAVAILABLE", true)
	}
	if !exists {
		return failCredentialItem("CREDENTIAL_PROJECTION_MISSING", true)
	}

	item.CredentialID = current.ID
	item.Stage = "rotate"
	operationID := item.OperationID.String()
	if current.LastRotationOperation == operationID {
		if !hmac.Equal([]byte(current.LastRotationHash), []byte(item.PayloadHash)) {
			return failCredentialItem("ITEM_REF_CONFLICT", false)
		}
	} else {
		expected, _ := time.Parse(time.RFC3339Nano, input.ExpectedRevision)
		if !current.UpdatedAt.Equal(expected) {
			return failCredentialItem("CREDENTIAL_REVISION_CONFLICT", false)
		}
		desired := *current
		desired.PluginArgs = input.Credentials
		desired.ExpectedRevision = &expected
		desired.LastRotationOperation = operationID
		desired.LastRotationHash = item.PayloadHash
		desired.ValidationTenantID = item.WorkspaceID.String()
		target, failed := u.checkedHandler(ctx, &desired)
		if failed != nil {
			item.Stage = "validate"
			return failed
		}
		if err := target.UpdateEnterpriseCredential(ctx, &desired, current); err != nil {
			return credentialWriteFailure(err, "CREDENTIAL_ROTATION_FAILED")
		}
		current, err = u.credentials.credentialRepo.Get(ctx, input.CredentialID)
		if err != nil {
			return failCredentialItem("CREDENTIAL_LOOKUP_UNAVAILABLE", true)
		}
		if current.LastRotationOperation != operationID {
			return failCredentialItem("CREDENTIAL_REVISION_CONFLICT", false)
		}
	}
	item.Revision = current.UpdatedAt.UTC().Format(time.RFC3339Nano)
	item.Stage = "sync"
	if err := u.joins.syncHelper.UpdateInWorkspace(ctx, current, joins[0]); err != nil {
		return failCredentialItem("CREDENTIAL_SYNC_FAILED", true)
	}
	return nil
}

func (u *ModelCredentialJobs) checkedHandler(ctx context.Context, desired *pc.Credential) (handler.Handler, *credentialItemFailure) {
	target, fields, failed := u.modelCredentialSchema(ctx, desired)
	if failed != nil {
		return nil, failed
	}
	allowed := make(map[string]bool, len(fields))
	for _, field := range fields {
		allowed[field.Variable] = true
	}
	for field := range desired.PluginArgs {
		if !allowed[field] {
			return nil, failCredentialItem("UNKNOWN_CREDENTIAL_FIELD", false)
		}
	}
	return target, nil
}

func (u *ModelCredentialJobs) modelCredentialSchema(ctx context.Context, desired *pc.Credential) (handler.Handler, []plugin_entities.ModelProviderCredentialFormSchema, *credentialItemFailure) {
	target, err := u.credentials.handlerRegistry.GetHandler(desired)
	if err != nil {
		return nil, nil, failCredentialItem("MODEL_CREDENTIAL_UNSUPPORTED", false)
	}
	declaration, err := target.GetDeclaration(ctx, desired)
	if err != nil {
		return nil, nil, failCredentialItem("MODEL_PLUGIN_LOOKUP_UNAVAILABLE", true)
	}
	if declaration == nil || declaration.Model == nil {
		return nil, nil, failCredentialItem("MODEL_CREDENTIAL_SCHEMA_UNAVAILABLE", false)
	}
	var fields []plugin_entities.ModelProviderCredentialFormSchema
	if desired.GeneralModel == v1.GeneralModel_GENERAL_MODEL_CUSTOMER {
		if schema := declaration.Model.ModelCredentialSchema; schema != nil {
			fields = schema.CredentialFormSchemas
		}
	} else if schema := declaration.Model.ProviderCredentialSchema; schema != nil {
		fields = schema.CredentialFormSchemas
	}
	if len(fields) == 0 {
		return nil, nil, failCredentialItem("MODEL_CREDENTIAL_SCHEMA_UNAVAILABLE", false)
	}
	return target, fields, nil
}

func credentialWriteFailure(err error, fallback string) *credentialItemFailure {
	switch {
	case errors.Is(err, pcerrors.ErrInvalidCredentials), errors.Is(err, ErrorBadCredential):
		return failCredentialItem("INVALID_MODEL_CREDENTIALS", false)
	case errors.Is(err, ErrorCredentialNameExist):
		return failCredentialItem("CREDENTIAL_NAME_CONFLICT", false)
	case errors.Is(err, credential.ErrRevisionConflict):
		return failCredentialItem("CREDENTIAL_REVISION_CONFLICT", false)
	default:
		return failCredentialItem(fallback, true)
	}
}
