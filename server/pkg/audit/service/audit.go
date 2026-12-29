package service

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/google/uuid"
	conf "github.com/langgenius/dify-enterprise/pkg/apis/audit-conf/v1"
	v1 "github.com/langgenius/dify-enterprise/pkg/apis/audit/v1"
	paginationpb "github.com/langgenius/dify-enterprise/pkg/apis/pagination"
	"github.com/langgenius/dify-enterprise/pkg/audit/biz"
	timeUtil "github.com/langgenius/dify-enterprise/pkg/audit/util/time"
	"github.com/langgenius/dify-enterprise/pkg/pagination"
	contextUtil "github.com/langgenius/dify-enterprise/pkg/util/context"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func convertListRequestToSelector(request *v1.ListEventsRequest) biz.AuditLogSelector {
	selector := biz.AuditLogSelector{}

	// Workspace ID
	if request.WorkspaceId != nil {
		workspaceID, err := uuid.Parse(*request.WorkspaceId)
		if err == nil {
			selector.WorkspaceID = workspaceID
		} else {
			selector.WorkspaceID = uuid.Nil
		}
	}

	// Resource Type
	if request.ResourceType != nil {
		resourceType := biz.ResourceType(*request.ResourceType)
		selector.ResourceType = &resourceType
	}

	// Operation Type
	if request.OperationType != nil {
		operationType := biz.OperationType(*request.OperationType)
		selector.OperationType = &operationType
	}

	// Resource ID
	if request.ResourceId != nil {
		selector.ResourceID = uuid.MustParse(*request.ResourceId)
	}

	// Time range filters
	startTime := request.StartTime.AsTime().UTC()
	selector.OperatedSince = &startTime

	endTime := request.EndTime.AsTime().UTC()
	selector.OperatedUntil = &endTime

	return selector
}

// convertBizAuditLogToProtoEvent converts biz.AuditLog to v1.AuditEvent
func convertBizAuditLogResToProtoEvent(log *biz.AuditLogRes) *v1.AuditEvent {
	event := &v1.AuditEvent{
		EventId:   log.ID.String(),
		EventTime: timestamppb.New(log.OperatedAt),
		Workspace: &v1.Workspace{
			WorkspaceId: func() string {
				if log.WorkspaceID != uuid.Nil {
					return log.WorkspaceID.String()
				}
				return ""
			}(),
			WorkspaceName: log.WorkspaceName,
		},
		Operator: &v1.Operator{
			OperatorType:      v1.AuditLogOperatorType(log.Operator.OperatorType),
			OperatorName:      log.Operator.Name,
			OperatorAvatarUrl: log.Operator.AvatarURL,
			OperatorId: func() string {
				if log.Operator.OperatorID != uuid.Nil {
					return log.Operator.OperatorID.String()
				}
				return ""
			}(),
			IpAddress: log.IPAddress,
		},
		Operation:    v1.AuditOperationType(log.OperationType),
		ResourceType: v1.AuditResourceType(log.ResourceType),
		Resource: &v1.Resource{
			ResourceId: func() string {
				if log.ResourceID != uuid.Nil {
					return log.ResourceID.String()
				}
				return ""
			}(),
			ResourceName: log.ResourceName,
		},
	}

	if log.ParentResourceID != uuid.Nil {
		event.Resource.ParentResource = &v1.Resource{
			ResourceId: func() string {
				if log.ParentResourceID != uuid.Nil {
					return log.ParentResourceID.String()
				}
				return ""
			}(),
			ResourceName: log.ParentResourceName,
		}
	}

	if biz.IsCredentialJobResource(log.ResourceType) && len(log.Extras) > 0 {
		if encoded, err := json.Marshal(log.Extras); err == nil {
			details := &v1.ModelCredentialJobDetails{}
			if json.Unmarshal(encoded, details) == nil {
				if log.ResourceType == v1.AuditResourceType_RESOURCE_TYPE_TOOL_CREDENTIAL_JOB {
					event.ToolCredentialJob = details
				} else {
					event.ModelCredentialJob = details
				}
			}
		}
	}
	return event
}

