package humaninput

type Provider string

const (
	ProviderFeishu   Provider = "feishu"
	ProviderLark     Provider = "lark"
	ProviderSlack    Provider = "slack"
	ProviderDingTalk Provider = "ding_talk"
	ProviderMSTeams  Provider = "ms_teams"
	ProviderWeCom    Provider = "we_com"
)

type ChannelStatus string

const (
	ChannelStatusConnected          ChannelStatus = "connected"
	ChannelStatusInvalidCredentials ChannelStatus = "invalid_credentials"
	ChannelStatusConnectionFailure  ChannelStatus = "connection_failure"
)

type IdentityBindingStatus string

const (
	IdentityBindingStatusBound   IdentityBindingStatus = "bound"
	IdentityBindingStatusUnbound IdentityBindingStatus = "unbound"
)

type SyncRunStatus string

const (
	SyncRunStatusQueued    SyncRunStatus = "queued"
	SyncRunStatusRunning   SyncRunStatus = "running"
	SyncRunStatusSucceeded SyncRunStatus = "succeeded"
	SyncRunStatusFailed    SyncRunStatus = "failed"
)

type SyncResultType string

const (
	SyncResultTypeAdded      SyncResultType = "added"
	SyncResultTypeNotMatched SyncResultType = "not_matched"
	SyncResultTypeFailed     SyncResultType = "failed"
	SyncResultTypeRemoved    SyncResultType = "removed"
	SyncResultTypeSkipped    SyncResultType = "skipped"
)

type SyncRemovalReason string

const (
	SyncRemovalReasonNotPresentInDirectory SyncRemovalReason = "not_present_in_directory"
	SyncRemovalReasonBindingInvalidated    SyncRemovalReason = "binding_invalidated"
	SyncRemovalReasonBindingReplaced       SyncRemovalReason = "binding_replaced"
)
