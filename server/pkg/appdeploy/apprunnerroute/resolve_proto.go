package apprunnerroute

import (
	v1 "github.com/langgenius/dify-enterprise/pkg/apis/appdeploy/v1"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/runtimeidentity"
)

// The inner resolve wire types carry the target kind as a proto enum, while
// gateway routing and cache data use this package's domain-string vocabulary.
// These helpers keep that translation out of Enterprise and Caddy callers.

func (r APITokenResolution) ToResolveResponse() *v1.ResolveApiTokenRouteResponse {
	reply := &v1.ResolveApiTokenRouteResponse{Decision: string(r.Decision)}
	if r.Route == nil {
		return reply
	}
	reply.EnvironmentId = r.Route.EnvironmentID
	reply.TargetKind = targetKindToProto(r.Route.TargetKind)
	reply.Namespace = r.Route.Namespace
	reply.ServiceName = r.Route.ServiceName
	reply.ServicePort = r.Route.ServicePort
	reply.DirectUpstream = r.Route.DirectUpstream
	reply.AppId = r.Route.AppID
	reply.TenantId = r.Route.TenantID
	reply.DeploymentId = r.Route.DeploymentID
	reply.AssignmentGeneration = r.Route.AssignmentGeneration
	reply.ServingRevisionId = r.Route.ServingRevisionID
	return reply
}

func APITokenResolutionFromResolveResponse(reply *v1.ResolveApiTokenRouteResponse) APITokenResolution {
	if reply == nil {
		return APITokenResolution{}
	}
	return APITokenResolution{
		Decision: APITokenDecision(reply.GetDecision()),
		Route: &CachedRoute{
			EnvironmentID:        reply.GetEnvironmentId(),
			TargetKind:           targetKindFromProto(reply.GetTargetKind()),
			Namespace:            reply.GetNamespace(),
			ServiceName:          reply.GetServiceName(),
			ServicePort:          reply.GetServicePort(),
			DirectUpstream:       reply.GetDirectUpstream(),
			AppID:                reply.GetAppId(),
			TenantID:             reply.GetTenantId(),
			DeploymentID:         reply.GetDeploymentId(),
			AssignmentGeneration: reply.GetAssignmentGeneration(),
			ServingRevisionID:    reply.GetServingRevisionId(),
		},
	}
}

func (r WebAppResolution) ToResolveResponse() *v1.ResolveWebAppRouteResponse {
	reply := &v1.ResolveWebAppRouteResponse{
		Decision:           string(r.Decision),
		UserId:             r.UserID,
		UserFrom:           string(r.UserFrom),
		UserAuthType:       string(r.UserAuthType),
		FileGrant:          r.FileGrant,
		FileGrantExpiresAt: r.FileGrantExpiresAt,
	}
	if r.Route == nil {
		return reply
	}
	reply.EnvironmentId = r.Route.EnvironmentID
	reply.TargetKind = targetKindToProto(r.Route.TargetKind)
	reply.Namespace = r.Route.Namespace
	reply.ServiceName = r.Route.ServiceName
	reply.ServicePort = r.Route.ServicePort
	reply.DirectUpstream = r.Route.DirectUpstream
	reply.AppId = r.Route.AppID
	reply.TenantId = r.Route.TenantID
	reply.DeploymentId = r.Route.DeploymentID
	reply.AssignmentGeneration = r.Route.AssignmentGeneration
	reply.ServingRevisionId = r.Route.ServingRevisionID
	return reply
}

func WebAppResolutionFromResolveResponse(reply *v1.ResolveWebAppRouteResponse) WebAppResolution {
	if reply == nil {
		return WebAppResolution{}
	}
	return WebAppResolution{
		Decision:           WebAppDecision(reply.GetDecision()),
		UserID:             reply.GetUserId(),
		UserFrom:           runtimeidentity.UserFrom(reply.GetUserFrom()),
		UserAuthType:       runtimeidentity.UserAuthType(reply.GetUserAuthType()),
		FileGrant:          reply.GetFileGrant(),
		FileGrantExpiresAt: reply.GetFileGrantExpiresAt(),
		Route: &CachedRoute{
			EnvironmentID:        reply.GetEnvironmentId(),
			TargetKind:           targetKindFromProto(reply.GetTargetKind()),
			Namespace:            reply.GetNamespace(),
			ServiceName:          reply.GetServiceName(),
			ServicePort:          reply.GetServicePort(),
			DirectUpstream:       reply.GetDirectUpstream(),
			AppID:                reply.GetAppId(),
			TenantID:             reply.GetTenantId(),
			DeploymentID:         reply.GetDeploymentId(),
			AssignmentGeneration: reply.GetAssignmentGeneration(),
			ServingRevisionID:    reply.GetServingRevisionId(),
		},
	}
}

func targetKindToProto(kind string) v1.RouteTargetKind {
	switch kind {
	case TargetKindK8sService:
		return v1.RouteTargetKind_ROUTE_TARGET_KIND_K8S_SERVICE
	case TargetKindDirect:
		return v1.RouteTargetKind_ROUTE_TARGET_KIND_DIRECT_UPSTREAM
	default:
		return v1.RouteTargetKind_ROUTE_TARGET_KIND_UNSPECIFIED
	}
}

func targetKindFromProto(kind v1.RouteTargetKind) string {
	switch kind {
	case v1.RouteTargetKind_ROUTE_TARGET_KIND_K8S_SERVICE:
		return TargetKindK8sService
	case v1.RouteTargetKind_ROUTE_TARGET_KIND_DIRECT_UPSTREAM:
		return TargetKindDirect
	default:
		return ""
	}
}
