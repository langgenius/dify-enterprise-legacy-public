package service

import (
	"context"
	"sort"
	"time"

	"github.com/google/uuid"
	"google.golang.org/grpc"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/appdeploy/v1"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/controltoken"
	"github.com/langgenius/dify-enterprise/pkg/util/ptr"
)

const (
	bundleDSLChunkSize = 64 * 1024

	// maxBeginRunResponseBytes leaves the response inside the 4MiB a grpc
	// client accepts by default, with room for the frame around it.
	maxBeginRunResponseBytes = 4*1024*1024 - 64*1024
)

type RunnerControlService struct {
	v1.UnimplementedRunnerControlServiceServer

	sessions  *biz.RunnerSessionUsecase
	control   *biz.RunnerControlUsecase
	materials *biz.RunnerMaterialUsecase
	runs      *biz.RunUsecase
}

var _ v1.RunnerControlServiceServer = (*RunnerControlService)(nil)

func NewRunnerControlService(
	sessions *biz.RunnerSessionUsecase,
	control *biz.RunnerControlUsecase,
	materials *biz.RunnerMaterialUsecase,
	runs *biz.RunUsecase,
) *RunnerControlService {
	return &RunnerControlService{
		sessions:  sessions,
		control:   control,
		materials: materials,
		runs:      runs,
	}
}

func (s *RunnerControlService) ExchangeToken(
	ctx context.Context,
	req *v1.ExchangeTokenRequest,
) (*v1.ExchangeTokenResponse, error) {
	token, err := s.sessions.ExchangeToken(ctx, req.GetJoinToken())
	if err != nil {
		return nil, mapRunnerControlError(err)
	}
	return &v1.ExchangeTokenResponse{
		AccessToken: token.AccessToken,
		ExpiresAt:   timestamppb.New(token.ExpiresAt),
	}, nil
}

func (s *RunnerControlService) Reconcile(
	ctx context.Context,
	req *v1.ReconcileRequest,
) (*v1.ReconcileResponse, error) {
	scope, err := runnerScope(ctx)
	if err != nil {
		return nil, mapRunnerControlError(err)
	}
	report := biz.RunnerReport{
		Applied: biz.AppliedRunnerState{AssignmentRevision: req.GetApplied().GetAssignmentRevision()},
	}
	if req.GetApplied().GetRuntimePolicy() != nil {
		policy := runtimePolicyFromProto(req.GetApplied().GetRuntimePolicy())
		report.Applied.RuntimePolicy = &policy
	}
	for _, reported := range req.GetReceipts() {
		switch receipt := reported.GetReceipt().(type) {
		case *v1.RunnerReceipt_Preparation:
			preparation, err := preparationReceiptFromProto(receipt.Preparation)
			if err != nil {
				return nil, mapRunnerControlError(err)
			}
			report.Receipts.Preparations = append(report.Receipts.Preparations, preparation)
		default:
			return nil, mapRunnerControlError(biz.ErrInvalidArgument)
		}
	}
	for _, reported := range req.GetObserved() {
		observation, err := servingObservationFromProto(reported)
		if err != nil {
			return nil, mapRunnerControlError(err)
		}
		report.Observed = append(report.Observed, observation)
	}
	reply, err := s.control.Reconcile(ctx, scope, report)
	if err != nil {
		return nil, mapRunnerControlError(err)
	}
	return reconcileReplyToProto(reply), nil
}

func reconcileReplyToProto(reply biz.ReconcileReply) *v1.ReconcileResponse {
	response := &v1.ReconcileResponse{
		ServerTime:           timestamppb.New(reply.ServerTime),
		RuntimePolicy:        runtimePolicyToProto(reply.RuntimePolicy),
		ReceiptsAcknowledged: reply.ReceiptsAcknowledged,
	}
	switch assignments, ok := reply.Desired.Assignments(); {
	case ok:
		deployments := make([]*v1.DeploymentAssignment, 0, len(assignments.Deployments))
		for _, deployment := range assignments.Deployments {
			deployments = append(deployments, deploymentAssignmentToProto(deployment))
		}
		response.Desired = &v1.ReconcileResponse_Apply{Apply: &v1.DesiredAssignments{
			AssignmentRevision: assignments.AssignmentRevision,
			Deployments:        deployments,
		}}
	default:
		response.Desired = &v1.ReconcileResponse_Drain{Drain: &v1.DrainDirective{}}
	}
	return response
}

