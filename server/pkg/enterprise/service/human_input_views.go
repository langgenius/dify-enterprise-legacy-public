package service

import (
	"context"
	"errors"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/enterprise/v1"
	hi "github.com/langgenius/dify-enterprise/pkg/difyclient/humaninput"
	eeerrors "github.com/langgenius/dify-enterprise/pkg/enterprise/errors"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func providerFromDify(value hi.Provider) (v1.IMProvider, error) {
	switch value {
	case hi.ProviderFeishu:
		return v1.IMProvider_IM_PROVIDER_FEISHU, nil
	case hi.ProviderLark:
		return v1.IMProvider_IM_PROVIDER_LARK, nil
	case hi.ProviderSlack:
		return v1.IMProvider_IM_PROVIDER_SLACK, nil
	case hi.ProviderDingTalk:
		return v1.IMProvider_IM_PROVIDER_DING_TALK, nil
	case hi.ProviderMSTeams:
		return v1.IMProvider_IM_PROVIDER_MS_TEAMS, nil
	case hi.ProviderWeCom:
		return v1.IMProvider_IM_PROVIDER_WE_COM, nil
	default:
		return 0, invalidHumanInputResponse()
	}
}
func timestampFromDify(value *int64, required bool) (*timestamppb.Timestamp, error) {
	if value == nil {
		if required {
			return nil, invalidHumanInputResponse()
		}
		return nil, nil
	}
	stamp := &timestamppb.Timestamp{Seconds: *value}
	if stamp.CheckValid() != nil {
		return nil, invalidHumanInputResponse()
	}
	return stamp, nil
}
func channelFromDify(value *hi.Channel) (*v1.IMChannel, error) {
	if value == nil || value.ID == "" || value.ConfigVersion == "" {
		return nil, invalidHumanInputResponse()
	}
	provider, err := providerFromDify(value.Provider)
	if err != nil {
		return nil, err
	}
	status, err := channelStatus(value.Status)
	if err != nil {
		return nil, err
	}
	created, err := timestampFromDify(value.CreatedAt, true)
	if err != nil {
		return nil, err
	}
	updated, err := timestampFromDify(value.UpdatedAt, true)
	if err != nil {
		return nil, err
	}
	return &v1.IMChannel{Id: string(value.ID), Provider: provider, DisplayIdentifier: value.DisplayIdentifier, Status: status, StatusDescription: value.StatusDescription, ConfigVersion: value.ConfigVersion, WebhookUrl: value.WebhookURL, CreatedAt: created, UpdatedAt: updated}, nil
}
func channelStatus(value hi.ChannelStatus) (v1.IMChannelStatus, error) {
	switch value {
	case hi.ChannelStatusConnected:
		return v1.IMChannelStatus_IM_CHANNEL_STATUS_CONNECTED, nil
	case hi.ChannelStatusInvalidCredentials:
		return v1.IMChannelStatus_IM_CHANNEL_STATUS_INVALID_CREDENTIALS, nil
	case hi.ChannelStatusConnectionFailure:
		return v1.IMChannelStatus_IM_CHANNEL_STATUS_CONNECTION_FAILURE, nil
	default:
		return 0, invalidHumanInputResponse()
	}
}
func testFromDify(value *hi.TestResponse) (*v1.TestIMChannelResponse, error) {
	if value == nil {
		return nil, invalidHumanInputResponse()
	}
	var status v1.IMConnectionTestStatus
	switch value.Status {
	case hi.ChannelStatusConnected:
		status = v1.IMConnectionTestStatus_IM_CONNECTION_TEST_STATUS_CONNECTED
	case hi.ChannelStatusInvalidCredentials:
		status = v1.IMConnectionTestStatus_IM_CONNECTION_TEST_STATUS_INVALID_CREDENTIALS
	case hi.ChannelStatusConnectionFailure:
		status = v1.IMConnectionTestStatus_IM_CONNECTION_TEST_STATUS_CONNECTION_FAILURE
	default:
		return nil, invalidHumanInputResponse()
	}
	return &v1.TestIMChannelResponse{Status: status, StatusDescription: value.StatusDescription}, nil
}
func contactFromDify(value *hi.Contact) (*v1.Contact, error) {
	if value == nil || value.ID == "" {
		return nil, invalidHumanInputResponse()
	}
	joined, err := timestampFromDify(value.JoinedAt, true)
	if err != nil {
		return nil, err
	}
	bindings, err := contactBindingsFromDify(value.Bindings)
	if err != nil {
		return nil, err
	}
	return &v1.Contact{
		Id:         string(value.ID),
		Name:       value.Name,
		Email:      value.Email,
		AvatarUrl:  value.AvatarURL,
		JoinedAt:   joined,
		ImBindings: bindings,
	}, nil
}

func contactBindingsFromDify(bindings []hi.Binding) ([]*v1.ContactIMBinding, error) {
	if len(bindings) > 1 {
		return nil, invalidHumanInputResponse()
	}
	result := make([]*v1.ContactIMBinding, 0, len(bindings))
	for _, binding := range bindings {
		provider, err := providerFromDify(binding.Provider)
		if err != nil || binding.ID == "" {
			return nil, invalidHumanInputResponse()
		}
		result = append(result, &v1.ContactIMBinding{Id: string(binding.ID), Provider: provider})
	}
	return result, nil
}
func identityFromDify(value hi.Identity) (*v1.IMIdentity, error) {
	if value.ID == "" || value.ProviderUserID == "" {
		return nil, invalidHumanInputResponse()
	}
	provider, err := providerFromDify(value.Provider)
	if err != nil {
		return nil, err
	}
	var status v1.IMIdentityBindingStatus
	switch value.BindingStatus {
	case hi.IdentityBindingStatusBound:
		status = v1.IMIdentityBindingStatus_IM_IDENTITY_BINDING_STATUS_BOUND
	case hi.IdentityBindingStatusUnbound:
		status = v1.IMIdentityBindingStatus_IM_IDENTITY_BINDING_STATUS_UNBOUND
	default:
		return nil, invalidHumanInputResponse()
	}
	return &v1.IMIdentity{Id: string(value.ID), Provider: provider, ProviderUserId: value.ProviderUserID, DisplayName: value.DisplayName, Email: value.Email, BindingStatus: status}, nil
}
func (s *HumanInputService) syncRunFromDify(ctx context.Context, value *hi.SyncRun) (*v1.IMSyncRun, error) {
	if value == nil || value.ID == "" || value.ChannelID == "" || value.ChannelConfigVersion < 1 || value.ResultCounts == nil {
		return nil, invalidHumanInputResponse()
	}
	provider, err := providerFromDify(value.Provider)
	if err != nil {
		return nil, err
	}
	var status v1.IMSyncRunStatus
	switch value.Status {
	case hi.SyncRunStatusQueued:
		status = v1.IMSyncRunStatus_IM_SYNC_RUN_STATUS_QUEUED
	case hi.SyncRunStatusRunning:
		status = v1.IMSyncRunStatus_IM_SYNC_RUN_STATUS_RUNNING
	case hi.SyncRunStatusSucceeded:
		status = v1.IMSyncRunStatus_IM_SYNC_RUN_STATUS_SUCCEEDED
	case hi.SyncRunStatusFailed:
		status = v1.IMSyncRunStatus_IM_SYNC_RUN_STATUS_FAILED
	default:
		return nil, invalidHumanInputResponse()
	}
	started, err := timestampFromDify(value.StartedAt, false)
	if err != nil {
		return nil, err
	}
	finished, err := timestampFromDify(value.FinishedAt, false)
	if err != nil {
		return nil, err
	}
	name := value.InitiatorDisplayName
	if value.StartedBySysUserID != nil {
		if *value.StartedBySysUserID == "" {
			return nil, invalidHumanInputResponse()
		}
		// Active-run reuse may return a different administrator than the caller.
		name = ""
		user, err := s.users.FindUserByID(ctx, *value.StartedBySysUserID)
		if err != nil && !errors.Is(err, eeerrors.ErrorUserNotFound) {
			return nil, eeerrors.ErrorInternal
		}
		if user != nil {
			name = user.Name
		}
	}
	counts := value.ResultCounts
	if counts.Added < 0 || counts.NotMatched < 0 || counts.Failed < 0 || counts.Removed < 0 || counts.Skipped < 0 {
		return nil, invalidHumanInputResponse()
	}
	return &v1.IMSyncRun{Id: value.ID, Status: status, Provider: provider, ChannelId: string(value.ChannelID), ChannelConfigVersion: value.ChannelConfigVersion, StartedAt: started, FinishedAt: finished, ErrorMessage: value.ErrorMessage, InitiatorDisplayName: name, ResultCounts: &v1.IMSyncResultCounts{Added: counts.Added, NotMatched: counts.NotMatched, Failed: counts.Failed, Removed: counts.Removed, Skipped: counts.Skipped}}, nil
}
func contactSummaryFromDify(value *hi.ContactSummary) (*v1.ContactSummary, error) {
	if value == nil || value.ID == "" {
		return nil, invalidHumanInputResponse()
	}
	created, err := timestampFromDify(value.CreatedAt, true)
	if err != nil {
		return nil, err
	}
	return &v1.ContactSummary{Id: string(value.ID), Name: value.Name, Email: value.Email, AvatarUrl: value.AvatarURL, CreatedAt: created}, nil
}
func entryFromDify(value *hi.DirectoryEntry) *v1.IMDirectoryEntry {
	if value == nil {
		return nil
	}
	return &v1.IMDirectoryEntry{ProviderUserId: value.ProviderUserID, DisplayName: value.DisplayName, Email: value.Email}
}
func resultFromDify(value hi.SyncResult, bucket hi.SyncResultType) (*v1.IMSyncResult, error) {
	if value.ID == "" || value.Result == nil || value.Result.Type() != bucket {
		return nil, invalidHumanInputResponse()
	}
	result := &v1.IMSyncResult{Id: value.ID}
	switch payload := value.Result.(type) {
	case *hi.SyncAddedResult:
		contact, err := contactSummaryFromDify(payload.Contact)
		if err != nil || payload.Entry == nil {
			return nil, invalidHumanInputResponse()
		}
		result.Result = &v1.IMSyncResult_Added{Added: &v1.IMSyncAddedResult{Contact: contact, Entry: entryFromDify(payload.Entry)}}
	case *hi.SyncNotMatchedResult:
		result.Result = &v1.IMSyncResult_NotMatched{NotMatched: &v1.IMSyncNotMatchedResult{Entry: entryFromDify(payload.Entry)}}
	case *hi.SyncFailedResult:
		result.Result = &v1.IMSyncResult_Failed{Failed: &v1.IMSyncFailedResult{Entry: entryFromDify(payload.Entry), Reason: payload.Reason}}
	case *hi.SyncSkippedResult:
		contact, err := contactSummaryFromDify(payload.Contact)
		if err != nil {
			return nil, err
		}
		result.Result = &v1.IMSyncResult_Skipped{Skipped: &v1.IMSyncSkippedResult{Contact: contact, Entry: entryFromDify(payload.Entry)}}
	case *hi.SyncRemovedResult:
		contact, err := contactSummaryFromDify(payload.Contact)
		if err != nil || payload.LastKnownIdentity == nil || payload.LastKnownIdentity.IdentityID == "" {
			return nil, invalidHumanInputResponse()
		}
		var reason v1.IMSyncRemovalReason
		switch payload.Reason {
		case hi.SyncRemovalReasonNotPresentInDirectory:
			reason = v1.IMSyncRemovalReason_IM_SYNC_REMOVAL_REASON_NOT_PRESENT_IN_DIRECTORY
		case hi.SyncRemovalReasonBindingInvalidated:
			reason = v1.IMSyncRemovalReason_IM_SYNC_REMOVAL_REASON_BINDING_INVALIDATED
		case hi.SyncRemovalReasonBindingReplaced:
			reason = v1.IMSyncRemovalReason_IM_SYNC_REMOVAL_REASON_BINDING_REPLACED
		default:
			return nil, invalidHumanInputResponse()
		}
		identity := payload.LastKnownIdentity
		result.Result = &v1.IMSyncResult_Removed{Removed: &v1.IMSyncRemovedResult{Contact: contact, Reason: reason, LastKnownIdentity: &v1.IMSyncIdentitySnapshot{IdentityId: string(identity.IdentityID), ProviderUserId: identity.ProviderUserID, DisplayName: identity.DisplayName, Email: identity.Email}}}
	default:
		return nil, invalidHumanInputResponse()
	}
	return result, nil
}
func resultBucket(value v1.IMSyncResultType) (hi.SyncResultType, error) {
	switch value {
	case v1.IMSyncResultType_IM_SYNC_RESULT_TYPE_ADDED:
		return hi.SyncResultTypeAdded, nil
	case v1.IMSyncResultType_IM_SYNC_RESULT_TYPE_NOT_MATCHED:
		return hi.SyncResultTypeNotMatched, nil
	case v1.IMSyncResultType_IM_SYNC_RESULT_TYPE_FAILED:
		return hi.SyncResultTypeFailed, nil
	case v1.IMSyncResultType_IM_SYNC_RESULT_TYPE_REMOVED:
		return hi.SyncResultTypeRemoved, nil
	case v1.IMSyncResultType_IM_SYNC_RESULT_TYPE_SKIPPED:
		return hi.SyncResultTypeSkipped, nil
	default:
		return "", eeerrors.ErrorInvalidArgument
	}
}

const (
	humanInputDefaultPage  int32 = 1
	humanInputDefaultLimit int32 = 20
	humanInputMaxLimit     int32 = 100
)

func humanInputPage(page, limit int32, keyword string) (hi.PageQuery, error) {
	if page < 0 || limit < 0 || limit > humanInputMaxLimit {
		return hi.PageQuery{}, eeerrors.ErrorInvalidArgument
	}
	if page == 0 {
		page = humanInputDefaultPage
	}
	if limit == 0 {
		limit = humanInputDefaultLimit
	}
	return hi.PageQuery{Page: page, Limit: limit, Keyword: keyword}, nil
}
func validHumanInputPage[T any](page *hi.Page[T], query hi.PageQuery) bool {
	return page != nil && page.Data != nil && page.Page == query.Page && page.Limit == query.Limit && page.Total >= 0 && len(page.Data) <= int(page.Limit)
}
