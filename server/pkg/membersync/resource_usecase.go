package membersync

import (
	"context"
	"log/slog"

	"github.com/google/uuid"
	accounttypes "github.com/langgenius/dify-enterprise/pkg/account"
	"github.com/langgenius/dify-enterprise/pkg/data"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/childchunk"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/conversation"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/dataset"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/datasetmetadata"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/datasetmetadatabinding"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/datasetpermission"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/datasetretrieverresource"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/difyapp"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/difyappmodelconfig"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/difybuiltintoolprovider"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/difydocument"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/difysite"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/documentpipelineexecutionlog"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/externalknowledgeapi"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/externalknowledgebinding"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/message"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/messageagentthought"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/messageannotation"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/messagefile"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/pinnedconversation"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/pipeline"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/pipelinecustomizedtemplate"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/predicate"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/providerorder"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/savedmessage"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/tag"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/tagbinding"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/tenantaccountjoin"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/toolapiprovider"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/toolconversationvariables"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/toolfile"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/toolmcpprovider"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/toolmodelinvoke"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/toolpublishedapp"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/toolworkflowprovider"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/triggersubscription"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/uploadfile"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/workflow"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/workflownodeexecution"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/workflowrun"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/workflowtriggerlog"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/workflowwebhooktrigger"
)

type SyncOperation struct {
	Name string
	Fn   func(ctx context.Context, client data.DifyClient, workspaceID, memberID, ownerID uuid.UUID) error
}

type MemberResourceUsecase struct {
	difyClient data.DifyClient
}

func NewMemberResourceUsecase(difyClient data.DifyClient) *MemberResourceUsecase {
	return &MemberResourceUsecase{difyClient: difyClient}
}