func runtimePolicyFromProto(policy *v1.RuntimePolicy) appdeploy.RuntimePolicy {
	return appdeploy.RuntimePolicy{
		WorkflowMaxExecutionTime:  time.Duration(policy.GetMaxExecutionTimeMs()) * time.Millisecond,
		WorkflowMaxExecutionSteps: policy.GetMaxExecutionSteps(),
	}
}

func runtimePolicyToProto(policy appdeploy.RuntimePolicy) *v1.RuntimePolicy {
	return &v1.RuntimePolicy{
		MaxExecutionTimeMs: policy.WorkflowMaxExecutionTime.Milliseconds(),
		MaxExecutionSteps:  policy.WorkflowMaxExecutionSteps,
	}
}

func preparationReceiptFromProto(reported *v1.PreparationReceipt) (biz.PreparationReceipt, error) {
	if reported == nil {
		return biz.PreparationReceipt{}, biz.ErrInvalidArgument
	}
	ref, err := assignedRevisionRefFromProto(reported.GetRevision())
	if err != nil {
		return biz.PreparationReceipt{}, err
	}
	result := biz.PreparationReceipt{
		DeploymentID:         ref.DeploymentID,
		RevisionID:           ref.RevisionID,
		AssignmentGeneration: ref.AssignmentGeneration,
	}
	switch outcome := reported.GetOutcome().(type) {
	case *v1.PreparationReceipt_Succeeded:
		if outcome.Succeeded == nil {
			return biz.PreparationReceipt{}, biz.ErrInvalidArgument
		}
	case *v1.PreparationReceipt_Failed:
		if outcome.Failed == nil {
			return biz.PreparationReceipt{}, biz.ErrInvalidArgument
		}
		kind, err := preparationFailureKindFromProto(outcome.Failed.GetKind())
		if err != nil {
			return biz.PreparationReceipt{}, err
		}
		result.Failure = &kind
		result.FailureMessage = outcome.Failed.GetMessage()
	default:
		return biz.PreparationReceipt{}, biz.ErrInvalidArgument
	}
	return result, nil
}

func servingObservationFromProto(reported *v1.ServingObservation) (biz.ServingObservation, error) {
	if reported == nil {
		return biz.ServingObservation{}, biz.ErrInvalidArgument
	}
	deploymentID, err := parseUUID(
		reported.GetDeploymentId(),
		v1.ErrorReason_APPDEPLOY_INVALID_DEPLOYMENT_ID.String(),
	)
	if err != nil {
		return biz.ServingObservation{}, err
	}
	revisionID, err := parseUUID(
		reported.GetRevisionId(),
		v1.ErrorReason_APPDEPLOY_INVALID_REVISION_ID.String(),
	)
	if err != nil {
		return biz.ServingObservation{}, err
	}
	residency, err := revisionResidencyFromProto(reported.GetState())
	if err != nil {
		return biz.ServingObservation{}, err
	}
	return biz.ServingObservation{
		DeploymentID: deploymentID,
		RevisionID:   revisionID,
		Residency:    residency,
		FailureStage: reported.GetFailureStage(),
		Message:      reported.GetMessage(),
	}, nil
}

func revisionResidencyFromProto(value v1.AssignmentResidency) (biz.RevisionResidency, error) {
	switch value {
	case v1.AssignmentResidency_ASSIGNMENT_RESIDENCY_RESIDENT:
		return biz.RevisionResidencyResident, nil
	case v1.AssignmentResidency_ASSIGNMENT_RESIDENCY_LOADING:
		return biz.RevisionResidencyLoading, nil
	case v1.AssignmentResidency_ASSIGNMENT_RESIDENCY_FAILED:
		return biz.RevisionResidencyFailed, nil
	default:
		return "", biz.ErrInvalidArgument
	}
}

func (s *RunnerControlService) FetchRevisionBundle(
	req *v1.FetchRevisionBundleRequest,
	stream grpc.ServerStreamingServer[v1.BundleChunk],
) error {
	ctx := stream.Context()
	scope, ref, err := runnerScopeAndRef(ctx, req.GetRevision())
	if err != nil {
		return err
	}
	bundle, err := s.materials.FetchRevisionBundle(ctx, scope, ref)
	if err != nil {
		return mapRunnerControlError(err)
	}
	return sendBundle(stream, bundle)
}

