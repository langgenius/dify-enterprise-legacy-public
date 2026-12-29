package biz

import (
	"context"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/data"
	"github.com/langgenius/dify-enterprise/pkg/pagination"
	"github.com/langgenius/dify-enterprise/pkg/util/ptr"
)

type EnvironmentConvergeRequester interface {
	RequestEnvironmentConverge(environmentID uuid.UUID)
}

type Environment struct {
	ID          uuid.UUID
	Name        string
	Description string
	Mode        appdeploy.EnvironmentMode
	Backend     appdeploy.EnvironmentBackend
	Namespace   string

	CPUPool      appdeploy.MilliCPU
	MaxMemoryMiB *int64

	Status        appdeploy.EnvironmentStatus
	StatusMessage string

	LastError *EnvironmentError

	AssignmentRevision int64
	Version            int

	CreatedBy uuid.UUID
	CreatedAt time.Time
	UpdatedAt time.Time
}

type EnvironmentError struct {
	Code    string
	Message string
}

type EnvironmentRepo interface {
	data.AttachableTransactionalRepository[EnvironmentTxRepo]

	AppRunnerEnvCPUAllocated(ctx context.Context) (appdeploy.MilliCPU, error)

	Get(ctx context.Context, id uuid.UUID) (*Environment, error)

	List(ctx context.Context, filter ListEnvironmentsFilter) ([]*Environment, error)

	ListPaged(ctx context.Context, filter ListEnvironmentsFilter, page pagination.PageOption) ([]*Environment, int, error)

	CASStatus(ctx context.Context, id uuid.UUID, expectedVersion int, newStatus appdeploy.EnvironmentStatus, statusMsg string, lastErr *EnvironmentError) error

	ListUnfinished(ctx context.Context) ([]*Environment, error)
	ListReadyEnvironmentIDs(ctx context.Context) ([]uuid.UUID, error)
}

type EnvironmentTxRepo interface {
	Create(ctx context.Context, e *Environment, cpuLimit appdeploy.MilliCPU) error
	Update(ctx context.Context, cmd UpdateEnvironmentCmd) (EnvironmentChange, error)
	UpdateWithinAppRunnerCPUQuota(ctx context.Context, cmd UpdateEnvironmentCmd, limit appdeploy.MilliCPU) (EnvironmentChange, error)
	RetryFailedWithinAppRunnerCPUQuota(ctx context.Context, id uuid.UUID, limit appdeploy.MilliCPU) (*Environment, error)
	GetForUpdate(ctx context.Context, id uuid.UUID) (*Environment, error)
}

type EnvironmentPoolUsage struct {
	OccupiedCPU appdeploy.MilliCPU
	AppCount    int
}

type EnvironmentPoolComposition struct {
	EnvironmentPoolUsage
	TopApps       []EnvironmentPoolShare
	OtherCPU      appdeploy.MilliCPU
	OtherAppCount int
}

type EnvironmentPoolShare struct {
	AppID       uuid.UUID
	AppName     string
	IsolatedCPU appdeploy.MilliCPU
}

type ListEnvironmentsFilter struct {
	EnvironmentID   uuid.UUID
	Name            string
	Status          appdeploy.EnvironmentStatus
	Mode            appdeploy.EnvironmentMode
	Namespace       string
	ExcludeDeleting bool
}

type ConnectionResult struct {
	OK bool

	Message string
}

// EnvironmentPlacement is where environments run when the request does not say:
// the backend this deployment can provision into, and the namespace a Kubernetes
// environment lands in. It is a fact about the topology enterprise itself runs
// in, so it is resolved once at startup rather than probed per request.
type EnvironmentPlacement struct {
	Backend                   appdeploy.EnvironmentBackend
	Namespace                 string
	ArbitraryNamespaceEnabled bool
}

type CreateEnvironmentCmd struct {
	CreatedBy   uuid.UUID
	Name        string
	Description string
	Mode        appdeploy.EnvironmentMode
	Backend     appdeploy.EnvironmentBackend

	CPUPool      appdeploy.MilliCPU
	MaxMemoryMiB *int64
	Namespace    string
}

type UpdateEnvironmentCmd struct {
	ID          uuid.UUID
	Name        *string
	Description *string

	CPUPool      *appdeploy.MilliCPU
	MaxMemoryMiB *int64
	// ClearMaxMemoryMiB removes a stored ceiling, leaving the runner at the size
	// its CPU implies. It cannot ride on MaxMemoryMiB: this is a patch, where a
	// nil pointer already means "leave this alone".
	ClearMaxMemoryMiB bool
}

// Empty reports whether the command asks for nothing at all.
func (c UpdateEnvironmentCmd) Empty() bool {
	return c.Name == nil &&
		c.Description == nil &&
		c.CPUPool == nil &&
		c.MaxMemoryMiB == nil &&
		!c.ClearMaxMemoryMiB
}

// Validate checks the patch independently of the environment it will update.
func (c UpdateEnvironmentCmd) Validate() error {
	if c.ID == uuid.Nil {
		return ErrInvalidArgument
	}
	if c.Name != nil && strings.TrimSpace(*c.Name) == "" {
		return ErrInvalidArgument
	}
	return nil
}

type EnvironmentChange struct {
	From Environment
	To   Environment
}

func (change EnvironmentChange) Changed() bool {
	return change.From.Description != change.To.Description || change.RunnerSpecChanged()
}

