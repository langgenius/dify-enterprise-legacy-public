// Package humaninput implements Dify's deployment Human Input v2 HTTP contract.
package humaninput

import "encoding/json"

type ChannelId string
type ContactId string
type BindingId string
type IdentityId string

type ChannelCommand struct {
	Credentials           Credentials `json:"credentials"`
	ExpectedConfigVersion string      `json:"expected_config_version,omitempty"`
}

type Channel struct {
	ID                ChannelId     `json:"id"`
	Provider          Provider      `json:"provider"`
	DisplayIdentifier string        `json:"display_identifier"`
	Status            ChannelStatus `json:"status"`
	StatusDescription string        `json:"status_description"`
	ConfigVersion     string        `json:"config_version"`
	WebhookURL        string        `json:"webhook_url"`
	CreatedAt         *int64        `json:"created_at"`
	UpdatedAt         *int64        `json:"updated_at"`
}
type ProvidersResponse struct {
	Providers []struct {
		Provider Provider `json:"provider"`
	} `json:"im_providers"`
}
type ChannelsResponse struct {
	Channels []Channel `json:"channels"`
}
type ChannelResponse struct {
	Summary *Channel `json:"summary"`
}
type ChannelDetail struct {
	Summary     *Channel      `json:"summary"`
	Credentials Configuration `json:"credentials"`
}
type DeleteChannelResponse struct {
	ChannelID ChannelId `json:"channel_id"`
}
type TestResponse struct {
	Status            ChannelStatus `json:"status"`
	StatusDescription string        `json:"status_description"`
}

type Page[T any] struct {
	Data  []T   `json:"data"`
	Page  int32 `json:"page"`
	Limit int32 `json:"limit"`
	Total int32 `json:"total"`
}
type PageQuery struct {
	Keyword     string
	Page, Limit int32
}
type Binding struct {
	ID       BindingId `json:"id"`
	Provider Provider  `json:"provider"`
}
type MemberIMContact struct {
	ContactID ContactId `json:"contact_id"`
	Bindings  []Binding `json:"im_bindings"`
}

type MemberIMContactsResponse struct {
	ContactsByAccountID map[string]MemberIMContact `json:"im_contacts_by_account_id"`
}

type Contact struct {
	ID        ContactId `json:"id"`
	Name      string    `json:"name"`
	Email     string    `json:"email"`
	AvatarURL string    `json:"avatar_url"`
	JoinedAt  *int64    `json:"joined_at"`
	Bindings  []Binding `json:"im_bindings"`
}
type IdentityDetail struct {
	ID             IdentityId `json:"id"`
	ProviderUserID string     `json:"provider_user_id"`
	DisplayName    string     `json:"display_name"`
	Email          string     `json:"email"`
}
type BindingDetail struct {
	Binding
	Identity *IdentityDetail `json:"identity"`
}
type ContactResponse struct {
	Contact *Contact `json:"contact"`
}
type ContactDetail struct {
	Contact  *Contact        `json:"contact"`
	Bindings []BindingDetail `json:"im_binding_details"`
}
type Identity struct {
	IdentityDetail
	Provider      Provider              `json:"provider"`
	BindingStatus IdentityBindingStatus `json:"binding_status"`
}
type SetBindingCommand struct {
	IdentityID IdentityId `json:"identity_id"`
}
type DeleteBindingResponse struct {
	BindingID BindingId `json:"binding_id"`
}
type CreateSyncCommand struct {
	StartedBySysUserID string `json:"started_by_sys_user_id"`
}
type ResultCounts struct {
	Added      int32 `json:"added"`
	NotMatched int32 `json:"not_matched"`
	Failed     int32 `json:"failed"`
	Removed    int32 `json:"removed"`
	Skipped    int32 `json:"skipped"`
}
type SyncRun struct {
	ID                   string        `json:"id"`
	Status               SyncRunStatus `json:"status"`
	Provider             Provider      `json:"provider"`
	ChannelID            ChannelId     `json:"channel_id"`
	ChannelConfigVersion int64         `json:"channel_config_version"`
	StartedAt            *int64        `json:"started_at"`
	FinishedAt           *int64        `json:"finished_at"`
	ErrorMessage         *string       `json:"error_message"`
	ResultCounts         *ResultCounts `json:"result_counts"`
	StartedBySysUserID   *string       `json:"started_by_sys_user_id"`
	InitiatorDisplayName string        `json:"initiator_display_name"`
}
type SyncResponse struct {
	Run *SyncRun `json:"run"`
}
type ContactSummary struct {
	ID        ContactId `json:"id"`
	Name      string    `json:"name"`
	Email     string    `json:"email"`
	AvatarURL string    `json:"avatar_url"`
	CreatedAt *int64    `json:"created_at"`
}
type DirectoryEntry struct {
	ProviderUserID string  `json:"provider_user_id"`
	DisplayName    *string `json:"display_name"`
	Email          *string `json:"email"`
}
type IdentitySnapshot struct {
	IdentityID IdentityId `json:"identity_id"`
	DirectoryEntry
}

