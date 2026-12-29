package biz

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	conf "github.com/langgenius/dify-enterprise/pkg/apis/audit-conf/v1"
	v1 "github.com/langgenius/dify-enterprise/pkg/apis/audit/v1"
	httpUtils "github.com/langgenius/dify-enterprise/pkg/audit/util/http"
	"github.com/langgenius/dify-enterprise/pkg/pagination"
	"github.com/langgenius/dify-enterprise/pkg/util/redisutil"
)

// Resource Scope in lookup table
type ResourceScope string

const (
	ResourceScopeApp              ResourceScope = "app"
	ResourceScopeKnowledgeBase    ResourceScope = "knowledge_base"
	ResourceScopeKnowledgeBaseDoc ResourceScope = "knowledge_base_doc"
	ResourceScopeMember           ResourceScope = "member"
	ResourceScopeWorkspace        ResourceScope = "workspace"
	ResourceScopeWebApp           ResourceScope = "web_app"
	ResourceScopeGroup            ResourceScope = "group"
	ResourceScopeMemberGroupSync  ResourceScope = "member_group_sync"
	ResourceScopeSystemUser       ResourceScope = "system_user"
	ResourceScopeAPIKey           ResourceScope = "api_key"
)

func (s ResourceScope) String() string {
	return string(s)
}

type OperatorType = v1.AuditLogOperatorType
type ResourceType = v1.AuditResourceType
type OperationType = v1.AuditOperationType

type LogEntry struct {
	Method       httpUtils.HTTPMethod // HTTP method of the request
	Path         string
	Request      []byte
	Response     []byte
	ResponseCode int
	UserID       string
	UserName     string // raw Bearer token when the request used an API key; never store or log it unmasked
	PathParams   map[string]string
	QueryParams  map[string][]string
	IPAddress    string
	Headers      map[string]string
	Extra        map[string]any
	Timestamp    time.Time
}

const (
	fullyMaskedLength = 12
	maskVisibleChars  = 4
)

func (logEntry *LogEntry) MaskedUserName() string {
	name := logEntry.UserName
	if len(name) <= fullyMaskedLength {
		return strings.Repeat("*", fullyMaskedLength)
	}
	return name[:maskVisibleChars] + strings.Repeat("*", maskVisibleChars) + name[len(name)-maskVisibleChars:]
}

// LogValue implements slog.LogValuer so that logging an entry never exposes a raw token.
func (logEntry *LogEntry) LogValue() slog.Value {
	type loggable LogEntry
	masked := loggable(*logEntry)
	if masked.UserName != "" {
		masked.UserName = logEntry.MaskedUserName()
	}
	return slog.AnyValue(masked)
}

func (logEntry *LogEntry) DecodeRequest(v any) error {
	if len(logEntry.Request) == 0 {
		return fmt.Errorf("log entry body is empty")
	}
	return json.Unmarshal(logEntry.Request, v)
}
func (logEntry *LogEntry) DecodeResponse(v any) error {
	if len(logEntry.Response) == 0 {
		return fmt.Errorf("log entry response is empty")
	}
	return json.Unmarshal(logEntry.Response, v)
}
func (logEntry *LogEntry) String() string {
	return fmt.Sprintf("LogEntry{Method: %s, Path: %s, UserID: %s, Timestamp: %s, ResponseCode: %d, Request: %s, Response: %s}",
		logEntry.Method, logEntry.Path, logEntry.UserID, logEntry.Timestamp.UTC().Format(time.RFC3339), logEntry.ResponseCode, string(logEntry.Request), string(logEntry.Response))
}
func (logEntry *LogEntry) SimpleString() string {
	return fmt.Sprintf("LogEntry{Method: %s, Path: %s, UserID: %s, Timestamp: %s, ResponseCode: %d}",
		logEntry.Method, logEntry.Path, logEntry.UserID, logEntry.Timestamp.UTC().Format(time.RFC3339), logEntry.ResponseCode)
}

// Representation of the final audit log
// which will be stored in the database
type AuditLog struct {
	ID                 uuid.UUID      `json:"id"`
	OperatorID         uuid.UUID      `json:"operator_id"`
	OperatorType       OperatorType   `json:"operator_type"`
	OperatorName       string         `json:"operator_name"`
	WorkspaceID        uuid.UUID      `json:"workspace_id"`
	WorkspaceName      string         `json:"workspace_name"`
	ResourceType       ResourceType   `json:"resource_type"`
	OperationType      OperationType  `json:"operation_type"`
	ResourceID         uuid.UUID      `json:"resource_id"`
	ResourceName       string         `json:"resource_name"`
	ParentResourceID   uuid.UUID      `json:"parent_resource_id"`
	ParentResourceName string         `json:"parent_resource_name"`
	IPAddress          string         `json:"ip_address"`
	Extras             map[string]any `json:"extras"`
	OperatedAt         time.Time      `json:"operated_at"`
	CreatedAt          time.Time      `json:"created_at"`
}

