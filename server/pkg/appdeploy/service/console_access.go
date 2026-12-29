package service

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/langgenius/dify-enterprise/pkg/access"
	v1 "github.com/langgenius/dify-enterprise/pkg/apis/appdeploy/v1"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/consoleauth"
)

type DifyServiceAPIURL string
type DifyWebAppURL string

type ConsoleAccessService struct {
	v1.UnimplementedConsoleAccessServiceServer

	webAppSettings   *biz.EnvironmentWebAppSettingUsecase
	apiSettings      *biz.EnvironmentAPISettingUsecase
	apiKeys          *biz.APIKeyUsecase
	subjects         biz.SubjectRepo
	environmentQuery *biz.EnvironmentQueryUsecase
	serviceAPIURL    string
	webAppURL        string
}

var _ v1.ConsoleAccessServiceServer = (*ConsoleAccessService)(nil)

func NewConsoleAccessService(
	webAppSettings *biz.EnvironmentWebAppSettingUsecase,
	apiSettings *biz.EnvironmentAPISettingUsecase,
	apiKeys *biz.APIKeyUsecase,
	subjects biz.SubjectRepo,
	environmentQuery *biz.EnvironmentQueryUsecase,
	serviceAPIURL DifyServiceAPIURL,
	webAppURL DifyWebAppURL,
) *ConsoleAccessService {
	return &ConsoleAccessService{
		webAppSettings:   webAppSettings,
		apiSettings:      apiSettings,
		apiKeys:          apiKeys,
		subjects:         subjects,
		environmentQuery: environmentQuery,
		serviceAPIURL:    string(serviceAPIURL),
		webAppURL:        string(webAppURL),
	}
}

func (s *ConsoleAccessService) GetEnvironmentSite(
	ctx context.Context,
	req *v1.GetEnvironmentSiteRequest,
) (*v1.EnvironmentSite, error) {
	principal, environment, err := s.authorizeEnvironmentIncludingDeleting(ctx, req.GetAppId(), req.GetEnvironmentId())
	if err != nil {
		return nil, err
	}
	setting, err := s.webAppSettings.GetOrDefault(ctx, consoleDeploymentRef(principal, environment.ID))
	if err != nil {
		return nil, mapError(err)
	}
	return s.environmentSite(setting), nil
}

func (s *ConsoleAccessService) UpdateEnvironmentSite(
	ctx context.Context,
	req *v1.UpdateEnvironmentSiteRequest,
) (*v1.EnvironmentSite, error) {
	principal, environment, err := s.authorizeEnvironment(ctx, req.GetAppId(), req.GetEnvironmentId())
	if err != nil {
		return nil, err
	}
	accessRef := consoleDeploymentRef(principal, environment.ID)
	setting, err := s.webAppSettings.SetEnabled(ctx, accessRef, req.GetSite().GetEnabled())
	if err != nil {
		return nil, mapError(err)
	}
	return s.environmentSite(setting), nil
}

func (s *ConsoleAccessService) ResetEnvironmentSiteAccessToken(
	ctx context.Context,
	req *v1.ResetEnvironmentSiteAccessTokenRequest,
) (*v1.EnvironmentSite, error) {
	principal, environment, err := s.authorizeEnvironment(ctx, req.GetAppId(), req.GetEnvironmentId())
	if err != nil {
		return nil, err
	}
	setting, err := s.webAppSettings.ResetAppCode(ctx, consoleDeploymentRef(principal, environment.ID))
	if err != nil {
		return nil, mapError(err)
	}
	return s.environmentSite(setting), nil
}

func (s *ConsoleAccessService) environmentSite(setting *biz.EnvironmentWebAppSetting) *v1.EnvironmentSite {
	return &v1.EnvironmentSite{
		Enabled:    setting.Enabled,
		Code:       setting.AppCode,
		AppBaseUrl: normalizeBaseURL(s.webAppURL),
		AccessMode: setting.Mode.String(),
	}
}

func (s *ConsoleAccessService) GetEnvironmentAPI(
	ctx context.Context,
	req *v1.GetEnvironmentAPIRequest,
) (*v1.EnvironmentAPI, error) {
	principal, environment, err := s.authorizeEnvironmentIncludingDeleting(ctx, req.GetAppId(), req.GetEnvironmentId())
	if err != nil {
		return nil, err
	}
	return s.environmentAPI(ctx, consoleDeploymentRef(principal, environment.ID))
}