// ResultPayload is selected by the type field in a Dify sync result.
type ResultPayload interface {
	Type() SyncResultType
	isResultPayload()
}

type SyncAddedResult struct {
	Contact *ContactSummary `json:"contact"`
	Entry   *DirectoryEntry `json:"entry"`
}

func (*SyncAddedResult) Type() SyncResultType { return SyncResultTypeAdded }
func (*SyncAddedResult) isResultPayload()     {}

type SyncNotMatchedResult struct {
	Entry *DirectoryEntry `json:"entry"`
}

func (*SyncNotMatchedResult) Type() SyncResultType { return SyncResultTypeNotMatched }
func (*SyncNotMatchedResult) isResultPayload()     {}

type SyncFailedResult struct {
	Entry  *DirectoryEntry `json:"entry"`
	Reason string          `json:"reason"`
}

func (*SyncFailedResult) Type() SyncResultType { return SyncResultTypeFailed }
func (*SyncFailedResult) isResultPayload()     {}

type SyncRemovedResult struct {
	Contact           *ContactSummary   `json:"contact"`
	LastKnownIdentity *IdentitySnapshot `json:"last_known_identity"`
	Reason            SyncRemovalReason `json:"reason"`
}

func (*SyncRemovedResult) Type() SyncResultType { return SyncResultTypeRemoved }
func (*SyncRemovedResult) isResultPayload()     {}

type SyncSkippedResult struct {
	Contact *ContactSummary `json:"contact"`
	Entry   *DirectoryEntry `json:"entry"`
}

func (*SyncSkippedResult) Type() SyncResultType { return SyncResultTypeSkipped }
func (*SyncSkippedResult) isResultPayload()     {}

type SyncResult struct {
	ID     string        `json:"id"`
	Result ResultPayload `json:"result"`
}

func (r *SyncResult) UnmarshalJSON(data []byte) error {
	var wire struct {
		ID     string          `json:"id"`
		Result json.RawMessage `json:"result"`
	}
	if err := json.Unmarshal(data, &wire); err != nil {
		return err
	}
	if len(wire.Result) == 0 {
		return ErrInvalidResponse
	}

	var tag struct {
		Type SyncResultType `json:"type"`
	}
	if err := json.Unmarshal(wire.Result, &tag); err != nil {
		return err
	}

	var result ResultPayload
	switch tag.Type {
	case SyncResultTypeAdded:
		result = &SyncAddedResult{}
	case SyncResultTypeNotMatched:
		result = &SyncNotMatchedResult{}
	case SyncResultTypeFailed:
		result = &SyncFailedResult{}
	case SyncResultTypeRemoved:
		result = &SyncRemovedResult{}
	case SyncResultTypeSkipped:
		result = &SyncSkippedResult{}
	default:
		return ErrInvalidResponse
	}
	if err := json.Unmarshal(wire.Result, result); err != nil {
		return err
	}
	*r = SyncResult{ID: wire.ID, Result: result}
	return nil
}
