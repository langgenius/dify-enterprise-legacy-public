package biz

import (
	"context"
	"errors"
	"strings"
	"time"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/plugin-manager/v1"
	pc "github.com/langgenius/dify-enterprise/pkg/plugin-credential"
	"github.com/langgenius/dify-enterprise/pkg/plugin-credential/credential"
	"github.com/langgenius/dify-enterprise/pkg/util/redisutil"
	"github.com/langgenius/dify-enterprise/pkg/workspace"
	"github.com/langgenius/dify-plugin-daemon/pkg/entities/plugin_entities"
)

// A workspace lock alone cannot protect a rotation in A from an assignment in B.
// Take locks in workspace -> credential order. For assignments only the read and
// join creation must be serialized, so workspace projections can run in parallel.
func (u *ModelCredentialJobs) lockCredential(ctx context.Context, id string) (func(), *credentialItemFailure) {
	lock := u.redis.NewDistributedLock("admin:model-credential:"+id, jobItemLease)
	for attempt := 0; ; attempt++ {
		err := lock.Lock(ctx)
		if err == nil {
			return func() {
				release, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
				defer cancel()
				_ = lock.Unlock(release)
			}, nil
		}
		if !errors.Is(err, redisutil.ErrorLockAlreadyExists) {
			return nil, failCredentialItem("CREDENTIAL_LOCK_UNAVAILABLE", true)
		}
		if attempt >= 4 {
			return nil, failCredentialItem("CREDENTIAL_BUSY", true)
		}
		select {
		case <-ctx.Done():
			return nil, failCredentialItem("CREDENTIAL_BUSY", true)
		case <-time.After((10 * time.Millisecond) << attempt):
		}
	}
}

func (u *ModelCredentialJobs) assignExisting(ctx context.Context, job ModelCredentialJob, item *ModelCredentialJobItem, input ModelCredentialInput, ws *workspace.Workspace) *credentialItemFailure {
	if job.IsTool() && (ws.Owner == nil || ws.Owner.ID == "") {
		return failCredentialItem("WORKSPACE_OWNER_UNAVAILABLE", true)
	}
	assignment, failed := u.prepareAssignment(ctx, job, item, input.CredentialID)
	if failed != nil {
		return failed
	}
	assignment.join.Workspace = ws
	return u.syncAndActivate(ctx, assignment.credential, assignment.join, item, input.Activate, assignment.toolProvider)
}

type credentialAssignment struct {
	credential   *pc.Credential
	join         *pc.CredentialTenantJoin
	toolProvider string
}

func (u *ModelCredentialJobs) prepareAssignment(ctx context.Context, job ModelCredentialJob, item *ModelCredentialJobItem, id string) (*credentialAssignment, *credentialItemFailure) {
	if !job.IsTool() {
		unlock, failed := u.lockCredential(ctx, id)
		if failed != nil {
			return nil, failed
		}
		defer unlock()
	}
	current, err := u.credentials.credentialRepo.Get(ctx, id)
	if errors.Is(err, credential.ErrCredentialNotFound) {
		return nil, failCredentialItem("CREDENTIAL_NOT_FOUND", false)
	}
	if err != nil {
		return nil, failCredentialItem("CREDENTIAL_LOOKUP_UNAVAILABLE", true)
	}
	want := v1.CredentialType_CREDENTIAL_TYPE_MODEL
	if job.IsTool() {
		want = v1.CredentialType_CREDENTIAL_TYPE_PLUGIN
	}
	if current.Type != want || current.PluginID != job.PluginID || current.PluginVersion != job.PluginVersion {
		return nil, failCredentialItem("CREDENTIAL_PLUGIN_MISMATCH", false)
	}
	item.CredentialID = current.ID
	item.Revision = current.UpdatedAt.UTC().Format(time.RFC3339Nano)
	assignment := &credentialAssignment{credential: current}
	if job.IsTool() {
		declaration, err := u.credentials.handlerRegistry.GetToolHandler().GetDeclaration(ctx, current)
		if err != nil {
			return nil, failCredentialItem("TOOL_PLUGIN_LOOKUP_UNAVAILABLE", true)
		}
		if declaration == nil || !supportsToolAPIKey(declaration.Tool, current.PluginArgs) {
			return nil, failCredentialItem("TOOL_API_KEY_REQUIRED", false)
		}
		assignment.toolProvider = current.PluginID + "/" + declaration.Tool.Identity.Name
	} else {
		// Plugins can add private fields when validating a credential. Only
		// validate the schema here, never treat those fields as new user input.
		if _, _, failed := u.modelCredentialSchema(ctx, current); failed != nil {
			return nil, failed
		}
	}
	item.Stage = "assign"
	join, failed := u.ensureJobJoin(ctx, current, item.WorkspaceID.String(), true)
	if failed != nil {
		return nil, failed
	}
	assignment.join = join
	return assignment, nil
}

// Enterprise tool records have no OAuth grant metadata. Accept only stored
// fields from the static credential schema, including on dual-auth plugins.
func supportsToolAPIKey(tool *plugin_entities.ToolProviderDeclaration, args map[string]any) bool {
	if tool == nil || tool.Identity.Name == "" || len(tool.CredentialsSchema) == 0 {
		return false
	}
	allowed := make(map[string]bool, len(tool.CredentialsSchema))
	hasSecret := false
	for _, field := range tool.CredentialsSchema {
		allowed[field.Name] = true
		value := args[field.Name]
		if field.Required && (value == nil || value == "") && field.Default == nil {
			return false
		}
		if field.Type == plugin_entities.CONFIG_TYPE_SECRET_INPUT {
			if secret, ok := value.(string); ok && strings.TrimSpace(secret) != "" {
				hasSecret = true
			}
		}
	}
	for name := range args {
		if !allowed[name] {
			return false
		}
	}
	return hasSecret
}
