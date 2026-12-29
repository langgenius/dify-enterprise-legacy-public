package service

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/go-kratos/kratos/v3/errors"
	"github.com/google/uuid"
	"golang.org/x/sync/errgroup"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/appdeploy/v1"
	"github.com/langgenius/dify-enterprise/pkg/app"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	"github.com/langgenius/dify-enterprise/pkg/pagination"
)

const appRunnerLogDefaultPageSize = 50
const appRunnerLogAppDefaultPageSize = 20

type DashboardAppRunnerLogService struct {
	v1.UnimplementedDashboardAppRunnerLogServiceServer

	logs     *biz.AppRunnerLogUsecase
	lookback biz.AppRunnerLogLookback
	apps     app.CommonUsecase
}

var _ v1.DashboardAppRunnerLogServiceServer = (*DashboardAppRunnerLogService)(nil)

func NewDashboardAppRunnerLogService(
	logs *biz.AppRunnerLogUsecase,
	lookback biz.AppRunnerLogLookback,
	apps app.CommonUsecase,
) *DashboardAppRunnerLogService {
	return &DashboardAppRunnerLogService{
		logs:     logs,
		lookback: lookback,
		apps:     apps,
	}
}

func (s *DashboardAppRunnerLogService) ListAppRunnerLogApps(
	ctx context.Context,
	req *v1.ListAppRunnerLogAppsRequest,
) (*v1.ListAppRunnerLogAppsResponse, error) {
	page := pagination.NormalizePageOption(pagination.PageOption{
		PageNumber:    req.GetPageNumber(),
		ResultPerPage: req.GetResultsPerPage(),
	}, appRunnerLogAppDefaultPageSize)
	workspaceID := req.GetWorkspaceId()
	if workspaceID != "" {
		if _, err := parseUUID(workspaceID, v1.ErrorReason_APPDEPLOY_INVALID_TENANT_ID.String()); err != nil {
			return nil, err
		}
	}
	apps, total, err := s.apps.Search(ctx, app.SearchQuery{
		Name:        req.GetSearch(),
		WorkspaceID: workspaceID,
		Page:        page.PageNumber,
		Limit:       page.ResultPerPage,
	})
	if err != nil {
		return nil, mapError(err)
	}
	items := make([]*v1.NamedRef, 0, len(apps))
	for _, item := range apps {
		items = append(items, &v1.NamedRef{Id: item.ID, DisplayName: item.Name})
	}
	return &v1.ListAppRunnerLogAppsResponse{
		Data: items,
		Pagination: buildPagination(
			pagination.BuildPagination(total, page.ResultPerPage, page.PageNumber),
		),
	}, nil
}

func (s *DashboardAppRunnerLogService) ListAppRunnerLogs(
	ctx context.Context,
	req *v1.ListAppRunnerLogsRequest,
) (*v1.ListAppRunnerLogsResponse, error) {
	query, err := s.appRunnerLogQuery(req.GetFilter())
	if err != nil {
		return nil, err
	}
	cursor, err := decodeAppRunnerLogCursor(req.GetPageToken())
	if err != nil {
		return nil, err
	}
	pageSize := int(req.GetPageSize())
	if pageSize <= 0 {
		pageSize = appRunnerLogDefaultPageSize
	}
	page, err := s.logs.Page(ctx, biz.AppRunnerLogPageQuery{
		Selector:  query.selector,
		Cursor:    cursor,
		Direction: appRunnerLogDirection(req.GetDirection()),
		Limit:     pageSize,
	})
	if err != nil {
		return nil, mapError(err)
	}
	next, previous, err := appRunnerLogPageTokens(page)
	if err != nil {
		return nil, err
	}
	items := make([]*v1.AppRunnerLog, 0, len(page.Rows))
	for _, row := range page.Rows {
		items = append(items, appRunnerLogToProto(row, page.Names, page.Versions))
	}
	return &v1.ListAppRunnerLogsResponse{
		Data:              items,
		NextPageToken:     next,
		PreviousPageToken: previous,
	}, nil
}

