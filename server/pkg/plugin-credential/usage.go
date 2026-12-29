package plugincredential

// WorkflowUsageInfo contains information about workflow/agent usage of a credential
type WorkflowUsageInfo struct {
	ID                string
	AppID             string
	AppIcon           string
	AppName           string
	AppIconBackground string
}

// DeduplicateWorkflows removes duplicate workflows based on AppID
func DeduplicateWorkflows(workflows []*WorkflowUsageInfo) []*WorkflowUsageInfo {
	seen := make(map[string]bool)
	result := make([]*WorkflowUsageInfo, 0, len(workflows))
	for _, workflow := range workflows {
		if workflow != nil && !seen[workflow.AppID] {
			seen[workflow.AppID] = true
			result = append(result, workflow)
		}
	}
	return result
}
