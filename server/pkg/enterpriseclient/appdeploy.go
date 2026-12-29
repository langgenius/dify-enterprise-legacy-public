package enterpriseclient

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	kerrors "github.com/go-kratos/kratos/v3/errors"
	"github.com/google/uuid"
	"golang.org/x/sync/singleflight"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/structpb"

	appdeployv1 "github.com/langgenius/dify-enterprise/pkg/apis/appdeploy/v1"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
)

const (
	defaultAppDeployTimeout     = 10 * time.Second
	appDeployTokenRefreshWindow = 30 * time.Second
	maxRunnerBatchItems         = 1000
)

var (
	ErrClientClosed           = kerrors.InternalServer("ENTERPRISE_CLIENT_CLOSED", "enterprise client is closed")
	ErrInvalidAppDeployConfig = kerrors.InternalServer("APPDEPLOY_CLIENT_INVALID_CONFIG", "invalid appdeploy client config")
	ErrInvalidAppDeployData   = kerrors.InternalServer("APPDEPLOY_CLIENT_INVALID_DATA", "invalid appdeploy response")
	ErrInvalidAppDeployInput  = kerrors.BadRequest("APPDEPLOY_CLIENT_INVALID_INPUT", "invalid appdeploy request")
	ErrBundleMissing          = kerrors.InternalServer("APPDEPLOY_CLIENT_BUNDLE_MISSING", "appdeploy revision bundle is missing")
	ErrBundleCorrupted        = kerrors.InternalServer("APPDEPLOY_CLIENT_BUNDLE_CORRUPTED", "appdeploy revision bundle DSL integrity check failed")
)

type DeploymentAssignment struct {
	TenantID          string
	AppID             string
	EnvironmentID     string
	DeploymentID      string
	ControlGeneration int64
	Serving           *RevisionAssignment
	Preparing         *RevisionAssignment
	Retirements       []RevisionRetirement
}

type RevisionAssignment struct {
	RevisionID string
	Generation int64
}

type RevisionRetirement struct {
	RetirementID         string
	RevisionID           string
	AssignmentGeneration int64
}

type DesiredAssignments struct {
	AssignmentRevision int64
	Deployments        []DeploymentAssignment
}

type ReconcileDirective string

const (
	ReconcileDirectiveApply ReconcileDirective = "APPLY"
	ReconcileDirectiveDrain ReconcileDirective = "DRAIN"
)

type ReconcileResponse struct {
	ServerTime           time.Time
	RuntimePolicy        appdeploy.RuntimePolicy
	ReceiptsAcknowledged bool
	Directive            ReconcileDirective
	Assignments          DesiredAssignments
}

type AssignmentResidency string

const (
	AssignmentResidencyResident AssignmentResidency = "RESIDENT"
	AssignmentResidencyLoading  AssignmentResidency = "LOADING"
	AssignmentResidencyFailed   AssignmentResidency = "FAILED"
)

// ServingObservation is what the runner holds for one deployment's serving
// revision right now, as opposed to the receipts in RunnerReceiptBatch, which
// are consumed once.
type ServingObservation struct {
	DeploymentID string
	RevisionID   string
	Residency    AssignmentResidency
	FailureStage string
	Message      string
}

type AppliedRunnerState struct {
	AssignmentRevision int64
	RuntimePolicy      *appdeploy.RuntimePolicy
	Observed           []ServingObservation
}

type AssignedRevisionRef struct {
	TenantID      string
	AppID         string
	EnvironmentID string
	DeploymentID  string
	RevisionID    string
	Generation    int64
}

type PreparationReceipt struct {
	Revision       AssignedRevisionRef
	Failure        *appdeploy.PreparationFailureKind
	FailureMessage string
}

type RunnerReceiptBatch struct {
	Preparations []PreparationReceipt
}

type RuntimeEnvValue struct {
	// TemplateID scopes the value to the workflow tool template that froze it,
	// and is empty for the deployed workflow itself.
	TemplateID             string
	Key                    string
	Value                  string
	ValueType              appdeploy.EnvVarValueType
	PluginUniqueIdentifier string
}

type TemplateSecretEnvName struct {
	TemplateID string
	Key        string
}

type TemplateSecretEnv struct {
	TemplateID string
	Key        string
	Value      string
}

type CredentialSlot struct {
	ProviderID string
	Category   appdeploy.PluginCategory
}

type RevisionBundle struct {
	TenantID               string
	WorkspaceName          string
	AppID                  string
	AppName                string
	EnvironmentID          string
	DeploymentID           string
	RevisionID             string
	SourceVersionID        string
	SourceVersion          string
	Kind                   appdeploy.Kind
	DSL                    []byte
	Environment            []RuntimeEnvValue
	CredentialSlots        []CredentialSlot
	SecretEnvNames         []string
	TemplateSecretEnvNames []TemplateSecretEnvName
	FilePolicy             *appdeploy.FilePolicy
	// WorkflowTemplates are the workflows this revision's tool nodes call,
	// frozen at deploy time and delivered here so a run never asks dify for one.
	WorkflowTemplates    []appdeploy.WorkflowTemplate
	WorkflowToolBindings []appdeploy.WorkflowToolBinding
}

type Credential struct {
	ProviderID string
	Category   appdeploy.PluginCategory
	Payload    []byte
}

type RunSecrets struct {
	SecretEnv         map[string]string
	TemplateSecretEnv []TemplateSecretEnv
	Credentials       []Credential
}

const (
	RunPrincipalWebAppEndUser  = "webapp_end_user"
	RunPrincipalServiceAPIUser = "service_api_user"

	RunFileKindUpload = "upload"
	RunFileKindTool   = "tool"

	maxBeginRunFiles      = 100
	maxBeginRunUserBytes  = 512
	maxChatTaskIDBytes    = 255
	maxCommitChatFiles    = 150
	maxCommitChatVariable = 100

	ChatTurnStatusNormal  = "normal"
	ChatTurnStatusStopped = "stopped"
	ChatTurnStatusError   = "error"

	ChatMessageFileBelongsToUser      = "user"
	ChatMessageFileBelongsToAssistant = "assistant"
)

type RunFileRef struct {
	ID   string
	Kind string
}

type BeginRunChat struct {
	ParentMessageID *string
	ConversationID  string
	Query           string
	Inputs          map[string]any
	TaskID          string
}

type RunPrincipal struct {
	Type           string
	EndUserID      string
	ServiceAPIUser string
	Anonymous      bool
}

type BeginRunRequest struct {
	Revision  AssignedRevisionRef
	Principal RunPrincipal
	Files     []RunFileRef
	Deadline  time.Time
	Chat      *BeginRunChat
}

type RunFileLimits struct {
	FileSizeLimit           int64
	ImageFileSizeLimit      int64
	AudioFileSizeLimit      int64
	VideoFileSizeLimit      int64
	WorkflowFileUploadLimit int64
	BatchCountLimit         int64
}

type RunProduceLimits struct {
	MaxOutputFiles int64
}

type RunFile struct {
	ID        string
	Kind      string
	Name      string
	Extension string
	MIMEType  string
	Size      int64
}

type RunFileContext struct {
	Grant         string
	ExpiresAt     time.Time
	Limits        RunFileLimits
	ProduceLimits RunProduceLimits
	Files         []RunFile
}