func (s *ConsoleAccessService) UpdateEnvironmentAPI(
	ctx context.Context,
	req *v1.UpdateEnvironmentAPIRequest,
) (*v1.EnvironmentAPI, error) {
	principal, environment, err := s.authorizeEnvironment(ctx, req.GetAppId(), req.GetEnvironmentId())
	if err != nil {
		return nil, err
	}
	accessRef := consoleDeploymentRef(principal, environment.ID)
	if _, err := s.apiSettings.SetEnabled(ctx, accessRef, req.GetApi().GetEnabled()); err != nil {
		return nil, mapError(err)
	}
	return s.environmentAPI(ctx, accessRef)
}

func (s *ConsoleAccessService) environmentAPI(
	ctx context.Context,
	ref biz.DeploymentRef,
) (*v1.EnvironmentAPI, error) {
	setting, err := s.apiSettings.GetOrDefault(ctx, ref)
	if err != nil {
		return nil, mapError(err)
	}
	keys, err := s.apiKeys.ListByDeployment(ctx, ref)
	if err != nil {
		return nil, mapError(err)
	}
	return &v1.EnvironmentAPI{
		Enabled:     setting.Enabled,
		BaseUrl:     normalizeDifyAPIBaseURL(s.serviceAPIURL),
		ApiKeyCount: uint32(len(keys)),
	}, nil
}

func (s *ConsoleAccessService) UpdateEnvironmentWebAppAccessMode(
	ctx context.Context,
	req *v1.UpdateEnvironmentWebAppAccessModeRequest,
) (*v1.EnvironmentSite, error) {
	principal, environment, err := s.authorizeEnvironment(ctx, req.GetAppId(), req.GetEnvironmentId())
	if err != nil {
		return nil, err
	}
	update := req.GetAccess()
	subjects, err := accessSubjectsFromProto(update.GetSubjects())
	if err != nil {
		return nil, err
	}
	setting, err := s.webAppSettings.Put(ctx, biz.PutEnvironmentWebAppSettingCmd{
		Ref:      consoleDeploymentRef(principal, environment.ID),
		Mode:     access.Mode(update.GetAccessMode()),
		Subjects: subjects,
	})
	if err != nil {
		return nil, mapError(err)
	}
	return s.environmentSite(setting), nil
}

func (s *ConsoleAccessService) GetEnvironmentWebAppSubjects(
	ctx context.Context,
	req *v1.GetEnvironmentWebAppSubjectsRequest,
) (*v1.GetEnvironmentWebAppSubjectsResponse, error) {
	principal, environment, err := s.authorizeEnvironmentIncludingDeleting(ctx, req.GetAppId(), req.GetEnvironmentId())
	if err != nil {
		return nil, err
	}
	setting, err := s.webAppSettings.GetOrDefault(ctx, consoleDeploymentRef(principal, environment.ID))
	if err != nil {
		return nil, mapError(err)
	}
	resolved, err := s.resolveWebAppSubjects(ctx, setting)
	if err != nil {
		return nil, err
	}
	response := &v1.GetEnvironmentWebAppSubjectsResponse{Subjects: make([]*v1.EnvironmentWebAppSubject, 0, len(resolved))}
	for _, subject := range resolved {
		response.Subjects = append(response.Subjects, accessSubjectToProto(subject))
	}
	return response, nil
}

func (s *ConsoleAccessService) ListEnvironmentApiKeys(
	ctx context.Context,
	req *v1.ListEnvironmentApiKeysRequest,
) (*v1.ListEnvironmentApiKeysResponse, error) {
	principal, environment, err := s.authorizeEnvironmentIncludingDeleting(ctx, req.GetAppId(), req.GetEnvironmentId())
	if err != nil {
		return nil, err
	}
	keys, err := s.apiKeys.ListByDeployment(ctx, consoleDeploymentRef(principal, environment.ID))
	if err != nil {
		return nil, mapError(err)
	}
	items := make([]*v1.EnvironmentApiKey, 0, len(keys))
	for _, key := range keys {
		items = append(items, apiKeyToProto(key))
	}
	return &v1.ListEnvironmentApiKeysResponse{Data: items}, nil
}