func (s *RunnerControlService) ResolveRevisionSecrets(
	ctx context.Context,
	req *v1.ResolveRevisionSecretsRequest,
) (*v1.ResolveRevisionSecretsResponse, error) {
	scope, ref, err := runnerScopeAndRef(ctx, req.GetRevision())
	if err != nil {
		return nil, err
	}
	secrets, err := s.materials.ResolveRevisionSecrets(ctx, scope, ref)
	if err != nil {
		return nil, mapRunnerControlError(err)
	}
	credentials := make([]*v1.Credential, 0, len(secrets.Credentials))
	for _, credential := range secrets.Credentials {
		credentials = append(credentials, &v1.Credential{
			ProviderId: credential.ProviderID,
			Category:   pluginCategoryToProto(credential.Category),
			Payload:    credential.Plaintext,
		})
	}
	templateSecretEnv := make([]*v1.TemplateSecretEnv, 0, len(secrets.TemplateSecretEnv))
	for _, secret := range secrets.TemplateSecretEnv {
		templateSecretEnv = append(templateSecretEnv, &v1.TemplateSecretEnv{
			TemplateId: secret.TemplateID,
			Key:        secret.Key,
			Value:      secret.Value,
		})
	}
	return &v1.ResolveRevisionSecretsResponse{
		SecretEnv:         secrets.SecretEnv,
		TemplateSecretEnv: templateSecretEnv,
		Credentials:       credentials,
	}, nil
}

func (s *RunnerControlService) BeginRun(
	ctx context.Context,
	req *v1.BeginRunRequest,
) (*v1.BeginRunResponse, error) {
	scope, ref, err := runnerScopeAndRef(ctx, req.GetRevision())
	if err != nil {
		return nil, err
	}
	files, err := runFileRefsFromProto(req.GetFiles())
	if err != nil {
		return nil, err
	}
	chat, err := beginChatTurnCmdFromProto(req.GetChat())
	if err != nil {
		return nil, err
	}
	admission, err := s.runs.BeginRun(ctx, scope, biz.BeginRunCmd{
		AssignedRevisionRef: ref,
		Principal: biz.RunPrincipal{
			Type:           biz.RunPrincipalType(req.GetPrincipalType()),
			EndUserID:      req.GetPrincipalId(),
			ServiceAPIUser: req.GetUser(),
			IsAnonymous:    req.GetIsAnonymous(),
		},
		Files:        files,
		DeadlineUnix: req.GetDeadlineUnix(),
		Chat:         chat,
	})
	if err != nil {
		return nil, mapRunnerControlError(err)
	}
	response := &v1.BeginRunResponse{
		FileContext: runFileContextToProto(admission.Files),
		Chat:        chatTurnContextToProto(admission.Chat),
	}
	if err := fitBeginRunResponse(response); err != nil {
		return nil, mapRunnerControlError(err)
	}
	return response, nil
}

// fitBeginRunResponse drops the oldest replayed turns until the response fits
// the message a grpc client will accept. Dify needs no budget of its own: its
// nodes read the ledger in process, while a run here is handed its whole
// history and its conversation variables in one message. What is left when the
// history is gone is the turn's own state, which nothing may drop for it.
func fitBeginRunResponse(response *v1.BeginRunResponse) error {
	if proto.Size(response) <= maxBeginRunResponseBytes {
		return nil
	}
	chat := response.GetChat()
	history := chat.GetHistory()
	dropped := sort.Search(len(history), func(oldest int) bool {
		chat.History = history[oldest:]
		return proto.Size(response) <= maxBeginRunResponseBytes
	})
	chat.History = history[dropped:]
	if proto.Size(response) > maxBeginRunResponseBytes {
		return biz.ErrChatContextTooLarge
	}
	return nil
}