type ChatMessageFile struct {
	ID        string
	Kind      string
	Name      string
	Extension string
	MIMEType  string
	Size      int64
	BelongsTo string
}

type ChatVariable struct {
	Name      string
	ValueType string
	Data      string
}

type ChatHistoryTurn struct {
	Query  string
	Answer string
	Files  []ChatMessageFile
}

type ChatTurnContext struct {
	ConversationID string
	MessageID      string
	DialogueCount  int64
	History        []ChatHistoryTurn
	Variables      []ChatVariable
}

type RunAdmission struct {
	Files RunFileContext
	Chat  *ChatTurnContext
}

type CommitChatTurnRequest struct {
	Revision        AssignedRevisionRef
	MessageID       string
	Status          string
	Answer          string
	Error           string
	TotalTokens     int64
	Usage           map[string]any
	Files           []ChatMessageFile
	VariableUpdates []ChatVariable
}

type BeginRunErrorKind string

const (
	BeginRunInvalidArgument BeginRunErrorKind = "invalid_argument"
	BeginRunNotFound        BeginRunErrorKind = "not_found"
	BeginRunRevisionRetired BeginRunErrorKind = "revision_retired"
	BeginRunUnavailable     BeginRunErrorKind = "unavailable"
)

type BeginRunError struct {
	Kind  BeginRunErrorKind
	Cause error
}

func (e *BeginRunError) Error() string {
	if e == nil || e.Cause == nil {
		return "begin run failed"
	}
	return e.Cause.Error()
}

func (e *BeginRunError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Cause
}

// AppDeployClient owns the AppRunner control connection and access token.
type AppDeployClient struct {
	joinToken     string
	joinTokenFile string
	timeout       time.Duration

	mu       sync.Mutex
	conn     *grpc.ClientConn
	rpc      appdeployv1.RunnerControlServiceClient
	closed   bool
	token    string
	expires  time.Time
	tokenSet bool
	tokens   singleflight.Group
}

// NewAppDeploy validates configuration and creates an AppRunner control client.
func NewAppDeploy(cfg AppDeployConfig) (*AppDeployClient, error) {
	if strings.TrimSpace(cfg.Endpoint) == "" {
		return nil, ErrInvalidAppDeployConfig
	}
	if configuredSources(
		strings.TrimSpace(cfg.JoinToken) != "",
		strings.TrimSpace(cfg.JoinTokenFile) != "",
	) != 1 {
		return nil, ErrInvalidAppDeployConfig
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = defaultAppDeployTimeout
	}
	target, transportCredentials, err := appDeployDialTarget(strings.TrimSpace(cfg.Endpoint))
	if err != nil {
		return nil, err
	}
	conn, err := grpc.NewClient(target, grpc.WithTransportCredentials(transportCredentials))
	if err != nil {
		return nil, fmt.Errorf("create appdeploy gRPC client: %w", err)
	}
	return &AppDeployClient{
		joinToken:     strings.TrimSpace(cfg.JoinToken),
		joinTokenFile: strings.TrimSpace(cfg.JoinTokenFile),
		timeout:       cfg.Timeout,
		conn:          conn,
		rpc:           appdeployv1.NewRunnerControlServiceClient(conn),
	}, nil
}

func (c *AppDeployClient) Close() {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	c.closed = true
	conn := c.conn
	c.conn = nil
	c.rpc = nil
	c.mu.Unlock()
	if conn != nil {
		_ = conn.Close()
	}
}

func (c *AppDeployClient) rpcClient() (appdeployv1.RunnerControlServiceClient, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return nil, ErrClientClosed
	}
	return c.rpc, nil
}

func (c *AppDeployClient) readJoinToken() (string, error) {
	if c.joinToken != "" {
		return c.joinToken, nil
	}
	data, err := os.ReadFile(c.joinTokenFile)
	if err != nil {
		return "", fmt.Errorf("read appdeploy join token: %w", err)
	}
	token := strings.TrimSpace(string(data))
	if token == "" {
		return "", ErrInvalidAppDeployConfig
	}
	return token, nil
}

func (c *AppDeployClient) Reconcile(
	ctx context.Context,
	applied AppliedRunnerState,
	receipts RunnerReceiptBatch,
) (ReconcileResponse, error) {
	if err := validateRunnerReceipts(applied.AssignmentRevision, receipts); err != nil {
		return ReconcileResponse{}, err
	}
	if err := validateServingObservations(applied.Observed); err != nil {
		return ReconcileResponse{}, err
	}
	return withAccessToken(ctx, c, func(ctx context.Context) (ReconcileResponse, error) {
		rpc, err := c.rpcClient()
		if err != nil {
			return ReconcileResponse{}, err
		}
		ctx, cancel := c.callContext(ctx)
		defer cancel()
		reported := make([]*appdeployv1.RunnerReceipt, 0, len(receipts.Preparations))
		for _, preparation := range receipts.Preparations {
			ref := assignedRevisionRefToProto(preparation.Revision)
			result := &appdeployv1.PreparationReceipt{Revision: ref}
			if preparation.Failure == nil {
				result.Outcome = &appdeployv1.PreparationReceipt_Succeeded{Succeeded: &emptypb.Empty{}}
			} else {
				result.Outcome = &appdeployv1.PreparationReceipt_Failed{
					Failed: &appdeployv1.PreparationFailure{
						Kind:    preparationFailureKindToProto(*preparation.Failure),
						Message: preparation.FailureMessage,
					},
				}
			}
			reported = append(reported, &appdeployv1.RunnerReceipt{
				Receipt: &appdeployv1.RunnerReceipt_Preparation{Preparation: result},
			})
		}
		response, err := rpc.Reconcile(ctx, &appdeployv1.ReconcileRequest{
			Applied: &appdeployv1.AppliedRunnerState{
				AssignmentRevision: applied.AssignmentRevision,
				RuntimePolicy:      runtimePolicyToProto(applied.RuntimePolicy),
			},
			Observed: servingObservationsToProto(applied.Observed),
			Receipts: reported,
		})
		if err != nil {
			return ReconcileResponse{}, err
		}
		return reconcileResponseFromProto(response)
	})
}

func (c *AppDeployClient) FetchRevisionBundle(
	ctx context.Context,
	revision AssignedRevisionRef,
) (RevisionBundle, error) {
	if err := validateAssignedRevisionRef(revision); err != nil {
		return RevisionBundle{}, err
	}
	return withAccessToken(ctx, c, func(ctx context.Context) (RevisionBundle, error) {
		rpc, err := c.rpcClient()
		if err != nil {
			return RevisionBundle{}, err
		}
		ctx, cancel := c.callContext(ctx)
		defer cancel()
		stream, err := rpc.FetchRevisionBundle(ctx, &appdeployv1.FetchRevisionBundleRequest{
			Revision: assignedRevisionRefToProto(revision),
		})
		if err != nil {
			return RevisionBundle{}, err
		}
		return revisionBundleFromStream(stream, revision)
	})
}