type AuditLogSelector struct {
	ID    uuid.UUID   `json:"id"`
	IDsIn []uuid.UUID `json:"ids_in"`

	OperatorID    uuid.UUID   `json:"operator_id"`
	OperatorIDsIn []uuid.UUID `json:"operator_ids_in"`

	OperatorType    *OperatorType  `json:"operator_type"`
	OperatorTypesIn []OperatorType `json:"operator_types_in"`

	WorkspaceID    uuid.UUID   `json:"workspace_id"`
	WorkspaceIDsIn []uuid.UUID `json:"workspace_ids_in"`

	ResourceType    *ResourceType  `json:"resource_type"`
	ResourceTypesIn []ResourceType `json:"resource_types_in"`

	OperationType    *OperationType  `json:"operation_type"`
	OperationTypesIn []OperationType `json:"operation_types_in"`

	ResourceID    uuid.UUID   `json:"resource_id"`
	ResourceIDsIn []uuid.UUID `json:"resource_ids_in"`

	ResourceName         *string `json:"resource_name"`
	ResourceNameContains *string `json:"resource_name_contains"`

	IPAddress *string `json:"ip_address"`

	OperatedAt     *time.Time `json:"operated_at"`
	OperatedSince  *time.Time `json:"operated_since"`
	OperatedUntil  *time.Time `json:"operated_until"`
	OperatedAfter  *time.Time `json:"operated_after"`
	OperatedBefore *time.Time `json:"operated_before"`

	CreatedAt     *time.Time `json:"created_at"`
	CreatedSince  *time.Time `json:"created_since"`
	CreatedUntil  *time.Time `json:"created_until"`
	CreatedAfter  *time.Time `json:"created_after"`
	CreatedBefore *time.Time `json:"created_before"`
}

type AuditLogList struct {
	Items      []*AuditLogRes               `json:"items"`
	Pagination *pagination.CursorPagination `json:"pagination"`
}

type AuditLogRepo interface {
	Create(context.Context, *AuditLog) (*AuditLog, error)
	Delete(context.Context, *AuditLogSelector) (int, error)
	Get(context.Context, *AuditLogSelector) (*AuditLog, error)
	List(ctx context.Context, selector *AuditLogSelector, offset int, limit int) ([]*AuditLog, error)
	ListByCursor(ctx context.Context, selector *AuditLogSelector, cursor *pagination.Cursor, limit int) ([]*AuditLog, error)
	ListByCursorPrev(ctx context.Context, selector *AuditLogSelector, cursor *pagination.Cursor, limit int) ([]*AuditLog, error)
	HasNewerThan(ctx context.Context, selector *AuditLogSelector, cursor pagination.Cursor) (bool, error)
	HasOlderThan(ctx context.Context, selector *AuditLogSelector, cursor pagination.Cursor) (bool, error)
	Count(context.Context, *AuditLogSelector) (int, error)
	Exists(context.Context, *AuditLogSelector) (bool, error)
	ListAsc(ctx context.Context, selector *AuditLogSelector, offset int, limit int) ([]*AuditLog, error)

	GetOldestLogOperationTime(ctx context.Context) (time.Time, error)
}

type AuditOSSMetadata struct {
	ID        uuid.UUID `json:"id"`
	Name      string    `json:"name"`
	Rows      int       `json:"rows"`
	From      time.Time `json:"from"`
	To        time.Time `json:"to"`
	CreatedAt time.Time `json:"created_at"`
}

type AuditLogOSS struct {
	Metadata *AuditOSSMetadata `json:"metadata"`
	Items    []*AuditLog       `json:"items"`
}

type AuditOSSMetadataSelectorOverlapInterval struct {
	From *time.Time `json:"from"`
	To   *time.Time `json:"to"`
}

type AuditOSSMetadataSelector struct {
	ID    uuid.UUID   `json:"id"`
	IDsIn []uuid.UUID `json:"ids_in"`

	Name *string `json:"name"`

	Since  *time.Time `json:"since"`
	Until  *time.Time `json:"until"`
	Before *time.Time `json:"before"`
	After  *time.Time `json:"after"`

	Overlap *AuditOSSMetadataSelectorOverlapInterval `json:"overlap"`

	CreatedAt *time.Time `json:"created_at"`
}

type AuditLogOSSRepo interface {
	UploadLogs(ctx context.Context, datetime string, logs []*AuditLog) error
	DownloadLogsByKey(ctx context.Context, key string) ([]*AuditLog, error)
	DownloadAllLogsByTimeRange(ctx context.Context, begin time.Time, end time.Time) ([]*AuditLog, error)

	Create(ctx context.Context, meta *AuditOSSMetadata, logs []*AuditLog) (*AuditOSSMetadata, error)
	Get(ctx context.Context, metaSelector *AuditOSSMetadataSelector, logSelector *AuditLogSelector) (*AuditLog, error)
	List(ctx context.Context, metaSelector *AuditOSSMetadataSelector, logSelector *AuditLogSelector, offset int, limit int) ([]*AuditLog, []*AuditOSSMetadata, error)
	Exists(ctx context.Context, metaSelector *AuditOSSMetadataSelector, logSelector *AuditLogSelector) (bool, error)
	Count(ctx context.Context, metaSelector *AuditOSSMetadataSelector, logSelector *AuditLogSelector) (int, error)

	ListMetadata(ctx context.Context, selector *AuditOSSMetadataSelector, offset int, limit int) ([]*AuditOSSMetadata, error)
	CountMetadata(ctx context.Context, selector *AuditOSSMetadataSelector) (int, error)
}

