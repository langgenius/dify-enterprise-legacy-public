package enforcement

const (
	resolveMembershipKeyPrefix = "rg:resolve:memberships:"
	resolveGroupStateKeyPrefix = "rg:resolve:group:"
)

func ResolveMembershipCacheKey(appID string) string {
	return resolveMembershipKeyPrefix + appID
}

func ResolveGroupStateCacheKey(groupID string) string {
	return resolveGroupStateKeyPrefix + groupID
}

// ResolvedGroup is the unified shape for an enabled resource group attached
// to an app. Disabled groups are filtered upstream by the EnterpriseAPI, so
// any ResolvedGroup that reaches the runtime is enforceable.
type ResolvedGroup struct {
	MembershipID string  `json:"membership_id,omitempty"`
	ID           string  `json:"id"`
	Limits       []Limit `json:"limits"`
}

type ResolveResult struct {
	Groups []ResolvedGroup `json:"groups"`
}

type RequestAdmission struct {
	Marker              string   `json:"marker,omitempty"`
	ConcurrencyGroupIDs []string `json:"concurrency_group_ids,omitempty"`
}

type RequestResolution struct {
	AppID        string            `json:"app_id"`
	Groups       []ResolvedGroup   `json:"groups"`
	Blocked      bool              `json:"blocked,omitempty"`
	BlockGroupID string            `json:"block_group_id,omitempty"`
	BlockReason  string            `json:"block_reason,omitempty"`
	Admission    *RequestAdmission `json:"admission,omitempty"`
}
