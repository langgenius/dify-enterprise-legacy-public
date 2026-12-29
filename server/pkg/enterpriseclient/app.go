package enterpriseclient

import (
	"context"
	"fmt"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/enterprise/v1"
	"github.com/langgenius/dify-enterprise/pkg/resource-group/enforcement"
)

func (c *Client) Resolve(ctx context.Context, identity enforcement.ExtractedIdentity) (*enforcement.RequestResolution, error) {
	ctx, cancel := c.callContext(ctx)
	defer cancel()
	req := &v1.InnerResolveRequest{}
	switch identity.Type {
	case v1.IdentityType_IDENTITY_TYPE_APP_ID:
		req.Identity = &v1.InnerResolveRequest_AppId{AppId: identity.Value}
	case v1.IdentityType_IDENTITY_TYPE_TOKEN:
		req.Identity = &v1.InnerResolveRequest_Token{Token: identity.Value}
	case v1.IdentityType_IDENTITY_TYPE_APP_CODE:
		req.Identity = &v1.InnerResolveRequest_AppCode{AppCode: identity.Value}
	default:
		return &enforcement.RequestResolution{}, nil
	}
	resp, err := c.rgInner.InnerResolve(ctx, req)
	if err != nil {
		return nil, fmt.Errorf("resolve request: %w", err)
	}
	groups := make([]enforcement.ResolvedGroup, 0, len(resp.Groups))
	for _, g := range resp.Groups {
		limits := protoGroupLimits(g)
		resolved := enforcement.ResolvedGroup{
			MembershipID: g.MembershipId,
			ID:           g.Id,
			Limits:       limits,
		}
		groups = append(groups, resolved)
	}
	if resp.AppId == "" {
		return &enforcement.RequestResolution{}, nil
	}
	resolution := &enforcement.RequestResolution{
		AppID:        resp.AppId,
		Groups:       groups,
		Blocked:      resp.Blocked,
		BlockGroupID: resp.BlockGroupId,
		BlockReason:  resp.BlockReason,
	}
	if admission := resp.GetAdmission(); admission != nil && admission.GetMarker() != "" {
		resolution.Admission = &enforcement.RequestAdmission{Marker: admission.GetMarker(), ConcurrencyGroupIDs: admission.GetConcurrencyGroupIds()}
	}
	return resolution, nil
}

func protoGroupLimits(g *v1.InnerGroupConfig) []enforcement.Limit {
	limits := make([]enforcement.Limit, 0, len(g.GetLimits()))
	for _, limit := range g.GetLimits() {
		limits = append(limits, enforcement.Limit{
			Type:      limit.GetType(),
			Threshold: limit.GetThreshold(),
			Action:    limit.GetAction(),
			Reached:   limit.GetReached(),
		})
	}
	return limits
}

func (c *Client) ReleaseAdmission(ctx context.Context, admission *enforcement.RequestAdmission) error {
	if admission == nil || admission.Marker == "" || len(admission.ConcurrencyGroupIDs) == 0 {
		return nil
	}
	ctx, cancel := c.callContext(ctx)
	defer cancel()
	_, err := c.rgInner.InnerReleaseAdmission(ctx, &v1.InnerReleaseAdmissionRequest{Admission: &v1.InnerAdmission{Marker: admission.Marker, ConcurrencyGroupIds: admission.ConcurrencyGroupIDs}})
	if err != nil {
		return fmt.Errorf("release request admission: %w", err)
	}
	return nil
}

func (c *Client) callContext(ctx context.Context) (context.Context, context.CancelFunc) {
	if c.timeout <= 0 {
		return ctx, func() {}
	}
	return context.WithTimeout(ctx, c.timeout)
}