func (s *RunnerControlService) CommitChatTurn(
	ctx context.Context,
	req *v1.CommitChatTurnRequest,
) (*v1.CommitChatTurnResponse, error) {
	scope, ref, err := runnerScopeAndRef(ctx, req.GetRevision())
	if err != nil {
		return nil, err
	}
	messageID, err := parseUUID(req.GetMessageId(), v1.ErrorReason_APPDEPLOY_INVALID_ARGUMENT.String())
	if err != nil {
		return nil, err
	}
	files, err := chatFilesFromProto(req.GetFiles())
	if err != nil {
		return nil, err
	}
	cmd := biz.CommitChatTurnCmd{
		AssignedRevisionRef: ref,
		MessageID:           messageID,
		Status:              req.GetStatus(),
		Answer:              req.GetAnswer(),
		TotalTokens:         req.GetTotalTokens(),
		Usage:               req.GetUsage().AsMap(),
		Files:               files,
		VariableUpdates:     chatVariablesFromProto(req.GetVariableUpdates()),
	}
	if req.GetError() != "" {
		cmd.Error = ptr.ToPtr(req.GetError())
	}
	if err := s.runs.CommitChatTurn(ctx, scope, cmd); err != nil {
		return nil, mapRunnerControlError(err)
	}
	return &v1.CommitChatTurnResponse{}, nil
}

func beginChatTurnCmdFromProto(chat *v1.BeginRunChat) (*biz.BeginChatTurnCmd, error) {
	if chat == nil {
		return nil, nil
	}
	cmd := &biz.BeginChatTurnCmd{
		Query:  chat.GetQuery(),
		Inputs: chat.GetInputs().AsMap(),
		TaskID: chat.GetTaskId(),
	}
	if chat.ParentMessageId != nil {
		parentID, err := uuid.Parse(*chat.ParentMessageId)
		if err != nil {
			return nil, mapRunnerControlError(biz.ErrInvalidArgument)
		}
		cmd.ParentMessageID = &parentID
	}
	if chat.GetConversationId() != "" {
		conversationID, err := parseUUID(
			chat.GetConversationId(),
			v1.ErrorReason_APPDEPLOY_INVALID_ARGUMENT.String(),
		)
		if err != nil {
			return nil, err
		}
		cmd.ConversationID = &conversationID
	}
	return cmd, nil
}

func chatFilesFromProto(files []*v1.ChatMessageFile) ([]biz.ChatMessageFile, error) {
	if len(files) == 0 {
		return nil, nil
	}
	out := make([]biz.ChatMessageFile, len(files))
	for i, file := range files {
		if file == nil {
			return nil, mapRunnerControlError(biz.ErrInvalidArgument)
		}
		fileID, err := parseUUID(file.GetId(), v1.ErrorReason_APPDEPLOY_INVALID_ARGUMENT.String())
		if err != nil {
			return nil, err
		}
		out[i] = biz.ChatMessageFile{
			FileID:    fileID,
			Kind:      file.GetKind(),
			Name:      file.GetName(),
			Size:      file.GetSize(),
			MIMEType:  file.GetMimeType(),
			Extension: file.GetExtension(),
			BelongsTo: file.GetBelongsTo(),
		}
	}
	return out, nil
}

func chatVariablesFromProto(variables []*v1.ChatVariable) []biz.ConversationVariable {
	out := make([]biz.ConversationVariable, len(variables))
	for i, variable := range variables {
		out[i] = biz.ConversationVariable{
			Name:      variable.GetName(),
			ValueType: variable.GetValueType(),
			Data:      variable.GetData(),
		}
	}
	return out
}

func chatTurnContextToProto(chat *biz.ChatTurnContext) *v1.ChatTurnContext {
	if chat == nil {
		return nil
	}
	history := make([]*v1.ChatHistoryTurn, len(chat.History))
	for i, turn := range chat.History {
		history[i] = &v1.ChatHistoryTurn{
			Query:  turn.Query,
			Answer: turn.Answer,
			Files:  chatFilesToProto(turn.Files),
		}
	}
	variables := make([]*v1.ChatVariable, len(chat.Variables))
	for i, variable := range chat.Variables {
		variables[i] = &v1.ChatVariable{
			Name:      variable.Name,
			ValueType: variable.ValueType,
			Data:      variable.Data,
		}
	}
	return &v1.ChatTurnContext{
		ConversationId:        chat.ConversationID.String(),
		MessageId:             chat.MessageID.String(),
		DialogueCount:         chat.DialogueCount,
		History:               history,
		ConversationVariables: variables,
	}
}