func (change EnvironmentChange) RunnerSpecChanged() bool {
	return change.From.Name != change.To.Name ||
		change.From.CPUPool != change.To.CPUPool ||
		!equalMaxMemoryMiB(change.From.MaxMemoryMiB, change.To.MaxMemoryMiB)
}

func (change EnvironmentChange) CPUPoolGrew() bool {
	return change.To.CPUPool > change.From.CPUPool
}

func (change EnvironmentChange) DividedCPUPoolShrank() bool {
	return EnvironmentDividesCPUPool(change.From.Mode) && change.To.CPUPool < change.From.CPUPool
}

func ResolveEnvironmentUpdate(current Environment, cmd UpdateEnvironmentCmd) (EnvironmentChange, error) {
	if current.Status == appdeploy.EnvironmentStatusDeleting {
		return EnvironmentChange{}, ErrEnvironmentConflict
	}
	if !current.Backend.Valid() {
		return EnvironmentChange{}, ErrEnvironmentBackendUnavailable
	}
	from := current
	from.MaxMemoryMiB = ptr.Clone(current.MaxMemoryMiB)
	next := from
	next.MaxMemoryMiB = ptr.Clone(from.MaxMemoryMiB)
	if cmd.Name != nil {
		next.Name = *cmd.Name
	}
	if cmd.Description != nil {
		next.Description = *cmd.Description
	}
	if cmd.CPUPool != nil {
		next.CPUPool = *cmd.CPUPool
	}
	if cmd.MaxMemoryMiB != nil {
		next.MaxMemoryMiB = ptr.Clone(cmd.MaxMemoryMiB)
	}
	if cmd.ClearMaxMemoryMiB {
		next.MaxMemoryMiB = nil
	}
	if err := validateEnvironmentMemory(next.Mode, next.CPUPool, next.MaxMemoryMiB); err != nil {
		return EnvironmentChange{}, err
	}
	return EnvironmentChange{From: from, To: next}, nil
}

func equalMaxMemoryMiB(left, right *int64) bool {
	if left == nil || right == nil {
		return left == right
	}
	return *left == *right
}

type AppRunnerEnvCPULimiter interface {
	GetAppRunnerEnvCPULimit(ctx context.Context) (int, error)
}

func licenseCPULimit(ctx context.Context, limiter AppRunnerEnvCPULimiter) (appdeploy.MilliCPU, error) {
	limit, err := limiter.GetAppRunnerEnvCPULimit(ctx)
	if err != nil {
		return 0, err
	}
	return appdeploy.MilliCPUFromCores(limit)
}

func validateCreateEnvironment(cmd CreateEnvironmentCmd) error {
	if cmd.CreatedBy == uuid.Nil || strings.TrimSpace(cmd.Name) == "" {
		return ErrInvalidArgument
	}
	if !cmd.Mode.Valid() || !cmd.Backend.Valid() {
		return ErrInvalidArgument
	}
	if !cmd.CPUPool.Valid() {
		return ErrInvalidArgument
	}
	if err := validateEnvironmentMemory(cmd.Mode, cmd.CPUPool, cmd.MaxMemoryMiB); err != nil {
		return err
	}
	switch cmd.Backend {
	case appdeploy.EnvironmentBackendKubernetes:
		if !validKubernetesNamespace(cmd.Namespace) {
			return ErrInvalidEnvironmentNamespace
		}
	case appdeploy.EnvironmentBackendExternal:
		if cmd.Mode == appdeploy.EnvironmentModeIsolated || strings.TrimSpace(cmd.Namespace) != "" {
			return ErrInvalidArgument
		}
	default:
		return ErrInvalidArgument
	}
	return nil
}

const kubernetesNamespaceMaxLength = 63

var kubernetesNamespacePattern = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`)

// validateEnvironmentMemory rejects a size the runner could not start with, and
// rejects any size at all in isolated mode: there is no environment-level runner
// to apply it to, so accepting one would store a number nothing reads.
func validateEnvironmentMemory(mode appdeploy.EnvironmentMode, cpuPool appdeploy.MilliCPU, maxMemoryMiB *int64) error {
	if maxMemoryMiB != nil && EnvironmentDividesCPUPool(mode) {
		return ErrEnvironmentMemoryNotApplicable
	}
	if !ValidMaxMemoryMiB(cpuPool, maxMemoryMiB) {
		return ErrInvalidArgument
	}
	return nil
}

func validKubernetesNamespace(namespace string) bool {
	namespace = strings.TrimSpace(namespace)
	return len(namespace) <= kubernetesNamespaceMaxLength && kubernetesNamespacePattern.MatchString(namespace)
}

// provisionerForBackend answers "does this backend need a provisioner, and is one
// registered". A nil provisioner with a nil error means the backend has no
// registered provisioner, so there is nothing to apply; every failure is
// ErrEnvironmentBackendUnavailable, whether the backend is unknown or its
// provisioner was never wired in.
func provisionerForBackend[P any](
	provisioners map[appdeploy.EnvironmentBackend]P,
	backend appdeploy.EnvironmentBackend,
) (P, error) {
	var none P
	switch backend {
	case appdeploy.EnvironmentBackendExternal:
		return none, nil
	case appdeploy.EnvironmentBackendKubernetes:
		provisioner, ok := provisioners[backend]
		if !ok {
			return none, ErrEnvironmentBackendUnavailable
		}
		return provisioner, nil
	default:
		return none, ErrEnvironmentBackendUnavailable
	}
}