type AuditService struct {
	v1.UnimplementedAuditLogServer
	auc        *biz.AuditLogUsecase
	serverConf *conf.Server
}

func (as *AuditService) ListEvents(ctx context.Context, request *v1.ListEventsRequest) (*v1.ListEventsResponse, error) {
	selector := convertListRequestToSelector(request)
	pageSize := pagination.NormalizePageSize(request.GetPageSize(), biz.DefaultPageSize)

	prevDirection := request.GetCursorDirection() == v1.CursorDirection_CURSOR_DIRECTION_PREV
	result, err := as.auc.ListAuditLogs(ctx, &selector, pageSize, request.GetCursor(), prevDirection)
	if err != nil {
		return nil, err
	}

	// Convert biz results to proto format
	events := make([]*v1.AuditEvent, 0, len(result.Items))
	for _, item := range result.Items {
		events = append(events, convertBizAuditLogResToProtoEvent(item))
	}

	// Build pagination response
	paginationResp := &paginationpb.CursorPagination{
		PageSize: pageSize,
	}
	if result.Pagination != nil {
		paginationResp.NextCursor = result.Pagination.NextCursor
		if result.Pagination.HasNextPage != nil {
			v := *result.Pagination.HasNextPage
			paginationResp.HasNextPage = &v
		}
		if result.Pagination.HasPrevPage != nil {
			v := *result.Pagination.HasPrevPage
			paginationResp.HasPrevPage = &v
		}
		if result.Pagination.PrevCursor != "" {
			s := result.Pagination.PrevCursor
			paginationResp.PrevCursor = &s
		}
		if result.Pagination.TotalCount != nil {
			v := *result.Pagination.TotalCount
			paginationResp.TotalCount = &v
		}
	}

	return &v1.ListEventsResponse{
		Events:     events,
		Pagination: paginationResp,
	}, nil
}

func (as *AuditService) DownloadAuditLogs(ctx context.Context, r *http.Request, w http.ResponseWriter) error {
	newTimeout := as.serverConf.Audit.DownloadAuditLogsTimeout.AsDuration()
	ctx, cancel := context.WithTimeout(contextUtil.Detach(ctx), newTimeout)
	defer cancel()

	startTimeStr := r.URL.Query().Get("start_time")
	endTimeStr := r.URL.Query().Get("end_time")
	timezoneStr := r.URL.Query().Get("timezone")
	if startTimeStr == "" || endTimeStr == "" || timezoneStr == "" {
		return biz.ErrorInvalidArgument.WithCause(fmt.Errorf("missing required parameters: start_time, end_time, or timezone"))
	}
	// Parse and validate start_time and end_time
	startTime, err := timeUtil.ParseTimeRFC3339WithTimezone(startTimeStr, timezoneStr)
	if err != nil {
		return biz.ErrorInvalidArgument.WithCause(fmt.Errorf("invalid start_time format: %v", err))
	}
	timezone := startTime.Location()
	startTime = startTime.UTC()

	endTime, err := timeUtil.ParseTimeRFC3339WithTimezone(endTimeStr, timezoneStr)
	if err != nil {
		return biz.ErrorInvalidArgument.WithCause(fmt.Errorf("invalid end_time format: %v", err))
	}
	endTime = endTime.UTC()

	if endTime.Before(startTime) {
		return biz.ErrorInvalidArgument.WithCause(fmt.Errorf("end_time must be after start_time"))
	}

	return as.auc.DownloadAuditLogs(ctx, r, w, startTime, endTime, timezone)
}

func NewAuditService(auc *biz.AuditLogUsecase, serverConf *conf.Server) *AuditService {
	return &AuditService{
		auc:        auc,
		serverConf: serverConf,
	}
}

var _ v1.AuditLogServer = (*AuditService)(nil)
