package quota

// QuotaStats represents aggregated token usage stats for a resource group.
type QuotaStats struct {
	TotalTokens int64
	TokenQuota  int64
	Exceeded    bool
}