func (s *DashboardAppRunnerLogService) GetAppRunnerLogSummary(
	ctx context.Context,
	req *v1.GetAppRunnerLogSummaryRequest,
) (*v1.GetAppRunnerLogSummaryResponse, error) {
	query, err := s.appRunnerLogQuery(req.GetFilter())
	if err != nil {
		return nil, err
	}
	response := &v1.GetAppRunnerLogSummaryResponse{
		LookbackStart: protoTime(query.lookbackStart),
	}
	failed := query.selector
	failed.StatusIn = narrowToFailedStatuses(query.selector.StatusIn)

	var total, failedCount int64
	group, groupCtx := errgroup.WithContext(ctx)
	group.Go(func() error {
		count, err := s.logs.Count(groupCtx, query.selector)
		if err != nil {
			return err
		}
		total = count
		return nil
	})
	if len(failed.StatusIn) > 0 {
		group.Go(func() error {
			count, err := s.logs.Count(groupCtx, failed)
			if err != nil {
				return err
			}
			failedCount = count
			return nil
		})
	}
	if err := group.Wait(); err != nil {
		return nil, mapError(err)
	}
	response.TotalCount = total
	response.FailedCount = failedCount
	return response, nil
}

type appRunnerLogQuery struct {
	selector      biz.AppRunnerLogSelector
	lookbackStart time.Time
}

func (s *DashboardAppRunnerLogService) appRunnerLogQuery(
	filter *v1.AppRunnerLogFilter,
) (appRunnerLogQuery, error) {
	if filter == nil {
		return appRunnerLogQuery{}, errors.BadRequest(
			v1.ErrorReason_APPDEPLOY_APP_LOG_TIME_RANGE_REQUIRED.String(),
			"filter is required",
		)
	}
	since := filter.GetSince().AsTime().UTC()
	until := filter.GetUntil().AsTime().UTC()
	if !since.Before(until) {
		return appRunnerLogQuery{}, errors.BadRequest(
			v1.ErrorReason_APPDEPLOY_APP_LOG_INVALID_TIME_RANGE.String(),
			"since must be before until",
		)
	}
	scope, err := appRunnerLogScopeFromProto(filter)
	if err != nil {
		return appRunnerLogQuery{}, err
	}
	statuses, err := appRunnerLogStatusesFromProto(filter.GetStatuses())
	if err != nil {
		return appRunnerLogQuery{}, err
	}
	sources, err := appRunnerLogSourcesFromProto(filter.GetSources())
	if err != nil {
		return appRunnerLogQuery{}, err
	}
	appIDs, err := parseUUIDs(filter.GetAppIds())
	if err != nil {
		return appRunnerLogQuery{}, errors.BadRequest(
			v1.ErrorReason_APPDEPLOY_INVALID_ARGUMENT.String(),
			"invalid app runner log app_ids",
		)
	}

	now := time.Now().UTC()
	return appRunnerLogQuery{
		lookbackStart: s.lookback.Start(now),
		selector: biz.AppRunnerLogSelector{
			Scope:           scope,
			WorkspaceIDIn:   filter.GetWorkspaceIds(),
			EnvironmentIDIn: filter.GetEnvironmentIds(),
			AppIDIn:         appIDs,
			AppNameContains: filter.GetAppName(),
			StatusIn:        statuses,
			SourceIn:        sources,
			Since:           since,
			Until:           until,
			CreatedByEquals: filter.GetCreatedBy(),
		},
	}, nil
}

// appRunnerLogScopeFromProto refuses the one request whose two halves
// contradict each other: asking for the built-in store while naming an
// environment leaves nothing the filter could match. A request that merely
// admits the built-in store alongside others is answerable, and narrowing it is
// the usecase's business, not this mapping's.
func appRunnerLogScopeFromProto(
	filter *v1.AppRunnerLogFilter,
) (biz.AppRunnerLogScope, error) {
	switch filter.GetEnvironmentScope() {
	case v1.EnvironmentScope_ENVIRONMENT_SCOPE_UNSPECIFIED, v1.EnvironmentScope_ENVIRONMENT_SCOPE_ALL:
		return biz.AppRunnerLogScopeAll, nil
	case v1.EnvironmentScope_ENVIRONMENT_SCOPE_MANAGED:
		return biz.AppRunnerLogScopeManaged, nil
	case v1.EnvironmentScope_ENVIRONMENT_SCOPE_BUILT_IN:
		if len(filter.GetEnvironmentIds()) > 0 {
			return "", errors.BadRequest(
				v1.ErrorReason_APPDEPLOY_INVALID_ARGUMENT.String(),
				"environment_ids only narrows managed environments",
			)
		}
		return biz.AppRunnerLogScopeBuiltIn, nil
	default:
		return "", errors.BadRequest(
			v1.ErrorReason_APPDEPLOY_INVALID_ARGUMENT.String(),
			"invalid environment_scope",
		)
	}
}