func (s *ConsoleAccessService) CreateEnvironmentApiKey(
	ctx context.Context,
	req *v1.CreateEnvironmentApiKeyRequest,
) (*v1.EnvironmentApiKey, error) {
	principal, environment, err := s.authorizeEnvironment(ctx, req.GetAppId(), req.GetEnvironmentId())
	if err != nil {
		return nil, err
	}
	key, err := s.apiKeys.Create(ctx, biz.CreateAPIKeyCmd{
		Ref:       consoleDeploymentRef(principal, environment.ID),
		CreatedBy: principal.AccountID,
	})
	if err != nil {
		return nil, mapError(err)
	}
	return apiKeyToProto(key), nil
}

func (s *ConsoleAccessService) DeleteEnvironmentApiKey(
	ctx context.Context,
	req *v1.DeleteEnvironmentApiKeyRequest,
) (*v1.DeleteEnvironmentApiKeyResponse, error) {
	principal, environment, err := s.authorizeEnvironment(ctx, req.GetAppId(), req.GetEnvironmentId())
	if err != nil {
		return nil, err
	}
	apiKeyID, err := parseUUID(req.GetApiKeyId(), v1.ErrorReason_APPDEPLOY_INVALID_API_KEY_ID.String())
	if err != nil {
		return nil, err
	}
	if err := s.apiKeys.Delete(ctx, biz.DeleteAPIKeyCmd{
		Ref:      consoleDeploymentRef(principal, environment.ID),
		APIKeyID: apiKeyID,
	}); err != nil {
		return nil, mapError(err)
	}
	return &v1.DeleteEnvironmentApiKeyResponse{}, nil
}

func (s *ConsoleAccessService) GetEnvironmentMCPServer(
	ctx context.Context,
	req *v1.GetEnvironmentMCPServerRequest,
) (*v1.EnvironmentMCPServer, error) {
	if _, _, err := s.authorizeEnvironmentIncludingDeleting(ctx, req.GetAppId(), req.GetEnvironmentId()); err != nil {
		return nil, err
	}
	return &v1.EnvironmentMCPServer{}, nil
}

func (s *ConsoleAccessService) ListEnvironmentTriggers(
	ctx context.Context,
	req *v1.ListEnvironmentTriggersRequest,
) (*v1.ListEnvironmentTriggersResponse, error) {
	if _, _, err := s.authorizeEnvironmentIncludingDeleting(ctx, req.GetAppId(), req.GetEnvironmentId()); err != nil {
		return nil, err
	}
	return &v1.ListEnvironmentTriggersResponse{Data: []*v1.EnvironmentTrigger{}}, nil
}

func (s *ConsoleAccessService) authorizeEnvironment(
	ctx context.Context,
	rawAppID string,
	rawEnvironmentID string,
) (consoleauth.Principal, *biz.Environment, error) {
	principal, environmentID, err := environmentPrincipal(ctx, rawAppID, rawEnvironmentID)
	if err != nil {
		return consoleauth.Principal{}, nil, err
	}
	environment, err := s.environmentQuery.Get(ctx, environmentID)
	if err != nil {
		return consoleauth.Principal{}, nil, mapError(err)
	}
	return principal, environment, nil
}

func (s *ConsoleAccessService) authorizeEnvironmentIncludingDeleting(
	ctx context.Context,
	rawAppID string,
	rawEnvironmentID string,
) (consoleauth.Principal, *biz.Environment, error) {
	principal, environmentID, err := environmentPrincipal(ctx, rawAppID, rawEnvironmentID)
	if err != nil {
		return consoleauth.Principal{}, nil, err
	}
	environment, err := s.environmentQuery.GetIncludingDeleting(ctx, environmentID)
	if err != nil {
		return consoleauth.Principal{}, nil, mapError(err)
	}
	return principal, environment, nil
}