func (c *AppDeployClient) ResolveRevisionSecrets(
	ctx context.Context,
	revision AssignedRevisionRef,
) (RunSecrets, error) {
	if err := validateAssignedRevisionRef(revision); err != nil {
		return RunSecrets{}, err
	}
	return withAccessToken(ctx, c, func(ctx context.Context) (RunSecrets, error) {
		rpc, err := c.rpcClient()
		if err != nil {
			return RunSecrets{}, err
		}
		ctx, cancel := c.callContext(ctx)
		defer cancel()
		response, err := rpc.ResolveRevisionSecrets(ctx, &appdeployv1.ResolveRevisionSecretsRequest{
			Revision: assignedRevisionRefToProto(revision),
		})
		if err != nil {
			return RunSecrets{}, err
		}
		return revisionSecretsFromProto(response)
	})
}

func (c *AppDeployClient) BeginRun(
	ctx context.Context,
	request BeginRunRequest,
) (*RunAdmission, error) {
	if err := validateBeginRunRequest(request); err != nil {
		return nil, err
	}
	files := make([]*appdeployv1.RunFileRef, 0, len(request.Files))
	for _, file := range request.Files {
		files = append(files, &appdeployv1.RunFileRef{Id: file.ID, Kind: file.Kind})
	}
	chat, err := beginRunChatToProto(request.Chat)
	if err != nil {
		return nil, err
	}
	admission, err := withAccessToken(ctx, c, func(ctx context.Context) (*RunAdmission, error) {
		rpc, err := c.rpcClient()
		if err != nil {
			return nil, err
		}
		ctx, cancel := c.callContext(ctx)
		defer cancel()
		response, err := rpc.BeginRun(ctx, &appdeployv1.BeginRunRequest{
			Revision:      assignedRevisionRefToProto(request.Revision),
			PrincipalId:   request.Principal.EndUserID,
			PrincipalType: request.Principal.Type,
			IsAnonymous:   request.Principal.Anonymous,
			User:          request.Principal.ServiceAPIUser,
			Files:         files,
			DeadlineUnix:  request.Deadline.Unix(),
			Chat:          chat,
		})
		if err != nil {
			return nil, err
		}
		fileContext, err := runFileContextFromProto(response, request.Files)
		if err != nil {
			return nil, err
		}
		chatContext, err := chatTurnContextFromProto(response.GetChat(), request.Chat != nil)
		if err != nil {
			return nil, err
		}
		return &RunAdmission{Files: fileContext, Chat: chatContext}, nil
	})
	if err != nil {
		return nil, newBeginRunError(err)
	}
	return admission, nil
}

// CommitChatTurn is safe to retry: the control plane treats a turn that is
// already closed as this call having landed.
func (c *AppDeployClient) CommitChatTurn(ctx context.Context, request CommitChatTurnRequest) error {
	if err := validateCommitChatTurnRequest(request); err != nil {
		return err
	}
	usage, err := structOrNil(request.Usage)
	if err != nil {
		return ErrInvalidAppDeployInput
	}
	_, err = withAccessToken(ctx, c, func(ctx context.Context) (*emptypb.Empty, error) {
		rpc, err := c.rpcClient()
		if err != nil {
			return nil, err
		}
		ctx, cancel := c.callContext(ctx)
		defer cancel()
		_, err = rpc.CommitChatTurn(ctx, &appdeployv1.CommitChatTurnRequest{
			Revision:        assignedRevisionRefToProto(request.Revision),
			MessageId:       request.MessageID,
			Status:          request.Status,
			Answer:          request.Answer,
			Error:           request.Error,
			TotalTokens:     request.TotalTokens,
			Usage:           usage,
			Files:           chatFilesToProto(request.Files),
			VariableUpdates: chatVariablesToProto(request.VariableUpdates),
		})
		return nil, err
	})
	return err
}

func beginRunChatToProto(chat *BeginRunChat) (*appdeployv1.BeginRunChat, error) {
	if chat == nil {
		return nil, nil
	}
	inputs, err := structOrNil(chat.Inputs)
	if err != nil {
		return nil, ErrInvalidAppDeployInput
	}
	return &appdeployv1.BeginRunChat{
		ConversationId:  chat.ConversationID,
		ParentMessageId: chat.ParentMessageID,
		Query:           chat.Query,
		Inputs:          inputs,
		TaskId:          chat.TaskID,
	}, nil
}

func structOrNil(value map[string]any) (*structpb.Struct, error) {
	if len(value) == 0 {
		return nil, nil
	}
	return structpb.NewStruct(value)
}

func chatFilesToProto(files []ChatMessageFile) []*appdeployv1.ChatMessageFile {
	out := make([]*appdeployv1.ChatMessageFile, 0, len(files))
	for _, file := range files {
		out = append(out, &appdeployv1.ChatMessageFile{
			Id:        file.ID,
			Kind:      file.Kind,
			Name:      file.Name,
			Size:      file.Size,
			Extension: file.Extension,
			MimeType:  file.MIMEType,
			BelongsTo: file.BelongsTo,
		})
	}
	return out
}

func chatVariablesToProto(variables []ChatVariable) []*appdeployv1.ChatVariable {
	out := make([]*appdeployv1.ChatVariable, 0, len(variables))
	for _, variable := range variables {
		out = append(out, &appdeployv1.ChatVariable{
			Name:      variable.Name,
			ValueType: variable.ValueType,
			Data:      variable.Data,
		})
	}
	return out
}

func chatTurnContextFromProto(value *appdeployv1.ChatTurnContext, wanted bool) (*ChatTurnContext, error) {
	if !wanted {
		return nil, nil
	}
	if value == nil || !validUUID(value.GetConversationId()) || !validUUID(value.GetMessageId()) {
		return nil, ErrInvalidAppDeployData
	}
	history := make([]ChatHistoryTurn, 0, len(value.GetHistory()))
	for _, turn := range value.GetHistory() {
		history = append(history, ChatHistoryTurn{
			Query:  turn.GetQuery(),
			Answer: turn.GetAnswer(),
			Files:  chatFilesFromProto(turn.GetFiles()),
		})
	}
	variables := make([]ChatVariable, 0, len(value.GetConversationVariables()))
	for _, variable := range value.GetConversationVariables() {
		variables = append(variables, ChatVariable{
			Name:      variable.GetName(),
			ValueType: variable.GetValueType(),
			Data:      variable.GetData(),
		})
	}
	return &ChatTurnContext{
		ConversationID: value.GetConversationId(),
		MessageID:      value.GetMessageId(),
		DialogueCount:  value.GetDialogueCount(),
		History:        history,
		Variables:      variables,
	}, nil
}

func chatFilesFromProto(files []*appdeployv1.ChatMessageFile) []ChatMessageFile {
	out := make([]ChatMessageFile, 0, len(files))
	for _, file := range files {
		out = append(out, ChatMessageFile{
			ID:        file.GetId(),
			Kind:      file.GetKind(),
			Name:      file.GetName(),
			Extension: file.GetExtension(),
			MIMEType:  file.GetMimeType(),
			Size:      file.GetSize(),
			BelongsTo: file.GetBelongsTo(),
		})
	}
	return out
}