func appRunnerLogDirection(direction v1.PageDirection) biz.AppRunnerLogPageDirection {
	if direction == v1.PageDirection_PAGE_DIRECTION_OLDEST_FIRST {
		return biz.AppRunnerLogOldestFirst
	}
	return biz.AppRunnerLogNewestFirst
}

// appRunnerLogCursor is the wire form of a page position. The keys
// are short because the token has to stay inside the request's length bound
// once base64 has grown it by a third.
type appRunnerLogCursor struct {
	TimestampNanos int64  `json:"t"`
	ID             string `json:"i"`
}

func appRunnerLogPageTokens(page biz.AppRunnerLogPage) (string, string, error) {
	var next, previous string
	var err error
	if page.HasOlder {
		if next, err = encodeAppRunnerLogCursor(page.Oldest); err != nil {
			return "", "", err
		}
	}
	if page.HasNewer {
		if previous, err = encodeAppRunnerLogCursor(page.Newest); err != nil {
			return "", "", err
		}
	}
	return next, previous, nil
}

func encodeAppRunnerLogCursor(cursor *biz.AppRunnerLogCursor) (string, error) {
	if cursor == nil {
		return "", nil
	}
	payload, err := json.Marshal(appRunnerLogCursor{
		TimestampNanos: cursor.Timestamp.UTC().UnixNano(),
		ID:             cursor.ID.String(),
	})
	if err != nil {
		return "", genericInternalError(fmt.Errorf("app runner log encode cursor: %w", err))
	}
	return base64.RawURLEncoding.EncodeToString(payload), nil
}

func decodeAppRunnerLogCursor(token string) (*biz.AppRunnerLogCursor, error) {
	if token == "" {
		return nil, nil
	}
	invalid := errors.BadRequest(
		v1.ErrorReason_APPDEPLOY_APP_LOG_INVALID_CURSOR.String(),
		"invalid page token",
	)
	payload, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil {
		return nil, invalid
	}
	var encoded appRunnerLogCursor
	if err := json.Unmarshal(payload, &encoded); err != nil {
		return nil, invalid
	}
	id, err := uuid.Parse(encoded.ID)
	if err != nil {
		return nil, invalid
	}
	return &biz.AppRunnerLogCursor{
		Timestamp: time.Unix(0, encoded.TimestampNanos).UTC(),
		ID:        id,
	}, nil
}

func appRunnerLogToProto(
	row *biz.AppRunnerLogEntry,
	names biz.AppRunnerLogNames,
	versions map[string]biz.AppRunnerLogVersion,
) *v1.AppRunnerLog {
	if row == nil {
		return nil
	}
	out := &v1.AppRunnerLog{
		Id:              row.ID.String(),
		Timestamp:       protoTime(row.Timestamp),
		Status:          appRunnerLogStatusToProto(row.WorkflowStatus),
		DurationSeconds: row.WorkflowDurationSeconds,
		TotalTokens:     row.WorkflowTotalTokens,
		Workspace:       namedRef(row.TenantID, names.Workspace),
		// A built-in run has no environment row, so the id is empty and the name
		// stays empty with it: the console already translates what to call the
		// place a built-in run came from, and a name minted here could not be.
		Environment: namedRef(row.EnvironmentID, names.Environment),
		App:         namedRef(row.AppID.String(), names.App),
		Operator:    operatorFromEntry(row, names),
		Source:      appRunnerLogSourceToProto(row.Source),
		TraceId:     row.TraceID,
		Error:       row.WorkflowError,
	}
	if version, ok := versions[row.VersionKey()]; ok {
		out.Version = &v1.WorkflowVersion{
			Id:            version.ID.String(),
			MarkedName:    version.MarkedName,
			VersionNumber: version.VersionNumber,
		}
	}
	return out
}