func chatFilesToProto(files []biz.ChatMessageFile) []*v1.ChatMessageFile {
	out := make([]*v1.ChatMessageFile, len(files))
	for i, file := range files {
		out[i] = &v1.ChatMessageFile{
			Id:        file.FileID.String(),
			Kind:      file.Kind,
			Name:      file.Name,
			Size:      file.Size,
			Extension: file.Extension,
			MimeType:  file.MIMEType,
			BelongsTo: file.BelongsTo,
		}
	}
	return out
}

func runFileRefsFromProto(refs []*v1.RunFileRef) ([]biz.RunFileRef, error) {
	files := make([]biz.RunFileRef, len(refs))
	for i, ref := range refs {
		if ref == nil {
			return nil, mapRunnerControlError(biz.ErrInvalidArgument)
		}
		fileID, err := parseUUID(ref.GetId(), v1.ErrorReason_APPDEPLOY_INVALID_ARGUMENT.String())
		if err != nil {
			return nil, err
		}
		files[i] = biz.RunFileRef{ID: fileID, Kind: biz.RunFileKind(ref.GetKind())}
	}
	return files, nil
}

func runFileContextToProto(fileContext biz.RunFileContext) *v1.RunFileContext {
	files := make([]*v1.RunFile, len(fileContext.Files))
	for i, file := range fileContext.Files {
		files[i] = &v1.RunFile{
			Id:        file.ID.String(),
			Kind:      string(file.Kind),
			Name:      file.Name,
			Size:      file.Size,
			Extension: file.Extension,
			MimeType:  file.MIMEType,
		}
	}
	result := &v1.RunFileContext{
		Grant: fileContext.Grant,
		Limits: &v1.RunFileLimits{
			FileSizeLimit:           fileContext.Limits.FileSizeLimit,
			ImageFileSizeLimit:      fileContext.Limits.ImageFileSizeLimit,
			AudioFileSizeLimit:      fileContext.Limits.AudioFileSizeLimit,
			VideoFileSizeLimit:      fileContext.Limits.VideoFileSizeLimit,
			WorkflowFileUploadLimit: fileContext.Limits.WorkflowFileUploadLimit,
			BatchCountLimit:         fileContext.Limits.BatchCountLimit,
		},
		ProduceLimits: &v1.RunProduceLimits{MaxOutputFiles: fileContext.ProduceLimits.MaxOutputFiles},
		Files:         files,
	}
	if !fileContext.ExpiresAt.IsZero() {
		result.ExpiresAt = fileContext.ExpiresAt.Unix()
	}
	return result
}

func runnerScopeAndRef(ctx context.Context, revision *v1.AssignedRevisionRef) (biz.RunnerScope, biz.AssignedRevisionRef, error) {
	scope, err := runnerScope(ctx)
	if err != nil {
		return biz.RunnerScope{}, biz.AssignedRevisionRef{}, mapRunnerControlError(err)
	}
	ref, err := assignedRevisionRefFromProto(revision)
	if err != nil {
		return biz.RunnerScope{}, biz.AssignedRevisionRef{}, mapRunnerControlError(err)
	}
	return scope, ref, nil
}

func assignedRevisionRefFromProto(ref *v1.AssignedRevisionRef) (biz.AssignedRevisionRef, error) {
	if ref == nil {
		return biz.AssignedRevisionRef{}, biz.ErrInvalidArgument
	}
	deploymentID, err := parseUUID(
		ref.GetDeploymentId(),
		v1.ErrorReason_APPDEPLOY_INVALID_DEPLOYMENT_ID.String(),
	)
	if err != nil {
		return biz.AssignedRevisionRef{}, err
	}
	revisionID, err := parseUUID(
		ref.GetRevisionId(),
		v1.ErrorReason_APPDEPLOY_INVALID_REVISION_ID.String(),
	)
	if err != nil {
		return biz.AssignedRevisionRef{}, err
	}
	result := biz.AssignedRevisionRef{
		DeploymentID:         deploymentID,
		RevisionID:           revisionID,
		AssignmentGeneration: ref.GetAssignmentGeneration(),
	}
	if err := result.Validate(); err != nil {
		return biz.AssignedRevisionRef{}, err
	}
	return result, nil
}