type AuditResourceLookup struct {
	ID          uuid.UUID `json:"id"`
	SubjectID   string    `json:"subject_id"`
	SubjectName string    `json:"subject_name"`
	TenantID    string    `json:"tenant_id"`
	TenantName  string    `json:"tenant_name"`
	ParentID    string    `json:"parent_id"`
	ParentName  string    `json:"parent_name"`
	Scope       string    `json:"scope"`
	CreatedAt   time.Time `json:"created_at"`
}

type AuditResourceLookupSelector struct {
	ID    uuid.UUID   `json:"id"`
	IDsIn []uuid.UUID `json:"ids_in"`

	SubjectID *string `json:"subject_id"`

	SubjectName *string `json:"subject_name"`

	Scope *string `json:"scope"`

	CreatedAt time.Time `json:"created_at"`
}

type AuditResourceLookupRepo interface {
	Create(ctx context.Context, lookup *AuditResourceLookup) (*AuditResourceLookup, error)
	Get(ctx context.Context, selector *AuditResourceLookupSelector) (*AuditResourceLookup, error)
	Delete(ctx context.Context, selector *AuditResourceLookupSelector) (int, error)
	List(ctx context.Context, selector *AuditResourceLookupSelector, offset int, limit int) ([]*AuditResourceLookup, error)
	Exists(ctx context.Context, selector *AuditResourceLookupSelector) (bool, error)
	Count(ctx context.Context, selector *AuditResourceLookupSelector) (int, error)

	UpdateOrCreate(ctx context.Context, lookup *AuditResourceLookup) (*AuditResourceLookup, error)
}

// AuditLog Response Structure
type AuditLogResOperator struct {
	AvatarURL    string    `json:"avatar"`
	Name         string    `json:"name"`
	OperatorType int       `json:"operator_type"`
	OperatorID   uuid.UUID `json:"operator_id,omitempty"` // Optional, can be empty for API or SCIM 2.0
}
type AuditLogRes struct {
	ID                 uuid.UUID            `json:"id"`
	Operator           *AuditLogResOperator `json:"operator"`
	WorkspaceID        uuid.UUID            `json:"workspace_id"`
	WorkspaceName      string               `json:"workspace_name"`
	ResourceType       ResourceType         `json:"resource_type"`
	ResourceName       string               `json:"resource_name"`
	ResourceID         uuid.UUID            `json:"resource_id"`
	ParentResourceID   uuid.UUID            `json:"parent_resource_id"`
	ParentResourceName string               `json:"parent_resource_name"`
	OperationType      OperationType        `json:"operation_type"`
	IPAddress          string               `json:"ip_address"`
	Extras             map[string]any       `json:"extras"`
	OperatedAt         time.Time            `json:"operated_at"`
}

type LogSource interface {
	FetchLogs() ([]*LogEntry, error)
	DeleteLogs() error
}

type Dispenser interface {
	GetHandler(*LogEntry) (AuditHandler, error)
	Handle(*LogEntry)
}

type AuditHandlerToolBox struct {
	AuditLogRepo   AuditLogRepo
	LookupRepo     AuditResourceLookupRepo
	DifyRepo       DifyRepo
	EnterpriseRepo EnterpriseRepo
	Logger         *slog.Logger
}

type AuditHandler func(*LogEntry, *AuditHandlerToolBox, context.Context)

type AuditLogUsecase struct {
	auditLogRepo    AuditLogRepo
	auditLogOSSRepo AuditLogOSSRepo
	lookupRepo      AuditResourceLookupRepo
	enterpriseRepo  EnterpriseRepo
	difyRepo        DifyRepo
	sysRepo         SysConfigRepo

	dispenser  Dispenser
	difyRedis  *redisutil.DifyRedis
	logger     *slog.Logger
	dataConf   *conf.Data
	serverConf *conf.Server
}

func NewAuditLogUsecase(enterpriseRepo EnterpriseRepo, difyRepo DifyRepo, serverConf *conf.Server, dataConf *conf.Data, auditLogRepo AuditLogRepo, sysRepo SysConfigRepo, auditLogOSSRepo AuditLogOSSRepo, lookupRepo AuditResourceLookupRepo, dispenser Dispenser, difyRedis *redisutil.DifyRedis, logger *slog.Logger) *AuditLogUsecase {
	return &AuditLogUsecase{
		auditLogRepo:    auditLogRepo,
		auditLogOSSRepo: auditLogOSSRepo,
		lookupRepo:      lookupRepo,
		sysRepo:         sysRepo,
		difyRepo:        difyRepo,
		dispenser:       dispenser,
		enterpriseRepo:  enterpriseRepo,
		difyRedis:       difyRedis,
		logger:          logger,
		dataConf:        dataConf,
		serverConf:      serverConf,
	}
}