// builtInEnvironmentName stands in for the environment a built-in run has no
// row for, so the console names where it ran instead of showing a blank cell.
const builtInEnvironmentName = "built-in"

func appRunnerLogEnvironmentName(
	row *biz.AppRunnerLogEntry,
	names biz.AppRunnerLogNames,
) string {
	if row.EnvironmentID == "" {
		return builtInEnvironmentName
	}
	return names.Environment[row.EnvironmentID]
}

func namedRef(id string, names map[string]string) *v1.NamedRef {
	return &v1.NamedRef{Id: id, DisplayName: names[id]}
}

func operatorFromEntry(row *biz.AppRunnerLogEntry, names biz.AppRunnerLogNames) *v1.NamedRef {
	if row.CreatedBy == "" {
		return nil
	}
	switch row.CreatedByRole {
	case biz.AppRunnerLogCreatedByRoleAccount:
		return &v1.NamedRef{Id: row.CreatedBy, DisplayName: names.Account[row.CreatedBy]}
	case biz.AppRunnerLogCreatedByRoleEndUser:
		return &v1.NamedRef{Id: row.CreatedBy, DisplayName: names.EndUser[row.CreatedBy]}
	default:
		return nil
	}
}

func appRunnerLogStatusToProto(status biz.AppRunnerLogStatus) v1.AppRunnerLogStatus {
	switch status {
	case biz.AppRunnerLogStatusRunning:
		return v1.AppRunnerLogStatus_APP_RUNNER_LOG_STATUS_RUNNING
	case biz.AppRunnerLogStatusSucceeded:
		return v1.AppRunnerLogStatus_APP_RUNNER_LOG_STATUS_SUCCEEDED
	case biz.AppRunnerLogStatusFailed:
		return v1.AppRunnerLogStatus_APP_RUNNER_LOG_STATUS_FAILED
	case biz.AppRunnerLogStatusPartialSucceeded:
		return v1.AppRunnerLogStatus_APP_RUNNER_LOG_STATUS_PARTIAL_SUCCEEDED
	case biz.AppRunnerLogStatusStopped:
		return v1.AppRunnerLogStatus_APP_RUNNER_LOG_STATUS_STOPPED
	case biz.AppRunnerLogStatusPaused:
		return v1.AppRunnerLogStatus_APP_RUNNER_LOG_STATUS_PAUSED
	default:
		return v1.AppRunnerLogStatus_APP_RUNNER_LOG_STATUS_UNSPECIFIED
	}
}

func appRunnerLogStatusFromProto(
	status v1.AppRunnerLogStatus,
) biz.AppRunnerLogStatus {
	switch status {
	case v1.AppRunnerLogStatus_APP_RUNNER_LOG_STATUS_RUNNING:
		return biz.AppRunnerLogStatusRunning
	case v1.AppRunnerLogStatus_APP_RUNNER_LOG_STATUS_SUCCEEDED:
		return biz.AppRunnerLogStatusSucceeded
	case v1.AppRunnerLogStatus_APP_RUNNER_LOG_STATUS_FAILED:
		return biz.AppRunnerLogStatusFailed
	case v1.AppRunnerLogStatus_APP_RUNNER_LOG_STATUS_PARTIAL_SUCCEEDED:
		return biz.AppRunnerLogStatusPartialSucceeded
	case v1.AppRunnerLogStatus_APP_RUNNER_LOG_STATUS_STOPPED:
		return biz.AppRunnerLogStatusStopped
	case v1.AppRunnerLogStatus_APP_RUNNER_LOG_STATUS_PAUSED:
		return biz.AppRunnerLogStatusPaused
	default:
		return ""
	}
}