func (uc *MemberResourceUsecase) buildSyncOperations(client data.DifyClient) []SyncOperation {
	return []SyncOperation{
		{"SyncAppEditor", func(ctx context.Context, client data.DifyClient, workspaceID, memberID, ownerID uuid.UUID) error {
			return uc.syncAppEditor(ctx, client, workspaceID, memberID, ownerID)
		}},
		{"SyncAppModelConfigsEditor", func(ctx context.Context, client data.DifyClient, workspaceID, memberID, ownerID uuid.UUID) error {
			return uc.syncAppModelConfigsEditor(ctx, client, workspaceID, memberID, ownerID)
		}},
		{"SyncSiteEditor", func(ctx context.Context, client data.DifyClient, workspaceID, memberID, ownerID uuid.UUID) error {
			return uc.syncSiteEditor(ctx, client, workspaceID, memberID, ownerID)
		}},
		{"SyncDatasetEditor", func(ctx context.Context, client data.DifyClient, workspaceID, memberID, ownerID uuid.UUID) error {
			return uc.syncDatasetEditor(ctx, client, workspaceID, memberID, ownerID)
		}},
		{"DeleteDatasetPermissions", func(ctx context.Context, client data.DifyClient, workspaceID, memberID, ownerID uuid.UUID) error {
			return uc.deleteDatasetPermissions(ctx, client, workspaceID, memberID)
		}},
		{"SyncDocumentEditor", func(ctx context.Context, client data.DifyClient, workspaceID, memberID, ownerID uuid.UUID) error {
			return uc.syncDocumentEditor(ctx, client, workspaceID, memberID, ownerID)
		}},
		{"SyncWorkflowEditor", func(ctx context.Context, client data.DifyClient, workspaceID, memberID, ownerID uuid.UUID) error {
			return uc.syncWorkflowEditor(ctx, client, workspaceID, memberID, ownerID)
		}},
		{"SyncPipelineEditor", func(ctx context.Context, client data.DifyClient, workspaceID, memberID, ownerID uuid.UUID) error {
			return uc.syncPipelineEditor(ctx, client, workspaceID, memberID, ownerID)
		}},
		{"SyncToolBuiltinProviderEditor", func(ctx context.Context, client data.DifyClient, workspaceID, memberID, ownerID uuid.UUID) error {
			return uc.syncToolBuiltinProviderEditor(ctx, client, workspaceID, memberID, ownerID)
		}},
		{"SyncWorkflowRunsEditor", func(ctx context.Context, client data.DifyClient, workspaceID, memberID, ownerID uuid.UUID) error {
			return uc.syncWorkflowRunsEditor(ctx, client, workspaceID, memberID, ownerID)
		}},
		{"SyncWorkflowNodeExecutionsEditor", func(ctx context.Context, client data.DifyClient, workspaceID, memberID, ownerID uuid.UUID) error {
			return uc.syncWorkflowNodeExecutionsEditor(ctx, client, workspaceID, memberID, ownerID)
		}},
		{"SyncWorkflowWebhookTriggersEditor", func(ctx context.Context, client data.DifyClient, workspaceID, memberID, ownerID uuid.UUID) error {
			return uc.syncWorkflowWebhookTriggersEditor(ctx, client, workspaceID, memberID, ownerID)
		}},
		{"SyncWorkflowTriggerLogsEditor", func(ctx context.Context, client data.DifyClient, workspaceID, memberID, ownerID uuid.UUID) error {
			return uc.syncWorkflowTriggerLogsEditor(ctx, client, workspaceID, memberID, ownerID)
		}},
		{"SyncChildChunksEditor", func(ctx context.Context, client data.DifyClient, workspaceID, memberID, ownerID uuid.UUID) error {
			return uc.syncChildChunksEditor(ctx, client, workspaceID, memberID, ownerID)
		}},
		{"SyncDatasetMetadatasEditor", func(ctx context.Context, client data.DifyClient, workspaceID, memberID, ownerID uuid.UUID) error {
			return uc.syncDatasetMetadatasEditor(ctx, client, workspaceID, memberID, ownerID)
		}},
		{"SyncDatasetMetadataBindingsEditor", func(ctx context.Context, client data.DifyClient, workspaceID, memberID, ownerID uuid.UUID) error {
			return uc.syncDatasetMetadataBindingsEditor(ctx, client, workspaceID, memberID, ownerID)
		}},
		{"SyncExternalKnowledgeApisEditor", func(ctx context.Context, client data.DifyClient, workspaceID, memberID, ownerID uuid.UUID) error {
			return uc.syncExternalKnowledgeApisEditor(ctx, client, workspaceID, memberID, ownerID)
		}},
		{"SyncExternalKnowledgeBindingsEditor", func(ctx context.Context, client data.DifyClient, workspaceID, memberID, ownerID uuid.UUID) error {
			return uc.syncExternalKnowledgeBindingsEditor(ctx, client, workspaceID, memberID, ownerID)
		}},
		{"SyncPipelineCustomizedTemplatesEditor", func(ctx context.Context, client data.DifyClient, workspaceID, memberID, ownerID uuid.UUID) error {
			return uc.syncPipelineCustomizedTemplatesEditor(ctx, client, workspaceID, memberID, ownerID)
		}},
		{"SyncDocumentPipelineExecutionLogsEditor", func(ctx context.Context, client data.DifyClient, workspaceID, memberID, ownerID uuid.UUID) error {
			return uc.syncDocumentPipelineExecutionLogsEditor(ctx, client, workspaceID, memberID, ownerID)
		}},
		{"SyncToolApiProvidersEditor", func(ctx context.Context, client data.DifyClient, workspaceID, memberID, ownerID uuid.UUID) error {
			return uc.syncToolApiProvidersEditor(ctx, client, workspaceID, memberID, ownerID)
		}},
		{"SyncToolWorkflowProvidersEditor", func(ctx context.Context, client data.DifyClient, workspaceID, memberID, ownerID uuid.UUID) error {
			return uc.syncToolWorkflowProvidersEditor(ctx, client, workspaceID, memberID, ownerID)
		}},
		{"SyncToolMcpProvidersEditor", func(ctx context.Context, client data.DifyClient, workspaceID, memberID, ownerID uuid.UUID) error {
			return uc.syncToolMcpProvidersEditor(ctx, client, workspaceID, memberID, ownerID)
		}},
		{"SyncTriggerSubscriptionsEditor", func(ctx context.Context, client data.DifyClient, workspaceID, memberID, ownerID uuid.UUID) error {
			return uc.syncTriggerSubscriptionsEditor(ctx, client, workspaceID, memberID, ownerID)
		}},
		{"SyncConversationsEditor", func(ctx context.Context, client data.DifyClient, workspaceID, memberID, ownerID uuid.UUID) error {
			return uc.syncConversationsEditor(ctx, client, workspaceID, memberID, ownerID)
		}},
		{"SyncMessageFilesEditor", func(ctx context.Context, client data.DifyClient, workspaceID, memberID, ownerID uuid.UUID) error {
			return uc.syncMessageFilesEditor(ctx, client, workspaceID, memberID, ownerID)
		}},
		{"SyncMessagesEditor", func(ctx context.Context, client data.DifyClient, workspaceID, memberID, ownerID uuid.UUID) error {
			return uc.syncMessagesEditor(ctx, client, workspaceID, memberID, ownerID)
		}},
		{"SyncMessageAnnotationsEditor", func(ctx context.Context, client data.DifyClient, workspaceID, memberID, ownerID uuid.UUID) error {
			return uc.syncMessageAnnotationsEditor(ctx, client, workspaceID, memberID, ownerID)
		}},
		{"SyncMessageAgentThoughtsEditor", func(ctx context.Context, client data.DifyClient, workspaceID, memberID, ownerID uuid.UUID) error {
			return uc.syncMessageAgentThoughtsEditor(ctx, client, workspaceID, memberID, ownerID)
		}},
		{"SyncUploadFilesEditor", func(ctx context.Context, client data.DifyClient, workspaceID, memberID, ownerID uuid.UUID) error {
			return uc.syncUploadFilesEditor(ctx, client, workspaceID, memberID, ownerID)
		}},
		{"SyncTagsEditor", func(ctx context.Context, client data.DifyClient, workspaceID, memberID, ownerID uuid.UUID) error {
			return uc.syncTagsEditor(ctx, client, workspaceID, memberID, ownerID)
		}},
		{"SyncTagBindingsEditor", func(ctx context.Context, client data.DifyClient, workspaceID, memberID, ownerID uuid.UUID) error {
			return uc.syncTagBindingsEditor(ctx, client, workspaceID, memberID, ownerID)
		}},
		{"SyncSavedMessagesEditor", func(ctx context.Context, client data.DifyClient, workspaceID, memberID, ownerID uuid.UUID) error {
			return uc.syncSavedMessagesEditor(ctx, client, workspaceID, memberID, ownerID)
		}},
		{"SyncPinnedConversationsEditor", func(ctx context.Context, client data.DifyClient, workspaceID, memberID, ownerID uuid.UUID) error {
			return uc.syncPinnedConversationsEditor(ctx, client, workspaceID, memberID, ownerID)
		}},
		{"SyncDatasetRetrieverResourcesEditor", func(ctx context.Context, client data.DifyClient, workspaceID, memberID, ownerID uuid.UUID) error {
			return uc.syncDatasetRetrieverResourcesEditor(ctx, client, workspaceID, memberID, ownerID)
		}},
		{"SyncToolModelInvokesEditor", func(ctx context.Context, client data.DifyClient, workspaceID, memberID, ownerID uuid.UUID) error {
			return uc.syncToolModelInvokesEditor(ctx, client, workspaceID, memberID, ownerID)
		}},
		{"SyncToolConversationVariablesEditor", func(ctx context.Context, client data.DifyClient, workspaceID, memberID, ownerID uuid.UUID) error {
			return uc.syncToolConversationVariablesEditor(ctx, client, workspaceID, memberID, ownerID)
		}},
		{"SyncToolFilesEditor", func(ctx context.Context, client data.DifyClient, workspaceID, memberID, ownerID uuid.UUID) error {
			return uc.syncToolFilesEditor(ctx, client, workspaceID, memberID, ownerID)
		}},
		{"SyncToolPublishedAppsEditor", func(ctx context.Context, client data.DifyClient, workspaceID, memberID, ownerID uuid.UUID) error {
			return uc.syncToolPublishedAppsEditor(ctx, client, workspaceID, memberID, ownerID)
		}},
		{"SyncProviderOrdersEditor", func(ctx context.Context, client data.DifyClient, workspaceID, memberID, ownerID uuid.UUID) error {
			return uc.syncProviderOrdersEditor(ctx, client, workspaceID, memberID, ownerID)
		}},
	}
}