func newBeginRunError(err error) *BeginRunError {
	kind := BeginRunUnavailable
	switch status.Code(err) {
	case codes.InvalidArgument:
		kind = BeginRunInvalidArgument
	case codes.NotFound:
		kind = BeginRunNotFound
	case codes.FailedPrecondition:
		if kerrors.Reason(err) != appdeployv1.ErrorReason_APPDEPLOY_REVISION_RETIRED.String() {
			break
		}
		kind = BeginRunRevisionRetired
	}
	return &BeginRunError{Kind: kind, Cause: err}
}

func withAccessToken[T any](ctx context.Context, c *AppDeployClient, call func(context.Context) (T, error)) (T, error) {
	var zero T
	token, err := c.accessToken(ctx)
	if err != nil {
		return zero, err
	}
	value, err := call(withBearerToken(ctx, token))
	if !IsUnauthenticated(err) {
		return value, err
	}
	c.invalidateToken(token)
	token, err = c.accessToken(ctx)
	if err != nil {
		return zero, err
	}
	return call(withBearerToken(ctx, token))
}

func (c *AppDeployClient) accessToken(ctx context.Context) (string, error) {
	c.mu.Lock()
	if c.tokenSet && c.expires.After(time.Now().Add(appDeployTokenRefreshWindow)) {
		token := c.token
		c.mu.Unlock()
		return token, nil
	}
	c.mu.Unlock()

	result := c.tokens.DoChan("appdeploy-token", func() (any, error) {
		c.mu.Lock()
		if c.tokenSet && c.expires.After(time.Now().Add(appDeployTokenRefreshWindow)) {
			token := c.token
			c.mu.Unlock()
			return token, nil
		}
		c.mu.Unlock()
		return c.exchangeToken(ctx)
	})
	select {
	case value := <-result:
		if value.Err != nil {
			return "", value.Err
		}
		return value.Val.(string), nil
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

func (c *AppDeployClient) exchangeToken(ctx context.Context) (string, error) {
	joinToken, err := c.readJoinToken()
	if err != nil {
		return "", err
	}
	rpc, err := c.rpcClient()
	if err != nil {
		return "", err
	}
	ctx, cancel := c.callContext(context.WithoutCancel(ctx))
	defer cancel()
	response, err := rpc.ExchangeToken(ctx, &appdeployv1.ExchangeTokenRequest{JoinToken: joinToken})
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(response.GetAccessToken()) == "" ||
		response.GetExpiresAt() == nil || response.GetExpiresAt().CheckValid() != nil {
		return "", ErrInvalidAppDeployData
	}
	expires := response.GetExpiresAt().AsTime()
	if !expires.After(time.Now()) {
		return "", ErrInvalidAppDeployData
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return "", ErrClientClosed
	}
	c.token = response.GetAccessToken()
	c.expires = expires
	c.tokenSet = true
	return c.token, nil
}

func (c *AppDeployClient) invalidateToken(token string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.token == token {
		c.token = ""
		c.expires = time.Time{}
		c.tokenSet = false
	}
}

func (c *AppDeployClient) callContext(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(ctx, c.timeout)
}

func reconcileResponseFromProto(response *appdeployv1.ReconcileResponse) (ReconcileResponse, error) {
	if response == nil ||
		response.GetServerTime() == nil ||
		response.GetServerTime().CheckValid() != nil {
		return ReconcileResponse{}, ErrInvalidAppDeployData
	}
	policy, err := runtimePolicyFromProto(response.GetRuntimePolicy())
	if err != nil {
		return ReconcileResponse{}, err
	}
	result := ReconcileResponse{
		ServerTime:           response.GetServerTime().AsTime().UTC(),
		RuntimePolicy:        policy,
		ReceiptsAcknowledged: response.GetReceiptsAcknowledged(),
	}
	switch desired := response.GetDesired().(type) {
	case *appdeployv1.ReconcileResponse_Apply:
		assignments, err := desiredAssignmentsFromProto(desired.Apply)
		if err != nil {
			return ReconcileResponse{}, err
		}
		result.Directive = ReconcileDirectiveApply
		result.Assignments = assignments
	case *appdeployv1.ReconcileResponse_Drain:
		result.Directive = ReconcileDirectiveDrain
	default:
		return ReconcileResponse{}, ErrInvalidAppDeployData
	}
	return result, nil
}

func desiredAssignmentsFromProto(value *appdeployv1.DesiredAssignments) (DesiredAssignments, error) {
	if value == nil || value.GetAssignmentRevision() < 1 {
		return DesiredAssignments{}, ErrInvalidAppDeployData
	}
	assignments := DesiredAssignments{
		AssignmentRevision: value.GetAssignmentRevision(),
		Deployments:        make([]DeploymentAssignment, 0, len(value.GetDeployments())),
	}
	seen := make(map[string]struct{}, len(value.GetDeployments()))
	for _, item := range value.GetDeployments() {
		state, err := deploymentAssignmentFromProto(item)
		if err != nil {
			return DesiredAssignments{}, err
		}
		if _, duplicate := seen[state.DeploymentID]; duplicate {
			return DesiredAssignments{}, ErrInvalidAppDeployData
		}
		seen[state.DeploymentID] = struct{}{}
		assignments.Deployments = append(assignments.Deployments, state)
	}
	return assignments, nil
}

func deploymentAssignmentFromProto(value *appdeployv1.DeploymentAssignment) (DeploymentAssignment, error) {
	if value == nil {
		return DeploymentAssignment{}, ErrInvalidAppDeployData
	}
	state := DeploymentAssignment{
		TenantID:          value.GetTenantId(),
		AppID:             value.GetAppId(),
		EnvironmentID:     value.GetEnvironmentId(),
		DeploymentID:      value.GetDeploymentId(),
		ControlGeneration: value.GetControlGeneration(),
	}
	state.Serving = revisionAssignmentFromProto(value.GetServing())
	state.Preparing = revisionAssignmentFromProto(value.GetPreparing())
	for _, retirement := range value.GetRetirements() {
		mapped, err := revisionRetirementFromProto(retirement)
		if err != nil {
			return DeploymentAssignment{}, err
		}
		state.Retirements = append(state.Retirements, mapped)
	}
	if err := validateDeploymentAssignment(state); err != nil {
		return DeploymentAssignment{}, err
	}
	return state, nil
}

func revisionAssignmentFromProto(value *appdeployv1.RevisionAssignment) *RevisionAssignment {
	if value == nil {
		return nil
	}
	return &RevisionAssignment{RevisionID: value.GetRevisionId(), Generation: value.GetGeneration()}
}

func revisionRetirementFromProto(value *appdeployv1.RevisionRetirement) (RevisionRetirement, error) {
	if value == nil {
		return RevisionRetirement{}, ErrInvalidAppDeployData
	}
	retirement := RevisionRetirement{
		RetirementID:         value.GetRetirementId(),
		RevisionID:           value.GetRevisionId(),
		AssignmentGeneration: value.GetAssignmentGeneration(),
	}
	if !validUUID(retirement.RetirementID) ||
		!validUUID(retirement.RevisionID) ||
		retirement.AssignmentGeneration < 1 {
		return RevisionRetirement{}, ErrInvalidAppDeployData
	}
	return retirement, nil
}

func runtimePolicyFromProto(value *appdeployv1.RuntimePolicy) (appdeploy.RuntimePolicy, error) {
	if value == nil ||
		value.GetMaxExecutionTimeMs() <= 0 ||
		value.GetMaxExecutionTimeMs() > appdeploy.MaxWorkflowExecutionTime.Milliseconds() ||
		value.GetMaxExecutionSteps() < 0 {
		return appdeploy.RuntimePolicy{}, ErrInvalidAppDeployData
	}
	steps := value.GetMaxExecutionSteps()
	if steps == 0 {
		// An enterprise that predates the step limit leaves it unset.
		steps = appdeploy.DefaultWorkflowMaxExecutionSteps
	}
	return appdeploy.RuntimePolicy{
		WorkflowMaxExecutionTime:  time.Duration(value.GetMaxExecutionTimeMs()) * time.Millisecond,
		WorkflowMaxExecutionSteps: steps,
	}, nil
}

func runtimePolicyToProto(value *appdeploy.RuntimePolicy) *appdeployv1.RuntimePolicy {
	if value == nil {
		return nil
	}
	return &appdeployv1.RuntimePolicy{
		MaxExecutionTimeMs: value.WorkflowMaxExecutionTime.Milliseconds(),
		MaxExecutionSteps:  value.WorkflowMaxExecutionSteps,
	}
}

func revisionBundleFromStream(stream interface {
	Recv() (*appdeployv1.BundleChunk, error)
}, assigned AssignedRevisionRef) (RevisionBundle, error) {
	var header *appdeployv1.BundleHeader
	dsl := make([]byte, 0)
	templates := map[string][]byte{}
	for {
		chunk, err := stream.Recv()
		if err == io.EOF {
			break
		}
		if err != nil {
			return RevisionBundle{}, err
		}
		switch value := chunk.GetValue().(type) {
		case *appdeployv1.BundleChunk_Header:
			if header != nil || len(dsl) != 0 || value.Header == nil {
				return RevisionBundle{}, ErrInvalidAppDeployData
			}
			header = value.Header
		case *appdeployv1.BundleChunk_Dsl:
			if header == nil {
				return RevisionBundle{}, ErrInvalidAppDeployData
			}
			dsl = append(dsl, value.Dsl...)
		case *appdeployv1.BundleChunk_WorkflowTemplate:
			if header == nil || value.WorkflowTemplate == nil {
				return RevisionBundle{}, ErrInvalidAppDeployData
			}
			id := value.WorkflowTemplate.GetTemplateId()
			templates[id] = append(templates[id], value.WorkflowTemplate.GetDsl()...)
		default:
			return RevisionBundle{}, ErrInvalidAppDeployData
		}
	}
	if header == nil {
		return RevisionBundle{}, ErrBundleMissing
	}
	return revisionBundleFromHeader(header, assigned, dsl, templates)
}

func revisionBundleFromHeader(
	header *appdeployv1.BundleHeader,
	assigned AssignedRevisionRef,
	dsl []byte,
	templateDSL map[string][]byte,
) (RevisionBundle, error) {
	if header.GetTenantId() != assigned.TenantID ||
		header.GetAppId() != assigned.AppID ||
		header.GetEnvironmentId() != assigned.EnvironmentID ||
		header.GetDeploymentId() != assigned.DeploymentID ||
		header.GetRevisionId() != assigned.RevisionID ||
		header.GetAssignmentGeneration() != assigned.Generation {
		return RevisionBundle{}, ErrInvalidAppDeployData
	}
	if !validUUID(header.GetSourceVersionId()) ||
		strings.TrimSpace(header.GetSourceVersion()) == "" ||
		!appdeploy.Kind(header.GetKind()).Valid() {
		return RevisionBundle{}, ErrInvalidAppDeployData
	}
	if header.GetDslHash() != appdeploy.DSLHash(dsl) {
		return RevisionBundle{}, ErrBundleCorrupted
	}
	templates, bindings, err := workflowDependenciesFromProto(header, templateDSL)
	if err != nil {
		return RevisionBundle{}, err
	}
	templateIDs := make(map[string]struct{}, len(templates))
	for _, template := range templates {
		templateIDs[template.ID] = struct{}{}
	}
	environment := make([]RuntimeEnvValue, 0, len(header.GetEnv()))
	for _, value := range header.GetEnv() {
		valueType, err := envVarValueTypeFromProto(value.GetValueType())
		pluginUniqueIdentifier := strings.TrimSpace(value.GetPluginUniqueIdentifier())
		if err != nil || valueType == appdeploy.EnvVarValueTypeSecret || strings.TrimSpace(value.GetKey()) == "" {
			return RevisionBundle{}, ErrInvalidAppDeployData
		}
		if valueType != appdeploy.EnvVarValueTypeLLM && pluginUniqueIdentifier != "" {
			return RevisionBundle{}, ErrInvalidAppDeployData
		}
		templateID := value.GetTemplateId()
		if _, ok := templateIDs[templateID]; !ok && templateID != "" {
			return RevisionBundle{}, ErrInvalidAppDeployData
		}
		environment = append(environment, RuntimeEnvValue{
			TemplateID:             templateID,
			Key:                    value.GetKey(),
			Value:                  value.GetValue(),
			ValueType:              valueType,
			PluginUniqueIdentifier: pluginUniqueIdentifier,
		})
	}
	credentialSlots := make([]CredentialSlot, 0, len(header.GetCredentials()))
	for _, slot := range header.GetCredentials() {
		category, err := pluginCategoryFromProto(slot.GetCategory())
		if err != nil || strings.TrimSpace(slot.GetProviderId()) == "" {
			return RevisionBundle{}, ErrInvalidAppDeployData
		}
		credentialSlots = append(credentialSlots, CredentialSlot{ProviderID: slot.GetProviderId(), Category: category})
	}
	secretNames := make([]string, 0, len(header.GetSecretEnvNames()))
	for _, name := range header.GetSecretEnvNames() {
		if strings.TrimSpace(name) == "" {
			return RevisionBundle{}, ErrInvalidAppDeployData
		}
		secretNames = append(secretNames, name)
	}
	templateSecretNames := make([]TemplateSecretEnvName, 0, len(header.GetTemplateSecretEnvNames()))
	for _, name := range header.GetTemplateSecretEnvNames() {
		if _, ok := templateIDs[name.GetTemplateId()]; !ok || strings.TrimSpace(name.GetKey()) == "" {
			return RevisionBundle{}, ErrInvalidAppDeployData
		}
		templateSecretNames = append(templateSecretNames, TemplateSecretEnvName{
			TemplateID: name.GetTemplateId(),
			Key:        name.GetKey(),
		})
	}
	return RevisionBundle{
		TenantID:               header.GetTenantId(),
		WorkspaceName:          header.GetWorkspaceName(),
		AppID:                  header.GetAppId(),
		AppName:                header.GetAppName(),
		EnvironmentID:          header.GetEnvironmentId(),
		DeploymentID:           header.GetDeploymentId(),
		RevisionID:             header.GetRevisionId(),
		SourceVersionID:        header.GetSourceVersionId(),
		SourceVersion:          header.GetSourceVersion(),
		Kind:                   appdeploy.Kind(header.GetKind()),
		DSL:                    dsl,
		Environment:            environment,
		CredentialSlots:        credentialSlots,
		SecretEnvNames:         secretNames,
		TemplateSecretEnvNames: templateSecretNames,
		FilePolicy:             filePolicyFromProto(header.GetFilePolicy()),
		WorkflowTemplates:      templates,
		WorkflowToolBindings:   bindings,
	}, nil
}

// workflowDependenciesFromProto pairs the templates the header declares with
// the bytes the stream carried. A template's id is re-derived rather than
// trusted, because it names the file the runner writes the bytes into, and
// nothing outside the header may name one.
func workflowDependenciesFromProto(
	header *appdeployv1.BundleHeader,
	templateDSL map[string][]byte,
) ([]appdeploy.WorkflowTemplate, []appdeploy.WorkflowToolBinding, error) {
	declared := header.GetWorkflowTemplates()
	byID := make(map[string]struct{}, len(declared))
	for _, ref := range declared {
		if _, ok := byID[ref.GetId()]; ok {
			return nil, nil, ErrInvalidAppDeployData
		}
		byID[ref.GetId()] = struct{}{}
	}
	for id := range templateDSL {
		if _, ok := byID[id]; !ok {
			return nil, nil, ErrInvalidAppDeployData
		}
	}
	templates := make([]appdeploy.WorkflowTemplate, 0, len(declared))
	for _, ref := range declared {
		template := appdeploy.WorkflowTemplate{
			ID:               ref.GetId(),
			SourceAppID:      ref.GetSourceAppId(),
			SourceAppName:    ref.GetSourceAppName(),
			SourceWorkflowID: ref.GetSourceWorkflowId(),
			SourceVersion:    ref.GetSourceVersion(),
			DSL:              templateDSL[ref.GetId()],
			DSLHash:          ref.GetDslHash(),
		}
		if template.ID != appdeploy.NewWorkflowTemplateID(template.SourceAppID, template.SourceWorkflowID, template.DSLHash) {
			return nil, nil, ErrInvalidAppDeployData
		}
		if template.DSLHash != template.ComputeDSLHash() {
			return nil, nil, ErrBundleCorrupted
		}
		templates = append(templates, template)
	}
	bindings := make([]appdeploy.WorkflowToolBinding, 0, len(header.GetWorkflowToolBindings()))
	seen := make(map[appdeploy.WorkflowToolBinding]struct{}, len(header.GetWorkflowToolBindings()))
	for _, value := range header.GetWorkflowToolBindings() {
		binding := appdeploy.WorkflowToolBinding{
			CallerTemplateID: value.GetCallerTemplateId(),
			ToolNodeID:       value.GetToolNodeId(),
			CalleeTemplateID: value.GetCalleeTemplateId(),
		}
		if binding.ToolNodeID == "" {
			return nil, nil, ErrInvalidAppDeployData
		}
		if _, ok := byID[binding.CalleeTemplateID]; !ok {
			return nil, nil, ErrInvalidAppDeployData
		}
		if _, ok := byID[binding.CallerTemplateID]; !ok && binding.CallerTemplateID != "" {
			return nil, nil, ErrInvalidAppDeployData
		}
		if _, ok := seen[binding]; ok {
			return nil, nil, ErrInvalidAppDeployData
		}
		seen[binding] = struct{}{}
		bindings = append(bindings, binding)
	}
	return templates, bindings, nil
}

func filePolicyFromProto(policy *appdeployv1.FilePolicy) *appdeploy.FilePolicy {
	if policy == nil {
		return nil
	}
	variables := make([]appdeploy.FileVariablePolicy, 0, len(policy.GetFileVariables()))
	for _, variable := range policy.GetFileVariables() {
		variables = append(variables, appdeploy.FileVariablePolicy{
			Name:              variable.GetName(),
			List:              variable.GetList(),
			MaxLength:         int(variable.GetMaxLength()),
			AllowedTypes:      variable.GetAllowedFileTypes(),
			AllowedExtensions: variable.GetAllowedFileExtensions(),
			AllowedMethods:    variable.GetAllowedFileUploadMethods(),
		})
	}
	return &appdeploy.FilePolicy{
		Enabled:           policy.GetEnabled(),
		NumberLimits:      int(policy.GetNumberLimits()),
		ImageNumberLimits: int(policy.GetImageNumberLimits()),
		AllowedTypes:      policy.GetAllowedFileTypes(),
		AllowedExtensions: policy.GetAllowedFileExtensions(),
		AllowedMethods:    policy.GetAllowedFileUploadMethods(),
		FileVariables:     variables,
		PlainVariables:    policy.GetPlainVariables(),
	}
}

func revisionSecretsFromProto(response *appdeployv1.ResolveRevisionSecretsResponse) (RunSecrets, error) {
	if response == nil {
		return RunSecrets{}, ErrInvalidAppDeployData
	}
	credentials := make([]Credential, 0, len(response.GetCredentials()))
	for _, value := range response.GetCredentials() {
		if strings.TrimSpace(value.GetProviderId()) == "" {
			return RunSecrets{}, ErrInvalidAppDeployData
		}
		category, err := pluginCategoryFromProto(value.GetCategory())
		if err != nil {
			return RunSecrets{}, err
		}
		credentials = append(credentials, Credential{
			ProviderID: value.GetProviderId(),
			Category:   category,
			Payload:    bytes.Clone(value.GetPayload()),
		})
	}
	templateSecretEnv := make([]TemplateSecretEnv, 0, len(response.GetTemplateSecretEnv()))
	for _, secret := range response.GetTemplateSecretEnv() {
		if strings.TrimSpace(secret.GetTemplateId()) == "" || strings.TrimSpace(secret.GetKey()) == "" {
			return RunSecrets{}, ErrInvalidAppDeployData
		}
		templateSecretEnv = append(templateSecretEnv, TemplateSecretEnv{
			TemplateID: secret.GetTemplateId(),
			Key:        secret.GetKey(),
			Value:      secret.GetValue(),
		})
	}
	return RunSecrets{
		SecretEnv:         maps.Clone(response.GetSecretEnv()),
		TemplateSecretEnv: templateSecretEnv,
		Credentials:       credentials,
	}, nil
}

func validateDeploymentAssignment(state DeploymentAssignment) error {
	for _, value := range []string{state.TenantID, state.AppID, state.EnvironmentID, state.DeploymentID} {
		if !validUUID(value) {
			return ErrInvalidAppDeployData
		}
	}
	if state.ControlGeneration < 1 {
		return ErrInvalidAppDeployData
	}
	roles := []*RevisionAssignment{state.Serving, state.Preparing}
	seen := make(map[string]struct{}, len(roles))
	for _, assignment := range roles {
		if assignment == nil {
			continue
		}
		if !validUUID(assignment.RevisionID) || assignment.Generation < 1 {
			return ErrInvalidAppDeployData
		}
		if _, duplicate := seen[assignment.RevisionID]; duplicate {
			return ErrInvalidAppDeployData
		}
		seen[assignment.RevisionID] = struct{}{}
	}
	for _, retirement := range state.Retirements {
		if !validUUID(retirement.RetirementID) ||
			!validUUID(retirement.RevisionID) ||
			retirement.AssignmentGeneration < 1 {
			return ErrInvalidAppDeployData
		}
		if _, duplicate := seen[retirement.RevisionID]; duplicate {
			return ErrInvalidAppDeployData
		}
		seen[retirement.RevisionID] = struct{}{}
	}
	return nil
}

func validateAssignedRevisionRef(revision AssignedRevisionRef) error {
	for _, value := range []string{
		revision.TenantID,
		revision.AppID,
		revision.EnvironmentID,
		revision.DeploymentID,
		revision.RevisionID,
	} {
		if !validUUID(value) {
			return ErrInvalidAppDeployInput
		}
	}
	if revision.Generation < 1 {
		return ErrInvalidAppDeployInput
	}
	return nil
}

func validateRunnerReceipts(appliedAssignmentRevision int64, receipts RunnerReceiptBatch) error {
	if appliedAssignmentRevision < 0 ||
		len(receipts.Preparations) > maxRunnerBatchItems {
		return ErrInvalidAppDeployInput
	}
	seenPreparations := make(map[string]struct{}, len(receipts.Preparations))
	for _, preparation := range receipts.Preparations {
		if err := validateAssignedRevisionRef(preparation.Revision); err != nil {
			return err
		}
		if preparation.Failure != nil && !preparation.Failure.Valid() {
			return ErrInvalidAppDeployInput
		}
		key := preparation.Revision.DeploymentID + "\x00" +
			preparation.Revision.RevisionID + "\x00" +
			strconv.FormatInt(preparation.Revision.Generation, 10)
		if _, exists := seenPreparations[key]; exists {
			return ErrInvalidAppDeployInput
		}
		seenPreparations[key] = struct{}{}
	}
	return nil
}

func validateServingObservations(observations []ServingObservation) error {
	if len(observations) > maxRunnerBatchItems {
		return ErrInvalidAppDeployInput
	}
	seen := make(map[string]struct{}, len(observations))
	for _, observation := range observations {
		if !validUUID(observation.DeploymentID) || !validUUID(observation.RevisionID) {
			return ErrInvalidAppDeployInput
		}
		switch observation.Residency {
		case AssignmentResidencyResident, AssignmentResidencyLoading, AssignmentResidencyFailed:
		default:
			return ErrInvalidAppDeployInput
		}
		key := observation.DeploymentID + "\x00" + observation.RevisionID
		if _, exists := seen[key]; exists {
			return ErrInvalidAppDeployInput
		}
		seen[key] = struct{}{}
	}
	return nil
}

func servingObservationsToProto(observations []ServingObservation) []*appdeployv1.ServingObservation {
	if len(observations) == 0 {
		return nil
	}
	out := make([]*appdeployv1.ServingObservation, 0, len(observations))
	for _, observation := range observations {
		out = append(out, &appdeployv1.ServingObservation{
			DeploymentId: observation.DeploymentID,
			RevisionId:   observation.RevisionID,
			State:        assignmentResidencyToProto(observation.Residency),
			FailureStage: observation.FailureStage,
			Message:      appdeploy.TruncateFailureMessage(observation.Message),
		})
	}
	return out
}

func assignmentResidencyToProto(residency AssignmentResidency) appdeployv1.AssignmentResidency {
	switch residency {
	case AssignmentResidencyResident:
		return appdeployv1.AssignmentResidency_ASSIGNMENT_RESIDENCY_RESIDENT
	case AssignmentResidencyLoading:
		return appdeployv1.AssignmentResidency_ASSIGNMENT_RESIDENCY_LOADING
	case AssignmentResidencyFailed:
		return appdeployv1.AssignmentResidency_ASSIGNMENT_RESIDENCY_FAILED
	default:
		return appdeployv1.AssignmentResidency_ASSIGNMENT_RESIDENCY_UNSPECIFIED
	}
}

func validateBeginRunRequest(request BeginRunRequest) error {
	if validateAssignedRevisionRef(request.Revision) != nil ||
		len(request.Principal.ServiceAPIUser) > maxBeginRunUserBytes ||
		len(request.Files) > maxBeginRunFiles ||
		request.Deadline.IsZero() {
		return ErrInvalidAppDeployInput
	}
	switch request.Principal.Type {
	case RunPrincipalWebAppEndUser:
		if !validUUID(request.Principal.EndUserID) {
			return ErrInvalidAppDeployInput
		}
	case RunPrincipalServiceAPIUser:
		if strings.TrimSpace(request.Principal.ServiceAPIUser) == "" {
			return ErrInvalidAppDeployInput
		}
	default:
		return ErrInvalidAppDeployInput
	}
	seen := make(map[string]struct{}, len(request.Files))
	for _, file := range request.Files {
		if !validUUID(file.ID) || (file.Kind != RunFileKindUpload && file.Kind != RunFileKindTool) {
			return ErrInvalidAppDeployInput
		}
		if _, ok := seen[file.ID]; ok {
			return ErrInvalidAppDeployInput
		}
		seen[file.ID] = struct{}{}
	}
	if chat := request.Chat; chat != nil {
		if strings.TrimSpace(chat.Query) == "" {
			return ErrInvalidAppDeployInput
		}
		// The task id is what lets a retried BeginRun rejoin the turn it
		// already opened instead of opening a second one.
		if chat.TaskID == "" || len(chat.TaskID) > maxChatTaskIDBytes {
			return ErrInvalidAppDeployInput
		}
		if chat.ParentMessageID != nil {
			if _, err := uuid.Parse(*chat.ParentMessageID); err != nil {
				return ErrInvalidAppDeployInput
			}
		}
		if chat.ConversationID != "" && !validUUID(chat.ConversationID) {
			return ErrInvalidAppDeployInput
		}
	}
	return nil
}

func validateCommitChatTurnRequest(request CommitChatTurnRequest) error {
	statuses := map[string]bool{
		ChatTurnStatusNormal:  true,
		ChatTurnStatusStopped: true,
		ChatTurnStatusError:   true,
	}
	if validateAssignedRevisionRef(request.Revision) != nil ||
		!validUUID(request.MessageID) ||
		!statuses[request.Status] ||
		len(request.Files) > maxCommitChatFiles ||
		len(request.VariableUpdates) > maxCommitChatVariable {
		return ErrInvalidAppDeployInput
	}
	for _, file := range request.Files {
		if !validUUID(file.ID) ||
			(file.Kind != RunFileKindUpload && file.Kind != RunFileKindTool) ||
			(file.BelongsTo != ChatMessageFileBelongsToUser && file.BelongsTo != ChatMessageFileBelongsToAssistant) {
			return ErrInvalidAppDeployInput
		}
	}
	for _, variable := range request.VariableUpdates {
		if strings.TrimSpace(variable.Name) == "" {
			return ErrInvalidAppDeployInput
		}
	}
	return nil
}

func runFileContextFromProto(response *appdeployv1.BeginRunResponse, requested []RunFileRef) (RunFileContext, error) {
	value := response.GetFileContext()
	if value == nil {
		return RunFileContext{}, ErrInvalidAppDeployData
	}
	if value.GetGrant() == "" || value.GetExpiresAt() <= 0 || len(value.GetFiles()) != len(requested) {
		return RunFileContext{}, ErrInvalidAppDeployData
	}
	requestedByID := make(map[string]RunFileRef, len(requested))
	for _, ref := range requested {
		requestedByID[ref.ID] = ref
	}
	files := make([]RunFile, 0, len(value.GetFiles()))
	for _, file := range value.GetFiles() {
		ref, ok := requestedByID[file.GetId()]
		if !ok || ref.Kind != file.GetKind() ||
			strings.TrimSpace(file.GetName()) == "" ||
			strings.TrimSpace(file.GetMimeType()) == "" ||
			file.GetSize() < 0 {
			return RunFileContext{}, ErrInvalidAppDeployData
		}
		delete(requestedByID, file.GetId())
		files = append(files, RunFile{
			ID:        file.GetId(),
			Kind:      file.GetKind(),
			Name:      file.GetName(),
			Extension: file.GetExtension(),
			MIMEType:  file.GetMimeType(),
			Size:      file.GetSize(),
		})
	}
	limits := value.GetLimits()
	return RunFileContext{
		Grant:     value.GetGrant(),
		ExpiresAt: time.Unix(value.GetExpiresAt(), 0).UTC(),
		Limits: RunFileLimits{
			FileSizeLimit:           limits.GetFileSizeLimit(),
			ImageFileSizeLimit:      limits.GetImageFileSizeLimit(),
			AudioFileSizeLimit:      limits.GetAudioFileSizeLimit(),
			VideoFileSizeLimit:      limits.GetVideoFileSizeLimit(),
			WorkflowFileUploadLimit: limits.GetWorkflowFileUploadLimit(),
			BatchCountLimit:         limits.GetBatchCountLimit(),
		},
		ProduceLimits: RunProduceLimits{MaxOutputFiles: value.GetProduceLimits().GetMaxOutputFiles()},
		Files:         files,
	}, nil
}

func validUUID(value string) bool {
	_, err := uuid.Parse(value)
	return err == nil
}

func pluginCategoryFromProto(category appdeployv1.PluginCategory) (appdeploy.PluginCategory, error) {
	switch category {
	case appdeployv1.PluginCategory_PLUGIN_CATEGORY_MODEL:
		return appdeploy.PluginCategoryModel, nil
	case appdeployv1.PluginCategory_PLUGIN_CATEGORY_TOOL:
		return appdeploy.PluginCategoryTool, nil
	default:
		return "", ErrInvalidAppDeployData
	}
}

func envVarValueTypeFromProto(valueType appdeployv1.EnvVarValueType) (appdeploy.EnvVarValueType, error) {
	switch valueType {
	case appdeployv1.EnvVarValueType_ENV_VAR_VALUE_TYPE_STRING:
		return appdeploy.EnvVarValueTypeString, nil
	case appdeployv1.EnvVarValueType_ENV_VAR_VALUE_TYPE_NUMBER:
		return appdeploy.EnvVarValueTypeNumber, nil
	case appdeployv1.EnvVarValueType_ENV_VAR_VALUE_TYPE_SECRET:
		return appdeploy.EnvVarValueTypeSecret, nil
	case appdeployv1.EnvVarValueType_ENV_VAR_VALUE_TYPE_LLM:
		return appdeploy.EnvVarValueTypeLLM, nil
	default:
		return "", ErrInvalidAppDeployData
	}
}

func assignedRevisionRefToProto(value AssignedRevisionRef) *appdeployv1.AssignedRevisionRef {
	return &appdeployv1.AssignedRevisionRef{
		DeploymentId:         value.DeploymentID,
		RevisionId:           value.RevisionID,
		AssignmentGeneration: value.Generation,
	}
}

func preparationFailureKindToProto(value appdeploy.PreparationFailureKind) appdeployv1.PreparationFailureKind {
	switch value {
	case appdeploy.PreparationFailureRevisionInvalid:
		return appdeployv1.PreparationFailureKind_PREPARATION_FAILURE_KIND_REVISION_INVALID
	case appdeploy.PreparationFailureInputInvalid:
		return appdeployv1.PreparationFailureKind_PREPARATION_FAILURE_KIND_INPUT_INVALID
	case appdeploy.PreparationFailureCredentialUnavailable:
		return appdeployv1.PreparationFailureKind_PREPARATION_FAILURE_KIND_CREDENTIAL_UNAVAILABLE
	case appdeploy.PreparationFailureRuntimeUnavailable:
		return appdeployv1.PreparationFailureKind_PREPARATION_FAILURE_KIND_RUNTIME_UNAVAILABLE
	case appdeploy.PreparationFailureInternal:
		return appdeployv1.PreparationFailureKind_PREPARATION_FAILURE_KIND_INTERNAL
	default:
		return appdeployv1.PreparationFailureKind_PREPARATION_FAILURE_KIND_UNSPECIFIED
	}
}

func withBearerToken(ctx context.Context, token string) context.Context {
	return metadata.AppendToOutgoingContext(ctx, "authorization", "Bearer "+token)
}

func configuredSources(values ...bool) int {
	var count int
	for _, configured := range values {
		if configured {
			count++
		}
	}
	return count
}

func appDeployDialTarget(endpoint string) (string, credentials.TransportCredentials, error) {
	switch {
	case strings.HasPrefix(endpoint, "http://"):
		return strings.TrimPrefix(endpoint, "http://"), insecure.NewCredentials(), nil
	case strings.HasPrefix(endpoint, "grpc://"):
		return strings.TrimPrefix(endpoint, "grpc://"), insecure.NewCredentials(), nil
	case strings.HasPrefix(endpoint, "https://"):
		endpoint = strings.TrimPrefix(endpoint, "https://")
	case strings.HasPrefix(endpoint, "grpcs://"):
		endpoint = strings.TrimPrefix(endpoint, "grpcs://")
	}
	transportCredentials, err := appDeployTLSCredentials()
	if err != nil {
		return "", nil, err
	}
	return endpoint, transportCredentials, nil
}

func appDeployTLSCredentials() (credentials.TransportCredentials, error) {
	config := &tls.Config{MinVersion: tls.VersionTLS12}
	certPath := strings.TrimSpace(os.Getenv("APP_RUNNER_CONTROL_TLS_CLIENT_CERT"))
	keyPath := strings.TrimSpace(os.Getenv("APP_RUNNER_CONTROL_TLS_CLIENT_KEY"))
	if (certPath == "") != (keyPath == "") {
		return nil, fmt.Errorf("%w: APP_RUNNER_CONTROL_TLS_CLIENT_CERT and APP_RUNNER_CONTROL_TLS_CLIENT_KEY must both be set", ErrInvalidAppDeployConfig)
	}
	if certPath != "" {
		cert, err := tls.LoadX509KeyPair(certPath, keyPath)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrInvalidAppDeployConfig, err)
		}
		config.Certificates = []tls.Certificate{cert}
	}
	return credentials.NewTLS(config), nil
}

func IsUnauthenticated(err error) bool {
	return status.Code(err) == codes.Unauthenticated
}

func IsCredentialGone(err error) bool {
	return kerrors.Reason(err) == appdeployv1.ErrorReason_APPDEPLOY_CREDENTIAL_GONE.String()
}

func IsTransient(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	return status.Code(err) == codes.Unavailable || status.Code(err) == codes.DeadlineExceeded
}
