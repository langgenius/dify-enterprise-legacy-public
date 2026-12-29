package apprunnerroute

const HeaderClientUpstream = "X-Dify-Upstream"

type CachedRoute struct {
	EnvironmentID        string `json:"environmentId"`
	TargetKind           string `json:"targetKind"`
	Namespace            string `json:"namespace"`
	ServiceName          string `json:"serviceName"`
	ServicePort          int32  `json:"servicePort"`
	DirectUpstream       string `json:"directUpstream,omitempty"`
	AppID                string `json:"appId"`
	TenantID             string `json:"tenantId"`
	DeploymentID         string `json:"deploymentId,omitempty"`
	AssignmentGeneration int64  `json:"assignmentGeneration,omitempty"`
	ServingRevisionID    string `json:"servingRevisionId,omitempty"`
}

func (r CachedRoute) TargetUpstream() (string, error) {
	return (RouteTarget{
		Kind:           r.TargetKind,
		Namespace:      r.Namespace,
		ServiceName:    r.ServiceName,
		ServicePort:    r.ServicePort,
		DirectUpstream: r.DirectUpstream,
	}).Upstream()
}