func environmentPrincipal(
	ctx context.Context,
	rawAppID string,
	rawEnvironmentID string,
) (consoleauth.Principal, uuid.UUID, error) {
	principal, err := consoleauth.RequirePrincipal(ctx, rawAppID)
	if err != nil {
		return consoleauth.Principal{}, uuid.Nil, err
	}
	environmentID, err := parseUUID(rawEnvironmentID, v1.ErrorReason_APPDEPLOY_INVALID_ENVIRONMENT_ID.String())
	if err != nil {
		return consoleauth.Principal{}, uuid.Nil, err
	}
	return principal, environmentID, nil
}

func accessSubjectsFromProto(subjects []*v1.EnvironmentWebAppSubject) ([]biz.EnvironmentWebAppACLRef, error) {
	out := make([]biz.EnvironmentWebAppACLRef, 0, len(subjects))
	for _, subject := range subjects {
		subjectID, err := parseUUID(subject.GetSubjectId(), v1.ErrorReason_APPDEPLOY_INVALID_SUBJECT_ID.String())
		if err != nil {
			return nil, err
		}
		subjectType := access.SubjectType(subject.GetSubjectType())
		if !subjectType.Valid() {
			return nil, mapError(biz.ErrInvalidArgument)
		}
		out = append(out, biz.EnvironmentWebAppACLRef{
			SubjectType: subjectType, SubjectID: subjectID,
		})
	}
	return out, nil
}

func accessSubjectToProto(subject biz.ResolvedSubject) *v1.EnvironmentWebAppSubject {
	out := &v1.EnvironmentWebAppSubject{
		SubjectId:   subject.SubjectID.String(),
		SubjectType: subject.SubjectType.String(),
	}
	if subject.Group != nil {
		out.GroupData = &v1.EnvironmentWebAppSubject_GroupData{
			Id: subject.Group.ID.String(), Name: subject.Group.Name, GroupSize: int32(subject.Group.GroupSize),
		}
	}
	if subject.Account != nil {
		out.AccountData = &v1.EnvironmentWebAppSubject_AccountData{
			Id: subject.Account.ID.String(), Name: subject.Account.Name,
			Email: subject.Account.Email, Avatar: subject.Account.Avatar,
		}
	}
	return out
}

func (s *ConsoleAccessService) resolveWebAppSubjects(
	ctx context.Context,
	setting *biz.EnvironmentWebAppSetting,
) ([]biz.ResolvedSubject, error) {
	refs := make([]biz.EnvironmentWebAppACLRef, 0, len(setting.Subjects))
	for _, subject := range setting.Subjects {
		refs = append(refs, biz.EnvironmentWebAppACLRef{SubjectType: subject.SubjectType, SubjectID: subject.SubjectID})
	}
	if len(refs) == 0 {
		return []biz.ResolvedSubject{}, nil
	}
	resolved, err := s.subjects.Lookup(ctx, refs)
	if err != nil {
		return nil, mapError(err)
	}
	return resolved, nil
}

func apiKeyToProto(key *biz.APIKey) *v1.EnvironmentApiKey {
	if key == nil {
		return nil
	}
	out := &v1.EnvironmentApiKey{
		Id: key.ID.String(), Type: "app", Token: key.Token,
		CreatedAt: unixSeconds(key.CreatedAt),
	}
	if key.LastUsedAt != nil {
		lastUsedAt := unixSeconds(*key.LastUsedAt)
		out.LastUsedAt = &lastUsedAt
	}
	return out
}

func normalizeDifyAPIBaseURL(base string) string {
	return difyServiceAPIBaseURL(base, "/v2")
}

func difyServiceAPIBaseURL(base, version string) string {
	base = normalizeBaseURL(base)
	for _, suffix := range []string{"/v1", "/v2"} {
		if strings.HasSuffix(base, suffix) {
			base = strings.TrimSuffix(base, suffix)
			break
		}
	}
	if base == "" {
		return ""
	}
	return base + version
}

func normalizeBaseURL(base string) string {
	return strings.TrimRight(strings.TrimSpace(base), "/")
}

func consoleDeploymentRef(principal consoleauth.Principal, environmentID uuid.UUID) biz.DeploymentRef {
	return biz.DeploymentRef{TenantID: principal.TenantID, AppID: principal.AppID, EnvironmentID: environmentID}
}