func runnerScope(ctx context.Context) (biz.RunnerScope, error) {
	scope, ok := controltoken.RunnerScopeFromContext(ctx)
	if !ok {
		return biz.RunnerScope{}, controltoken.ErrMissingBearerToken
	}
	return *scope, nil
}

func deploymentAssignmentToProto(deployment biz.DeploymentAssignment) *v1.DeploymentAssignment {
	result := &v1.DeploymentAssignment{
		TenantId:          deployment.TenantID.String(),
		AppId:             deployment.AppID.String(),
		EnvironmentId:     deployment.EnvironmentID.String(),
		DeploymentId:      deployment.DeploymentID.String(),
		ControlGeneration: deployment.ControlGeneration,
		Serving:           revisionAssignmentToProto(deployment.Serving),
		Preparing:         revisionAssignmentToProto(deployment.Preparing),
	}
	for _, retirement := range deployment.Retirements {
		result.Retirements = append(result.Retirements, &v1.RevisionRetirement{
			RetirementId:         retirement.RetirementID.String(),
			RevisionId:           retirement.RevisionID.String(),
			AssignmentGeneration: retirement.AssignmentGeneration,
		})
	}
	return result
}

func revisionAssignmentToProto(assignment *biz.RevisionAssignment) *v1.RevisionAssignment {
	if assignment == nil {
		return nil
	}
	return &v1.RevisionAssignment{
		RevisionId: assignment.RevisionID.String(),
		Generation: assignment.Generation,
	}
}

func bundleHeaderToProto(bundle *biz.RevisionBundle) *v1.BundleHeader {
	credentials := make([]*v1.RuntimeCredentialSlot, 0, len(bundle.Artifact.CredentialSlots))
	for _, credential := range bundle.Artifact.CredentialSlots {
		credentials = append(credentials, &v1.RuntimeCredentialSlot{
			ProviderId: credential.ProviderID,
			Category:   pluginCategoryToProto(credential.Category),
		})
	}
	env := make([]*v1.RuntimeEnvValue, 0, len(bundle.Env))
	for _, value := range bundle.Env {
		env = append(env, &v1.RuntimeEnvValue{
			Key:                    value.Key,
			Value:                  value.Value,
			ValueType:              envVarValueTypeToProto(value.Type),
			TemplateId:             value.TemplateID,
			PluginUniqueIdentifier: value.PluginUniqueIdentifier,
		})
	}
	templateSecretEnvNames := make([]*v1.TemplateSecretEnvName, 0, len(bundle.TemplateSecretEnvNames))
	for _, name := range bundle.TemplateSecretEnvNames {
		templateSecretEnvNames = append(templateSecretEnvNames, &v1.TemplateSecretEnvName{
			TemplateId: name.TemplateID,
			Key:        name.Key,
		})
	}
	templates := make([]*v1.WorkflowTemplateRef, 0, len(bundle.Artifact.WorkflowTemplates))
	for _, template := range bundle.Artifact.WorkflowTemplates {
		templates = append(templates, &v1.WorkflowTemplateRef{
			Id:               template.ID,
			SourceAppId:      template.SourceAppID,
			SourceAppName:    template.SourceAppName,
			SourceWorkflowId: template.SourceWorkflowID,
			SourceVersion:    template.SourceVersion,
			DslHash:          template.DSLHash,
		})
	}
	bindings := make([]*v1.WorkflowToolBinding, 0, len(bundle.Artifact.WorkflowToolBindings))
	for _, binding := range bundle.Artifact.WorkflowToolBindings {
		bindings = append(bindings, &v1.WorkflowToolBinding{
			CallerTemplateId: binding.CallerTemplateID,
			ToolNodeId:       binding.ToolNodeID,
			CalleeTemplateId: binding.CalleeTemplateID,
		})
	}
	return &v1.BundleHeader{
		TenantId:               bundle.TenantID.String(),
		WorkspaceName:          bundle.WorkspaceName,
		AppId:                  bundle.AppID.String(),
		AppName:                bundle.AppName,
		EnvironmentId:          bundle.EnvironmentID.String(),
		DeploymentId:           bundle.DeploymentID.String(),
		RevisionId:             bundle.RevisionID.String(),
		AssignmentGeneration:   bundle.AssignmentGeneration,
		SourceVersionId:        bundle.SourceVersionID.String(),
		SourceVersion:          bundle.SourceVersion,
		Kind:                   string(bundle.Kind),
		Credentials:            credentials,
		Env:                    env,
		SecretEnvNames:         bundle.SecretEnvNames,
		TemplateSecretEnvNames: templateSecretEnvNames,
		DslHash:                bundle.Artifact.DSLHash,
		FilePolicy:             filePolicyToProto(bundle.FilePolicy),
		WorkflowTemplates:      templates,
		WorkflowToolBindings:   bindings,
	}
}