func appRunnerLogStatusesFromProto(
	statuses []v1.AppRunnerLogStatus,
) ([]biz.AppRunnerLogStatus, error) {
	var out []biz.AppRunnerLogStatus
	for _, status := range statuses {
		converted := appRunnerLogStatusFromProto(status)
		if converted == "" {
			return nil, errors.BadRequest(
				v1.ErrorReason_APPDEPLOY_INVALID_ARGUMENT.String(),
				"invalid app runner log status",
			)
		}
		out = append(out, converted)
	}
	return out, nil
}

func appRunnerLogSourceToProto(source biz.AppRunnerLogSource) v1.AppRunnerLogSource {
	switch source {
	case biz.AppRunnerLogSourceWebApp:
		return v1.AppRunnerLogSource_APP_RUNNER_LOG_SOURCE_WEB_APP
	case biz.AppRunnerLogSourceServiceAPI:
		return v1.AppRunnerLogSource_APP_RUNNER_LOG_SOURCE_SERVICE_API
	case biz.AppRunnerLogSourceTrigger:
		return v1.AppRunnerLogSource_APP_RUNNER_LOG_SOURCE_TRIGGER
	case biz.AppRunnerLogSourceExplore:
		return v1.AppRunnerLogSource_APP_RUNNER_LOG_SOURCE_EXPLORE
	case biz.AppRunnerLogSourceDebugger:
		return v1.AppRunnerLogSource_APP_RUNNER_LOG_SOURCE_DEBUGGER
	case biz.AppRunnerLogSourceValidation:
		return v1.AppRunnerLogSource_APP_RUNNER_LOG_SOURCE_VALIDATION
	case biz.AppRunnerLogSourceOpenAPI:
		return v1.AppRunnerLogSource_APP_RUNNER_LOG_SOURCE_OPENAPI
	default:
		return v1.AppRunnerLogSource_APP_RUNNER_LOG_SOURCE_UNSPECIFIED
	}
}

func appRunnerLogSourcesFromProto(
	sources []v1.AppRunnerLogSource,
) ([]biz.AppRunnerLogSource, error) {
	var out []biz.AppRunnerLogSource
	for _, source := range sources {
		switch source {
		case v1.AppRunnerLogSource_APP_RUNNER_LOG_SOURCE_WEB_APP:
			out = append(out, biz.AppRunnerLogSourceWebApp)
		case v1.AppRunnerLogSource_APP_RUNNER_LOG_SOURCE_SERVICE_API:
			out = append(out, biz.AppRunnerLogSourceServiceAPI)
		case v1.AppRunnerLogSource_APP_RUNNER_LOG_SOURCE_TRIGGER:
			out = append(out, biz.AppRunnerLogSourceTrigger)
		case v1.AppRunnerLogSource_APP_RUNNER_LOG_SOURCE_EXPLORE:
			out = append(out, biz.AppRunnerLogSourceExplore)
		case v1.AppRunnerLogSource_APP_RUNNER_LOG_SOURCE_DEBUGGER:
			out = append(out, biz.AppRunnerLogSourceDebugger)
		case v1.AppRunnerLogSource_APP_RUNNER_LOG_SOURCE_VALIDATION:
			out = append(out, biz.AppRunnerLogSourceValidation)
		case v1.AppRunnerLogSource_APP_RUNNER_LOG_SOURCE_OPENAPI:
			out = append(out, biz.AppRunnerLogSourceOpenAPI)
		default:
			return nil, errors.BadRequest(
				v1.ErrorReason_APPDEPLOY_INVALID_ARGUMENT.String(),
				"invalid app runner log source",
			)
		}
	}
	return out, nil
}

// narrowToFailedStatuses keeps only what the caller already admits. An empty
// result means the filter and failure do not overlap, which is not the same as
// an empty StatusIn -- that admits everything.
func narrowToFailedStatuses(
	statuses []biz.AppRunnerLogStatus,
) []biz.AppRunnerLogStatus {
	failed := []biz.AppRunnerLogStatus{biz.AppRunnerLogStatusFailed}
	if len(statuses) == 0 {
		return failed
	}
	if slices.Contains(statuses, biz.AppRunnerLogStatusFailed) {
		return failed
	}
	return nil
}
