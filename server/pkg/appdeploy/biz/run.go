package biz

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/dsl"
)

const (
	runFileGrantExpiryGrace = 5 * time.Minute
	maxRunFiles             = 100
	maxProducedRunFiles     = 50
)

type RunFileKind string

const (
	RunFileKindUpload RunFileKind = "upload"
	RunFileKindTool   RunFileKind = "tool"
)

func (k RunFileKind) Valid() bool {
	return k == RunFileKindUpload || k == RunFileKindTool
}

type RunFileRef struct {
	ID   uuid.UUID
	Kind RunFileKind
}

type RunFile struct {
	ID        uuid.UUID
	Kind      RunFileKind
	Name      string
	Extension string
	MIMEType  string
	Size      int64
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

type BeginRunCmd struct {
	AssignedRevisionRef
	Principal    RunPrincipal
	Files        []RunFileRef
	DeadlineUnix int64
	Chat         *BeginChatTurnCmd
}

type RunFileContext struct {
	Grant         string
	ExpiresAt     time.Time
	Limits        RunFileLimits
	ProduceLimits RunProduceLimits
	Files         []RunFile
}

type RunAdmission struct {
	Files RunFileContext
	Chat  *ChatTurnContext
}

type RunUsecaseParams struct {
	Environments  EnvironmentRepo
	Deployments   DeploymentRepo
	Revisions     DeploymentRevisionRepo
	Retirements   RevisionRetirementRepo
	Artifacts     ArtifactRepo
	Issuer        *FileGrantIssuer
	ChatTurns     *ChatTurnUsecase
	RuntimePolicy appdeploy.RuntimePolicy
}

type RunUsecase struct {
	environments     EnvironmentRepo
	deployments      DeploymentRepo
	revisions        DeploymentRevisionRepo
	retirements      RevisionRetirementRepo
	artifacts        ArtifactRepo
	issuer           *FileGrantIssuer
	chatTurns        *ChatTurnUsecase
	maxExecutionTime time.Duration
}

func NewRunUsecase(params RunUsecaseParams) *RunUsecase {
	return &RunUsecase{
		environments:     params.Environments,
		deployments:      params.Deployments,
		revisions:        params.Revisions,
		retirements:      params.Retirements,
		artifacts:        params.Artifacts,
		issuer:           params.Issuer,
		chatTurns:        params.ChatTurns,
		maxExecutionTime: params.RuntimePolicy.WorkflowMaxExecutionTime,
	}
}

func (uc *RunUsecase) BeginRun(
	ctx context.Context,
	scope RunnerScope,
	cmd BeginRunCmd,
) (*RunAdmission, error) {
	now := timeNow()
	runDeadline := time.Unix(cmd.DeadlineUnix, 0).UTC()
	if err := validateBeginRun(cmd, runDeadline, now, uc.maxExecutionTime); err != nil {
		return nil, err
	}
	grantTTL := runDeadline.Sub(now) + runFileGrantExpiryGrace
	deployment, revision, err := uc.authorizeBeginRun(ctx, scope, cmd.AssignedRevisionRef)
	if err != nil {
		return nil, err
	}
	target, err := runTarget(revision, cmd)
	if err != nil {
		return nil, err
	}
	subject, err := newSubject(deployment.EnvironmentID, cmd.Principal)
	if err != nil {
		return nil, err
	}

	var turn *preparedChatTurn
	var chat *ChatTurnContext
	if cmd.Chat != nil {
		turn, err = uc.chatTurns.prepare(ctx, deployment, subject, *cmd.Chat, target.MemoryMessageLimit)
		if err != nil {
			return nil, err
		}
		if turn.isNewConversation {
			seed, err := uc.initialConversation(ctx, revision)
			if err != nil {
				return nil, err
			}
			turn.seed(seed)
		}
		chat = &turn.chat
		if target.FilePolicy != nil && !target.FilePolicy.Enabled {
			dropHistoryFiles(chat)
		}
	}

	grant, err := uc.issuer.MintRunGrant(ctx, RunGrantCmd{
		TenantID:      deployment.TenantID,
		AppID:         deployment.AppID,
		Subject:       subject.encoded,
		IsAnonymous:   subject.isAnonymous,
		RunDeadline:   runDeadline,
		TTL:           grantTTL,
		Files:         cmd.Files,
		OptionalFiles: historyFileRefs(chat, cmd.Files),
	})
	if err != nil {
		return nil, err
	}

	if err := uc.confirmRevisionStillAssigned(ctx, scope, cmd.AssignedRevisionRef); err != nil {
		return nil, err
	}
	// Open the turn last: every check that can refuse the run runs before it,
	// so a refused admission leaves no unanswered message row for the next
	// turn's history.
	if turn != nil {
		if chat, err = uc.chatTurns.open(ctx, turn); err != nil {
			return nil, err
		}
	}
	keepHistoryFiles(chat, slices.Concat(grant.Files, grant.OptionalFiles))
	return &RunAdmission{
		Files: RunFileContext{
			Grant:         grant.Grant,
			ExpiresAt:     grant.ExpiresAt,
			Limits:        grant.Limits,
			ProduceLimits: runProduceLimits(),
			Files:         grant.Files,
		},
		Chat: chat,
	}, nil
}

func (uc *RunUsecase) initialConversation(
	ctx context.Context,
	revision *DeploymentRevision,
) (conversationSeed, error) {
	artifact, err := uc.artifacts.Get(ctx, revision.Target.ArtifactID)
	if err != nil {
		return conversationSeed{}, err
	}
	parsed, err := dsl.ParseApp(artifact.DSL)
	if err != nil {
		return conversationSeed{}, err
	}
	variables := make([]*ConversationVariable, 0, len(parsed.ConversationVariables))
	declared := make(map[string]struct{}, len(parsed.ConversationVariables))
	for _, ref := range parsed.ConversationVariables {
		if _, duplicate := declared[ref.Name]; duplicate {
			return conversationSeed{}, fmt.Errorf("conversation variable %q is declared more than once: %w", ref.Name, dsl.ErrInvalidDSL)
		}
		declared[ref.Name] = struct{}{}
		if !validConversationVariableValue(ref.ValueType, ref.Value) {
			return conversationSeed{}, fmt.Errorf("conversation variable %q has invalid %s value: %w", ref.Name, ref.ValueType, dsl.ErrInvalidDSL)
		}
		data, err := json.Marshal(ref.Value)
		if err != nil {
			return conversationSeed{}, fmt.Errorf("encode conversation variable %q: %w", ref.Name, dsl.ErrInvalidDSL)
		}
		description := ref.Description
		variables = append(variables, &ConversationVariable{
			ID:          uuid.New(),
			Name:        ref.Name,
			ValueType:   ref.ValueType,
			Data:        string(data),
			Description: &description,
		})
	}
	return conversationSeed{variables: variables, introduction: parsed.OpeningStatement}, nil
}

// CommitChatTurn closes the message row a BeginRun chat segment opened. Unlike
// the begin side it holds the runner to the rows alone: a run cancelled after
// its revision retired still has to say how it ended.
func (uc *RunUsecase) CommitChatTurn(
	ctx context.Context,
	scope RunnerScope,
	cmd CommitChatTurnCmd,
) error {
	if err := cmd.Validate(); err != nil {
		return err
	}
	deployment, err := uc.authorizeCommit(ctx, scope, cmd.AssignedRevisionRef)
	if err != nil {
		return err
	}
	return uc.chatTurns.commit(ctx, DeploymentRef{
		TenantID:      deployment.TenantID,
		AppID:         deployment.AppID,
		EnvironmentID: deployment.EnvironmentID,
	}, cmd)
}

func (uc *RunUsecase) authorizeCommit(
	ctx context.Context,
	scope RunnerScope,
	ref AssignedRevisionRef,
) (*Deployment, error) {
	deployment, revision, err := resolveAssignedRevision(ctx, uc.deployments, uc.revisions, scope, ref)
	if err != nil {
		return nil, err
	}
	if err := requireAssignedGeneration(ctx, uc.retirements, deployment, revision, ref); err != nil {
		return nil, err
	}
	return deployment, nil
}

func (uc *RunUsecase) authorizeBeginRun(
	ctx context.Context,
	scope RunnerScope,
	ref AssignedRevisionRef,
) (*Deployment, *DeploymentRevision, error) {
	if err := requireRuntimeEnvironment(ctx, uc.environments, scope.EnvironmentID); err != nil {
		return nil, nil, err
	}
	deployment, revision, err := resolveAssignedRevision(ctx, uc.deployments, uc.revisions, scope, ref)
	if err != nil {
		return nil, nil, err
	}
	if err := authorizeAssignedRevision(ctx, uc.retirements, deployment, revision, ref, false); err != nil {
		return nil, nil, err
	}
	return deployment, revision, nil
}

// runTarget makes a chat segment and a chatflow revision imply each other, and
// returns the target the turn is answered against. A workflow run carrying a
// chat segment would open a conversation for an app that has none, and a
// chatflow run without one has no query to answer; the runner checks the same
// rule, but the revision's kind is only authoritative here.
func runTarget(
	revision *DeploymentRevision,
	cmd BeginRunCmd,
) (*DeploymentTarget, error) {
	if revision.Target == nil {
		return nil, ErrRevisionNotFound
	}
	if (revision.Target.Kind == appdeploy.KindChatflow) != (cmd.Chat != nil) {
		return nil, ErrInvalidArgument
	}
	return revision.Target, nil
}

func (uc *RunUsecase) confirmRevisionStillAssigned(
	ctx context.Context,
	scope RunnerScope,
	ref AssignedRevisionRef,
) error {
	return confirmRevisionStillAssigned(
		ctx,
		uc.environments,
		uc.deployments,
		uc.revisions,
		uc.retirements,
		scope.EnvironmentID,
		ref,
		false,
	)
}

// dropHistoryFiles blanks the attachments of every replayed turn. Dify reads
// the app's file upload feature again while it rebuilds the history, so an
// owner who turns uploads off stops the attachments of past turns too, not
// only the ones a new turn may carry. See core/memory/token_buffer_memory.py.
func dropHistoryFiles(chat *ChatTurnContext) {
	if chat == nil {
		return
	}
	for i := range chat.History {
		chat.History[i].Files = nil
	}
}

// historyFileRefs walks the history newest turn first, so the oldest files
// are the ones dropped when the batch is full. Files this run already names
// strictly are left out: one ref may only appear once.
func historyFileRefs(chat *ChatTurnContext, strict []RunFileRef) []RunFileRef {
	if chat == nil {
		return nil
	}
	seen := make(map[uuid.UUID]struct{}, len(strict))
	for _, file := range strict {
		seen[file.ID] = struct{}{}
	}
	var refs []RunFileRef
	for i := len(chat.History) - 1; i >= 0; i-- {
		for _, file := range chat.History[i].Files {
			kind := RunFileKind(file.Kind)
			if file.FileID == uuid.Nil || !kind.Valid() {
				continue
			}
			if _, ok := seen[file.FileID]; ok {
				continue
			}
			seen[file.FileID] = struct{}{}
			refs = append(refs, RunFileRef{ID: file.FileID, Kind: kind})
			if len(refs) == maxRunFiles {
				return refs
			}
		}
	}
	return refs
}

// keepHistoryFiles drops the descriptors Dify no longer recognises, which is
// all a lenient check amounts to: an expired attachment shortens an old turn
// instead of failing the new one.
func keepHistoryFiles(chat *ChatTurnContext, granted []RunFile) {
	if chat == nil {
		return
	}
	kept := make(map[uuid.UUID]struct{}, len(granted))
	for _, file := range granted {
		kept[file.ID] = struct{}{}
	}
	for i, turn := range chat.History {
		var files []ChatMessageFile
		for _, file := range turn.Files {
			if _, ok := kept[file.FileID]; ok {
				files = append(files, file)
			}
		}
		chat.History[i].Files = files
	}
}

func runProduceLimits() RunProduceLimits {
	return RunProduceLimits{MaxOutputFiles: maxProducedRunFiles}
}

func validateBeginRun(cmd BeginRunCmd, deadline, now time.Time, maxExecutionTime time.Duration) error {
	if cmd.AssignedRevisionRef.Validate() != nil || len(cmd.Files) > maxRunFiles {
		return ErrInvalidArgument
	}
	if !deadline.After(now) || deadline.After(now.Add(maxExecutionTime)) {
		return ErrInvalidArgument
	}
	// A turn without a task id cannot be told apart from the retry of another,
	// which is the whole of BeginRun's idempotency.
	if cmd.Chat != nil && (cmd.Chat.Query == "" ||
		cmd.Chat.TaskID == "" ||
		len(cmd.Chat.TaskID) > maxChatTaskIDBytes) {
		return ErrInvalidArgument
	}
	seen := make(map[uuid.UUID]struct{}, len(cmd.Files))
	for _, file := range cmd.Files {
		if file.ID == uuid.Nil || !file.Kind.Valid() {
			return ErrInvalidArgument
		}
		if _, ok := seen[file.ID]; ok {
			return ErrInvalidArgument
		}
		seen[file.ID] = struct{}{}
	}
	return nil
}