func (uc *MemberResourceUsecase) SyncMemberDeletionFromWorkspace(ctx context.Context, workspaceID string, memberID string) error {
	workspaceUUID, err := uuid.Parse(workspaceID)
	if err != nil {
		return err
	}
	memberUUID, err := uuid.Parse(memberID)
	if err != nil {
		return err
	}

	tx, err := (*ent.Client)(uc.difyClient).Tx(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	ownerID, err := uc.findOwnerIDWithTx(ctx, tx, workspaceUUID)
	if err != nil {
		slog.Error("Failed to find owner ID, rolling back transaction", "workspace_id", workspaceUUID, "error", err)
		return err
	}

	for _, op := range uc.buildSyncOperations(tx.Client()) {
		if err := op.Fn(ctx, tx.Client(), workspaceUUID, memberUUID, ownerID); err != nil {
			slog.Error("Sync operation failed, rolling back transaction", "workspace_id", workspaceUUID, "member_id", memberUUID, "operation", op.Name, "error", err)
			return err
		}
	}

	if err := tx.Commit(); err != nil {
		slog.Error("Failed to commit transaction", "workspace_id", workspaceUUID, "member_id", memberUUID, "error", err)
		return err
	}

	return nil
}

/**
 * Helper function to sync member deletion from workspace
 */
func (uc *MemberResourceUsecase) findOwnerID(ctx context.Context, workspaceID uuid.UUID) (uuid.UUID, error) {
	ownerID, err := uc.difyClient.TenantAccountJoin.Query().
		Where(tenantaccountjoin.TenantID(workspaceID), tenantaccountjoin.Role(accounttypes.WorkspaceMemberRoleOwner.String())).
		First(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	return ownerID.AccountID, nil
}

/**
 * Helper function to find owner ID within a transaction
 */
func (uc *MemberResourceUsecase) findOwnerIDWithTx(ctx context.Context, tx *ent.Tx, workspaceID uuid.UUID) (uuid.UUID, error) {
	ownerID, err := tx.TenantAccountJoin.Query().
		Where(tenantaccountjoin.TenantID(workspaceID), tenantaccountjoin.Role(accounttypes.WorkspaceMemberRoleOwner.String())).
		First(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	return ownerID.AccountID, nil
}

func (uc *MemberResourceUsecase) syncAppEditor(ctx context.Context, client data.DifyClient, workspaceID uuid.UUID, memberID uuid.UUID, ownerID uuid.UUID) error {
	if err := client.DifyApp.Update().
		Where(
			difyapp.TenantID(workspaceID),
			difyapp.CreatedBy(memberID),
		).
		SetCreatedBy(ownerID).
		Exec(ctx); err != nil {
		return err
	}

	err := client.DifyApp.Update().
		Where(
			difyapp.TenantID(workspaceID),
			difyapp.UpdatedBy(memberID),
		).
		SetUpdatedBy(ownerID).
		Exec(ctx)
	return err
}

func (uc *MemberResourceUsecase) syncAppModelConfigsEditor(ctx context.Context, client data.DifyClient, workspaceID uuid.UUID, memberID uuid.UUID, ownerID uuid.UUID) error {
	memberIDStr := memberID.String()
	ownerIDStr := ownerID.String()

	apps, err := client.DifyApp.Query().Where(difyapp.TenantID(workspaceID)).All(ctx)
	if err != nil {
		return err
	}

	appIDs := make([]string, 0, len(apps))
	for _, app := range apps {
		appIDs = append(appIDs, app.ID.String())
	}

	if err := client.DifyAppModelConfig.Update().
		Where(
			difyappmodelconfig.AppIDIn(appIDs...),
			difyappmodelconfig.CreatedBy(memberIDStr),
		).
		SetCreatedBy(ownerIDStr).
		Exec(ctx); err != nil {
		return err
	}

	err = client.DifyAppModelConfig.Update().
		Where(
			difyappmodelconfig.AppIDIn(appIDs...),
			difyappmodelconfig.UpdatedBy(memberIDStr),
		).
		SetUpdatedBy(ownerIDStr).
		Exec(ctx)
	return err
}

func (uc *MemberResourceUsecase) syncSiteEditor(ctx context.Context, client data.DifyClient, workspaceID uuid.UUID, memberID uuid.UUID, ownerID uuid.UUID) error {
	apps, err := client.DifyApp.Query().Where(difyapp.TenantID(workspaceID)).All(ctx)
	if err != nil {
		return err
	}

	appIDs := make([]uuid.UUID, 0, len(apps))
	for _, app := range apps {
		appIDs = append(appIDs, app.ID)
	}

	if err := client.DifySite.Update().
		Where(
			difysite.AppIDIn(appIDs...),
			difysite.CreatedBy(memberID),
		).
		SetCreatedBy(ownerID).
		Exec(ctx); err != nil {
		return err
	}

	err = client.DifySite.Update().
		Where(
			difysite.AppIDIn(appIDs...),
			difysite.UpdatedBy(memberID),
		).
		SetUpdatedBy(ownerID).
		Exec(ctx)
	return err
}

func (uc *MemberResourceUsecase) syncDatasetEditor(ctx context.Context, client data.DifyClient, workspaceID uuid.UUID, memberID uuid.UUID, ownerID uuid.UUID) error {
	if err := client.Dataset.Update().
		Where(
			dataset.TenantID(workspaceID),
			dataset.CreatedBy(memberID),
		).
		SetCreatedBy(ownerID).
		Exec(ctx); err != nil {
		return err
	}

	err := client.Dataset.Update().
		Where(
			dataset.TenantID(workspaceID),
			dataset.UpdatedBy(memberID),
		).
		SetUpdatedBy(ownerID).
		Exec(ctx)
	return err
}

func (uc *MemberResourceUsecase) deleteDatasetPermissions(ctx context.Context, client data.DifyClient, workspaceID uuid.UUID, memberID uuid.UUID) error {
	_, err := client.DatasetPermission.Delete().
		Where(
			datasetpermission.TenantID(workspaceID),
			datasetpermission.AccountID(memberID),
		).
		Exec(ctx)
	return err
}

func (uc *MemberResourceUsecase) syncDocumentEditor(ctx context.Context, client data.DifyClient, workspaceID uuid.UUID, memberID uuid.UUID, ownerID uuid.UUID) error {
	if err := client.DifyDocument.Update().
		Where(
			difydocument.TenantID(workspaceID),
			difydocument.CreatedBy(memberID),
		).
		SetCreatedBy(ownerID).
		Exec(ctx); err != nil {
		return err
	}

	if err := client.DifyDocument.Update().
		Where(
			difydocument.TenantID(workspaceID),
			difydocument.PausedBy(memberID),
		).
		SetPausedBy(ownerID).
		Exec(ctx); err != nil {
		return err
	}

	if err := client.DifyDocument.Update().
		Where(
			difydocument.TenantID(workspaceID),
			difydocument.DisabledBy(memberID),
		).
		SetDisabledBy(ownerID).
		Exec(ctx); err != nil {
		return err
	}

	err := client.DifyDocument.Update().
		Where(
			difydocument.TenantID(workspaceID),
			difydocument.ArchivedBy(memberID),
		).
		SetArchivedBy(ownerID).
		Exec(ctx)
	return err
}

func (uc *MemberResourceUsecase) syncWorkflowEditor(ctx context.Context, client data.DifyClient, workspaceID uuid.UUID, memberID uuid.UUID, ownerID uuid.UUID) error {
	if err := client.Workflow.Update().
		Where(
			workflow.TenantID(workspaceID),
			workflow.CreatedBy(memberID),
		).
		SetCreatedBy(ownerID).
		Exec(ctx); err != nil {
		return err
	}

	err := client.Workflow.Update().
		Where(
			workflow.TenantID(workspaceID),
			workflow.UpdatedBy(memberID),
		).
		SetUpdatedBy(ownerID).
		Exec(ctx)
	return err
}

func (uc *MemberResourceUsecase) syncPipelineEditor(ctx context.Context, client data.DifyClient, workspaceID uuid.UUID, memberID uuid.UUID, ownerID uuid.UUID) error {
	if err := client.Pipeline.Update().
		Where(
			pipeline.TenantID(workspaceID),
			pipeline.CreatedBy(memberID),
		).
		SetCreatedBy(ownerID).
		Exec(ctx); err != nil {
		return err
	}

	err := client.Pipeline.Update().
		Where(
			pipeline.TenantID(workspaceID),
			pipeline.UpdatedBy(memberID),
		).
		SetUpdatedBy(ownerID).
		Exec(ctx)
	return err
}

func (uc *MemberResourceUsecase) syncToolBuiltinProviderEditor(ctx context.Context, client data.DifyClient, workspaceID uuid.UUID, memberID uuid.UUID, ownerID uuid.UUID) error {
	memberIDStr := memberID.String()
	ownerIDStr := ownerID.String()
	workspaceIDStr := workspaceID.String()

	err := client.DifyBuiltinToolProvider.Update().
		Where(
			difybuiltintoolprovider.TenantID(workspaceIDStr),
			difybuiltintoolprovider.UserID(memberIDStr),
		).
		SetUserID(ownerIDStr).
		Exec(ctx)
	return err
}

func (uc *MemberResourceUsecase) syncWorkflowRunsEditor(ctx context.Context, client data.DifyClient, workspaceID uuid.UUID, memberID uuid.UUID, ownerID uuid.UUID) error {
	err := client.WorkflowRun.Update().
		Where(
			workflowrun.TenantID(workspaceID),
			workflowrun.CreatedBy(memberID),
			workflowrun.CreatedByRole("account"),
		).
		SetCreatedBy(ownerID).
		Exec(ctx)
	return err
}

func (uc *MemberResourceUsecase) syncWorkflowNodeExecutionsEditor(ctx context.Context, client data.DifyClient, workspaceID uuid.UUID, memberID uuid.UUID, ownerID uuid.UUID) error {
	err := client.WorkflowNodeExecution.Update().
		Where(
			workflownodeexecution.TenantID(workspaceID),
			workflownodeexecution.CreatedBy(memberID),
			workflownodeexecution.CreatedByRole("account"),
		).
		SetCreatedBy(ownerID).
		Exec(ctx)
	return err
}

func (uc *MemberResourceUsecase) syncWorkflowWebhookTriggersEditor(ctx context.Context, client data.DifyClient, workspaceID uuid.UUID, memberID uuid.UUID, ownerID uuid.UUID) error {
	err := client.WorkflowWebhookTrigger.Update().
		Where(
			workflowwebhooktrigger.TenantID(workspaceID),
			workflowwebhooktrigger.CreatedBy(memberID),
		).
		SetCreatedBy(ownerID).
		Exec(ctx)
	return err
}

func (uc *MemberResourceUsecase) syncWorkflowTriggerLogsEditor(ctx context.Context, client data.DifyClient, workspaceID uuid.UUID, memberID uuid.UUID, ownerID uuid.UUID) error {
	memberIDStr := memberID.String()
	ownerIDStr := ownerID.String()

	err := client.WorkflowTriggerLog.Update().
		Where(
			workflowtriggerlog.TenantID(workspaceID),
			workflowtriggerlog.CreatedBy(memberIDStr),
			workflowtriggerlog.CreatedByRole("account"),
		).
		SetCreatedBy(ownerIDStr).
		Exec(ctx)
	return err
}

func (uc *MemberResourceUsecase) syncChildChunksEditor(ctx context.Context, client data.DifyClient, workspaceID uuid.UUID, memberID uuid.UUID, ownerID uuid.UUID) error {
	if err := client.ChildChunk.Update().
		Where(
			childchunk.TenantID(workspaceID),
			childchunk.CreatedBy(memberID),
		).
		SetCreatedBy(ownerID).
		Exec(ctx); err != nil {
		return err
	}

	err := client.ChildChunk.Update().
		Where(
			childchunk.TenantID(workspaceID),
			childchunk.UpdatedBy(memberID),
		).
		SetUpdatedBy(ownerID).
		Exec(ctx)
	return err
}

func (uc *MemberResourceUsecase) syncDatasetMetadatasEditor(ctx context.Context, client data.DifyClient, workspaceID uuid.UUID, memberID uuid.UUID, ownerID uuid.UUID) error {
	if err := client.DatasetMetadata.Update().
		Where(
			datasetmetadata.TenantID(workspaceID),
			datasetmetadata.CreatedBy(memberID),
		).
		SetCreatedBy(ownerID).
		Exec(ctx); err != nil {
		return err
	}

	err := client.DatasetMetadata.Update().
		Where(
			datasetmetadata.TenantID(workspaceID),
			datasetmetadata.UpdatedBy(memberID),
		).
		SetUpdatedBy(ownerID).
		Exec(ctx)
	return err
}

func (uc *MemberResourceUsecase) syncDatasetMetadataBindingsEditor(ctx context.Context, client data.DifyClient, workspaceID uuid.UUID, memberID uuid.UUID, ownerID uuid.UUID) error {
	err := client.DatasetMetadataBinding.Update().
		Where(
			datasetmetadatabinding.TenantID(workspaceID),
			datasetmetadatabinding.CreatedBy(memberID),
		).
		SetCreatedBy(ownerID).
		Exec(ctx)
	return err
}

func (uc *MemberResourceUsecase) syncExternalKnowledgeApisEditor(ctx context.Context, client data.DifyClient, workspaceID uuid.UUID, memberID uuid.UUID, ownerID uuid.UUID) error {
	if err := client.ExternalKnowledgeAPI.Update().
		Where(
			externalknowledgeapi.TenantID(workspaceID),
			externalknowledgeapi.CreatedBy(memberID),
		).
		SetCreatedBy(ownerID).
		Exec(ctx); err != nil {
		return err
	}

	err := client.ExternalKnowledgeAPI.Update().
		Where(
			externalknowledgeapi.TenantID(workspaceID),
			externalknowledgeapi.UpdatedBy(memberID),
		).
		SetUpdatedBy(ownerID).
		Exec(ctx)
	return err
}

func (uc *MemberResourceUsecase) syncExternalKnowledgeBindingsEditor(ctx context.Context, client data.DifyClient, workspaceID uuid.UUID, memberID uuid.UUID, ownerID uuid.UUID) error {
	err := client.ExternalKnowledgeBinding.Update().
		Where(
			externalknowledgebinding.TenantID(workspaceID),
			externalknowledgebinding.CreatedBy(memberID),
		).
		SetCreatedBy(ownerID).
		Exec(ctx)
	return err
}

func (uc *MemberResourceUsecase) syncPipelineCustomizedTemplatesEditor(ctx context.Context, client data.DifyClient, workspaceID uuid.UUID, memberID uuid.UUID, ownerID uuid.UUID) error {
	if err := client.PipelineCustomizedTemplate.Update().
		Where(
			pipelinecustomizedtemplate.TenantID(workspaceID),
			pipelinecustomizedtemplate.CreatedBy(memberID),
		).
		SetCreatedBy(ownerID).
		Exec(ctx); err != nil {
		return err
	}

	err := client.PipelineCustomizedTemplate.Update().
		Where(
			pipelinecustomizedtemplate.TenantID(workspaceID),
			pipelinecustomizedtemplate.UpdatedBy(memberID),
		).
		SetUpdatedBy(ownerID).
		Exec(ctx)
	return err
}

func (uc *MemberResourceUsecase) syncDocumentPipelineExecutionLogsEditor(ctx context.Context, client data.DifyClient, workspaceID uuid.UUID, memberID uuid.UUID, ownerID uuid.UUID) error {
	err := client.DocumentPipelineExecutionLog.Update().
		Where(
			documentpipelineexecutionlog.CreatedBy(memberID),
			predicate.DocumentPipelineExecutionLog(columnIn(documentpipelineexecutionlog.FieldDocumentID, workspaceDocumentIDs(workspaceID))),
		).
		SetCreatedBy(ownerID).
		Exec(ctx)
	return err
}

func (uc *MemberResourceUsecase) syncToolApiProvidersEditor(ctx context.Context, client data.DifyClient, workspaceID uuid.UUID, memberID uuid.UUID, ownerID uuid.UUID) error {
	err := client.ToolApiProvider.Update().
		Where(
			toolapiprovider.TenantID(workspaceID),
			toolapiprovider.UserID(memberID),
		).
		SetUserID(ownerID).
		Exec(ctx)
	return err
}

func (uc *MemberResourceUsecase) syncToolWorkflowProvidersEditor(ctx context.Context, client data.DifyClient, workspaceID uuid.UUID, memberID uuid.UUID, ownerID uuid.UUID) error {
	err := client.ToolWorkflowProvider.Update().
		Where(
			toolworkflowprovider.TenantID(workspaceID),
			toolworkflowprovider.UserID(memberID),
		).
		SetUserID(ownerID).
		Exec(ctx)
	return err
}

func (uc *MemberResourceUsecase) syncToolMcpProvidersEditor(ctx context.Context, client data.DifyClient, workspaceID uuid.UUID, memberID uuid.UUID, ownerID uuid.UUID) error {
	err := client.ToolMcpProvider.Update().
		Where(
			toolmcpprovider.TenantID(workspaceID),
			toolmcpprovider.UserID(memberID),
		).
		SetUserID(ownerID).
		Exec(ctx)
	return err
}

func (uc *MemberResourceUsecase) syncTriggerSubscriptionsEditor(ctx context.Context, client data.DifyClient, workspaceID uuid.UUID, memberID uuid.UUID, ownerID uuid.UUID) error {
	err := client.TriggerSubscription.Update().
		Where(
			triggersubscription.TenantID(workspaceID),
			triggersubscription.UserID(memberID),
		).
		SetUserID(ownerID).
		Exec(ctx)
	return err
}

func (uc *MemberResourceUsecase) syncConversationsEditor(ctx context.Context, client data.DifyClient, workspaceID uuid.UUID, memberID uuid.UUID, ownerID uuid.UUID) error {
	err := client.Conversation.Update().
		Where(
			conversation.FromAccountID(memberID),
			predicate.Conversation(columnIn(conversation.FieldAppID, workspaceAppIDs(workspaceID))),
		).
		SetFromAccountID(ownerID).
		Exec(ctx)
	return err
}

func (uc *MemberResourceUsecase) syncMessageFilesEditor(ctx context.Context, client data.DifyClient, workspaceID uuid.UUID, memberID uuid.UUID, ownerID uuid.UUID) error {
	err := client.MessageFile.Update().
		Where(
			messagefile.CreatedBy(memberID),
			messagefile.CreatedByRole("account"),
			predicate.MessageFile(columnIn(messagefile.FieldMessageID, workspaceMessageIDs(workspaceID))),
		).
		SetCreatedBy(ownerID).
		Exec(ctx)
	return err
}

func (uc *MemberResourceUsecase) syncMessagesEditor(ctx context.Context, client data.DifyClient, workspaceID uuid.UUID, memberID uuid.UUID, ownerID uuid.UUID) error {
	err := client.Message.Update().
		Where(
			message.FromAccountID(memberID),
			predicate.Message(columnIn(message.FieldAppID, workspaceAppIDs(workspaceID))),
		).
		SetFromAccountID(ownerID).
		Exec(ctx)
	return err
}

func (uc *MemberResourceUsecase) syncMessageAnnotationsEditor(ctx context.Context, client data.DifyClient, workspaceID uuid.UUID, memberID uuid.UUID, ownerID uuid.UUID) error {
	err := client.MessageAnnotation.Update().
		Where(
			messageannotation.AccountID(memberID),
			predicate.MessageAnnotation(columnIn(messageannotation.FieldAppID, workspaceAppIDs(workspaceID))),
		).
		SetAccountID(ownerID).
		Exec(ctx)
	return err
}

func (uc *MemberResourceUsecase) syncMessageAgentThoughtsEditor(ctx context.Context, client data.DifyClient, workspaceID uuid.UUID, memberID uuid.UUID, ownerID uuid.UUID) error {
	err := client.MessageAgentThought.Update().
		Where(
			messageagentthought.CreatedBy(memberID),
			messageagentthought.CreatedByRole("account"),
			predicate.MessageAgentThought(columnIn(messageagentthought.FieldMessageID, workspaceMessageIDs(workspaceID))),
		).
		SetCreatedBy(ownerID).
		Exec(ctx)
	return err
}

func (uc *MemberResourceUsecase) syncUploadFilesEditor(ctx context.Context, client data.DifyClient, workspaceID uuid.UUID, memberID uuid.UUID, ownerID uuid.UUID) error {
	err := client.UploadFile.Update().
		Where(
			uploadfile.TenantID(workspaceID),
			uploadfile.CreatedBy(memberID),
			uploadfile.CreatedByRole("account"),
		).
		SetCreatedBy(ownerID).
		Exec(ctx)
	return err
}

func (uc *MemberResourceUsecase) syncTagsEditor(ctx context.Context, client data.DifyClient, workspaceID uuid.UUID, memberID uuid.UUID, ownerID uuid.UUID) error {
	err := client.Tag.Update().
		Where(
			tag.TenantID(workspaceID),
			tag.CreatedBy(memberID),
		).
		SetCreatedBy(ownerID).
		Exec(ctx)
	return err
}

func (uc *MemberResourceUsecase) syncTagBindingsEditor(ctx context.Context, client data.DifyClient, workspaceID uuid.UUID, memberID uuid.UUID, ownerID uuid.UUID) error {
	err := client.TagBinding.Update().
		Where(
			tagbinding.TenantID(workspaceID),
			tagbinding.CreatedBy(memberID),
		).
		SetCreatedBy(ownerID).
		Exec(ctx)
	return err
}

func (uc *MemberResourceUsecase) syncSavedMessagesEditor(ctx context.Context, client data.DifyClient, workspaceID uuid.UUID, memberID uuid.UUID, ownerID uuid.UUID) error {
	err := client.SavedMessage.Update().
		Where(
			savedmessage.CreatedBy(memberID),
			savedmessage.CreatedByRole("account"),
			predicate.SavedMessage(columnIn(savedmessage.FieldAppID, workspaceAppIDs(workspaceID))),
		).
		SetCreatedBy(ownerID).
		Exec(ctx)
	return err
}

func (uc *MemberResourceUsecase) syncPinnedConversationsEditor(ctx context.Context, client data.DifyClient, workspaceID uuid.UUID, memberID uuid.UUID, ownerID uuid.UUID) error {
	err := client.PinnedConversation.Update().
		Where(
			pinnedconversation.CreatedBy(memberID),
			pinnedconversation.CreatedByRole("account"),
			predicate.PinnedConversation(columnIn(pinnedconversation.FieldAppID, workspaceAppIDs(workspaceID))),
		).
		SetCreatedBy(ownerID).
		Exec(ctx)
	return err
}

func (uc *MemberResourceUsecase) syncDatasetRetrieverResourcesEditor(ctx context.Context, client data.DifyClient, workspaceID uuid.UUID, memberID uuid.UUID, ownerID uuid.UUID) error {
	err := client.DatasetRetrieverResource.Update().
		Where(
			datasetretrieverresource.CreatedBy(memberID),
			predicate.DatasetRetrieverResource(columnIn(datasetretrieverresource.FieldMessageID, workspaceMessageIDs(workspaceID))),
		).
		SetCreatedBy(ownerID).
		Exec(ctx)
	return err
}

func (uc *MemberResourceUsecase) syncToolModelInvokesEditor(ctx context.Context, client data.DifyClient, workspaceID uuid.UUID, memberID uuid.UUID, ownerID uuid.UUID) error {
	err := client.ToolModelInvoke.Update().
		Where(
			toolmodelinvoke.TenantID(workspaceID),
			toolmodelinvoke.UserID(memberID),
		).
		SetUserID(ownerID).
		Exec(ctx)
	return err
}

func (uc *MemberResourceUsecase) syncToolConversationVariablesEditor(ctx context.Context, client data.DifyClient, workspaceID uuid.UUID, memberID uuid.UUID, ownerID uuid.UUID) error {
	err := client.ToolConversationVariables.Update().
		Where(
			toolconversationvariables.TenantID(workspaceID),
			toolconversationvariables.UserID(memberID),
		).
		SetUserID(ownerID).
		Exec(ctx)
	return err
}

func (uc *MemberResourceUsecase) syncToolFilesEditor(ctx context.Context, client data.DifyClient, workspaceID uuid.UUID, memberID uuid.UUID, ownerID uuid.UUID) error {
	err := client.ToolFile.Update().
		Where(
			toolfile.TenantID(workspaceID),
			toolfile.UserID(memberID),
		).
		SetUserID(ownerID).
		Exec(ctx)
	return err
}

func (uc *MemberResourceUsecase) syncToolPublishedAppsEditor(ctx context.Context, client data.DifyClient, workspaceID uuid.UUID, memberID uuid.UUID, ownerID uuid.UUID) error {
	err := client.ToolPublishedApp.Update().
		Where(
			toolpublishedapp.UserID(memberID),
			predicate.ToolPublishedApp(columnIn(toolpublishedapp.FieldAppID, workspaceAppIDs(workspaceID))),
		).
		SetUserID(ownerID).
		Exec(ctx)
	return err
}

func (uc *MemberResourceUsecase) syncProviderOrdersEditor(ctx context.Context, client data.DifyClient, workspaceID uuid.UUID, memberID uuid.UUID, ownerID uuid.UUID) error {
	err := client.ProviderOrder.Update().
		Where(
			providerorder.TenantID(workspaceID),
			providerorder.AccountID(memberID),
		).
		SetAccountID(ownerID).
		Exec(ctx)
	return err
}