func filePolicyToProto(policy *appdeploy.FilePolicy) *v1.FilePolicy {
	if policy == nil {
		return nil
	}
	variables := make([]*v1.FileVariablePolicy, 0, len(policy.FileVariables))
	for _, variable := range policy.FileVariables {
		variables = append(variables, &v1.FileVariablePolicy{
			Name:                     variable.Name,
			List:                     variable.List,
			MaxLength:                int64(variable.MaxLength),
			AllowedFileTypes:         variable.AllowedTypes,
			AllowedFileExtensions:    variable.AllowedExtensions,
			AllowedFileUploadMethods: variable.AllowedMethods,
		})
	}
	return &v1.FilePolicy{
		Enabled:                  policy.Enabled,
		NumberLimits:             int64(policy.NumberLimits),
		ImageNumberLimits:        int64(policy.ImageNumberLimits),
		AllowedFileTypes:         policy.AllowedTypes,
		AllowedFileExtensions:    policy.AllowedExtensions,
		AllowedFileUploadMethods: policy.AllowedMethods,
		FileVariables:            variables,
		PlainVariables:           policy.PlainVariables,
	}
}

type bundleChunkSender interface {
	Send(*v1.BundleChunk) error
}

func sendBundle(sender bundleChunkSender, bundle *biz.RevisionBundle) error {
	if err := sender.Send(&v1.BundleChunk{
		Value: &v1.BundleChunk_Header{Header: bundleHeaderToProto(bundle)},
	}); err != nil {
		return err
	}
	if err := sendDSL(bundle.Artifact.DSL, func(chunk []byte) error {
		return sender.Send(&v1.BundleChunk{Value: &v1.BundleChunk_Dsl{Dsl: chunk}})
	}); err != nil {
		return err
	}
	for _, template := range bundle.Artifact.WorkflowTemplates {
		if err := sendDSL(template.DSL, func(chunk []byte) error {
			return sender.Send(&v1.BundleChunk{Value: &v1.BundleChunk_WorkflowTemplate{
				WorkflowTemplate: &v1.WorkflowTemplateChunk{TemplateId: template.ID, Dsl: chunk},
			}})
		}); err != nil {
			return err
		}
	}
	return nil
}

func sendDSL(dsl []byte, send func([]byte) error) error {
	for offset := 0; offset < len(dsl); offset += bundleDSLChunkSize {
		if err := send(dsl[offset:min(offset+bundleDSLChunkSize, len(dsl))]); err != nil {
			return err
		}
	}
	return nil
}

func preparationFailureKindFromProto(value v1.PreparationFailureKind) (appdeploy.PreparationFailureKind, error) {
	switch value {
	case v1.PreparationFailureKind_PREPARATION_FAILURE_KIND_REVISION_INVALID:
		return appdeploy.PreparationFailureRevisionInvalid, nil
	case v1.PreparationFailureKind_PREPARATION_FAILURE_KIND_INPUT_INVALID:
		return appdeploy.PreparationFailureInputInvalid, nil
	case v1.PreparationFailureKind_PREPARATION_FAILURE_KIND_CREDENTIAL_UNAVAILABLE:
		return appdeploy.PreparationFailureCredentialUnavailable, nil
	case v1.PreparationFailureKind_PREPARATION_FAILURE_KIND_RUNTIME_UNAVAILABLE:
		return appdeploy.PreparationFailureRuntimeUnavailable, nil
	case v1.PreparationFailureKind_PREPARATION_FAILURE_KIND_INTERNAL:
		return appdeploy.PreparationFailureInternal, nil
	default:
		return "", biz.ErrInvalidArgument
	}
}
