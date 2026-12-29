package service

import (
	"context"
	v1 "github.com/langgenius/dify-enterprise/pkg/apis/enterprise/v1"
	"github.com/langgenius/dify-enterprise/pkg/difyclient"
	hi "github.com/langgenius/dify-enterprise/pkg/difyclient/humaninput"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/biz"
	eeerrors "github.com/langgenius/dify-enterprise/pkg/enterprise/errors"
	hiauth "github.com/langgenius/dify-enterprise/pkg/enterprise/humaninput"
	"google.golang.org/protobuf/types/known/emptypb"
)

type HumanInputService struct {
	client hi.ControlPlane
	users  biz.UserRepo
}

func NewHumanInputService(client difyclient.DifyInterface, users biz.UserRepo) *HumanInputService {
	return &HumanInputService{client: client.APIV1().HumanInput(), users: users}
}

var _ v1.EnterpriseIMChannelHTTPServer = (*HumanInputService)(nil)
var _ v1.EnterpriseContactHTTPServer = (*HumanInputService)(nil)
var _ v1.EnterpriseIMSyncHTTPServer = (*HumanInputService)(nil)

func (s *HumanInputService) ListIMChannelProviders(ctx context.Context, req *v1.ListIMChannelProvidersRequest) (*v1.ListIMChannelProvidersResponse, error) {
	response, err := s.client.ListChannelProviders(ctx)
	if err != nil {
		return nil, humanInputError(err)
	}
	if response == nil || response.Providers == nil {
		return nil, invalidHumanInputResponse()
	}
	result := &v1.ListIMChannelProvidersResponse{Providers: make([]v1.IMProvider, 0, len(response.Providers))}
	for _, item := range response.Providers {
		provider, err := providerFromDify(item.Provider)
		if err != nil {
			return nil, err
		}
		result.Providers = append(result.Providers, provider)
	}
	return result, nil
}
func (s *HumanInputService) ListIMChannels(ctx context.Context, req *v1.ListIMChannelsRequest) (*v1.ListIMChannelsResponse, error) {
	response, err := s.client.ListChannels(ctx)
	if err != nil {
		return nil, humanInputError(err)
	}
	if response == nil || response.Channels == nil || len(response.Channels) > 1 {
		return nil, invalidHumanInputResponse()
	}
	result := &v1.ListIMChannelsResponse{Channels: make([]*v1.IMChannel, 0, len(response.Channels))}
	for _, item := range response.Channels {
		channel, err := channelFromDify(&item)
		if err != nil {
			return nil, err
		}
		result.Channels = append(result.Channels, channel)
	}
	return result, nil
}
func (s *HumanInputService) GetIMChannel(ctx context.Context, req *v1.GetIMChannelRequest) (*v1.GetIMChannelResponse, error) {
	if err := req.Validate(); err != nil {
		return nil, eeerrors.ErrorInvalidArgument
	}
	response, err := s.client.GetChannel(ctx, hi.ChannelId(req.ChannelId))
	if err != nil {
		return nil, humanInputError(err)
	}
	if response == nil {
		return nil, invalidHumanInputResponse()
	}
	channel, err := channelFromDify(response.Summary)
	if err != nil {
		return nil, err
	}
	credentials, err := configurationFromDify(response.Credentials, response.Summary.Provider)
	if err != nil {
		return nil, err
	}
	return &v1.GetIMChannelResponse{Summary: channel, Credentials: credentials}, nil
}

func (s *HumanInputService) CreateIMChannel(ctx context.Context, req *v1.CreateIMChannelRequest) (*v1.IMChannel, error) {
	if err := req.Validate(); err != nil {
		return nil, eeerrors.ErrorInvalidArgument
	}
	credentials, err := credentialsToDify(req.Credentials, nil)
	if err != nil {
		return nil, err
	}
	response, err := s.client.CreateChannel(ctx, hi.ChannelCommand{Credentials: credentials})
	if err != nil {
		return nil, humanInputError(err)
	}
	if response == nil {
		return nil, invalidHumanInputResponse()
	}
	return channelFromDify(response.Summary)
}

func (s *HumanInputService) UpdateIMChannel(ctx context.Context, req *v1.UpdateIMChannelRequest) (*v1.IMChannel, error) {
	if err := req.Validate(); err != nil || len(req.UpdateMask.GetPaths()) == 0 {
		return nil, eeerrors.ErrorInvalidArgument
	}
	credentials, err := credentialsToDify(req.Credentials, req.UpdateMask.Paths)
	if err != nil {
		return nil, err
	}
	response, err := s.client.UpdateChannel(ctx, hi.ChannelId(req.ChannelId), hi.ChannelCommand{Credentials: credentials, ExpectedConfigVersion: req.ExpectedConfigVersion})
	if err != nil {
		return nil, humanInputError(err)
	}
	if response == nil {
		return nil, invalidHumanInputResponse()
	}
	return channelFromDify(response.Summary)
}

func (s *HumanInputService) ReplaceIMChannel(ctx context.Context, req *v1.ReplaceIMChannelRequest) (*v1.IMChannel, error) {
	if err := req.Validate(); err != nil {
		return nil, eeerrors.ErrorInvalidArgument
	}
	credentials, err := credentialsToDify(req.Credentials, nil)
	if err != nil {
		return nil, err
	}
	response, err := s.client.ReplaceChannel(ctx, hi.ChannelId(req.ChannelId), hi.ChannelCommand{Credentials: credentials, ExpectedConfigVersion: req.ExpectedConfigVersion})
	if err != nil {
		return nil, humanInputError(err)
	}
	if response == nil {
		return nil, invalidHumanInputResponse()
	}
	return channelFromDify(response.Summary)
}

func (s *HumanInputService) TestIMChannel(ctx context.Context, req *v1.TestIMChannelRequest) (*v1.TestIMChannelResponse, error) {
	if err := req.Validate(); err != nil {
		return nil, eeerrors.ErrorInvalidArgument
	}
	credentials, err := credentialsToDify(req.Credentials, nil)
	if err != nil {
		return nil, err
	}
	response, err := s.client.TestChannel(ctx, hi.ChannelCommand{Credentials: credentials})
	if err != nil {
		return nil, humanInputError(err)
	}
	if response == nil {
		return nil, invalidHumanInputResponse()
	}
	return testFromDify(response)
}

func (s *HumanInputService) DeleteIMChannel(ctx context.Context, req *v1.DeleteIMChannelRequest) (*v1.DeleteIMChannelResponse, error) {
	if err := req.Validate(); err != nil {
		return nil, eeerrors.ErrorInvalidArgument
	}
	response, err := s.client.DeleteChannel(ctx, hi.ChannelId(req.ChannelId), req.ExpectedConfigVersion)
	if err != nil {
		return nil, humanInputError(err)
	}
	if response == nil || response.ChannelID != hi.ChannelId(req.ChannelId) {
		return nil, invalidHumanInputResponse()
	}
	return &v1.DeleteIMChannelResponse{ChannelId: string(response.ChannelID)}, nil
}
func (s *HumanInputService) TestSavedIMChannel(ctx context.Context, req *v1.TestSavedIMChannelRequest) (*v1.TestIMChannelResponse, error) {
	if err := req.Validate(); err != nil {
		return nil, eeerrors.ErrorInvalidArgument
	}
	updatePaths := []string{}
	if req.UpdateMask != nil {
		updatePaths = req.UpdateMask.Paths
		if len(updatePaths) == 0 {
			return nil, eeerrors.ErrorInvalidArgument
		}
	}
	credentials, err := credentialsToDify(req.Credentials, updatePaths)
	if err != nil {
		return nil, err
	}
	response, err := s.client.TestSavedChannel(ctx, hi.ChannelId(req.ChannelId), hi.ChannelCommand{Credentials: credentials, ExpectedConfigVersion: req.ExpectedConfigVersion})
	if err != nil {
		return nil, humanInputError(err)
	}
	return testFromDify(response)
}
func (s *HumanInputService) GetContact(ctx context.Context, req *v1.GetContactRequest) (*v1.GetContactResponse, error) {
	if err := req.Validate(); err != nil {
		return nil, eeerrors.ErrorInvalidArgument
	}
	response, err := s.client.GetContact(ctx, hi.ContactId(req.ContactId))
	if err != nil {
		return nil, humanInputError(err)
	}
	if response == nil || len(response.Bindings) > 1 {
		return nil, invalidHumanInputResponse()
	}
	contact, err := contactFromDify(response.Contact)
	if err != nil {
		return nil, err
	}
	result := &v1.GetContactResponse{Contact: contact, ImBindingDetails: make([]*v1.ContactIMBindingDetail, 0, len(response.Bindings))}
	for _, item := range response.Bindings {
		provider, err := providerFromDify(item.Provider)
		if err != nil || item.Identity == nil || item.ID == "" || item.Identity.ID == "" {
			return nil, invalidHumanInputResponse()
		}
		identity := item.Identity
		result.ImBindingDetails = append(result.ImBindingDetails, &v1.ContactIMBindingDetail{Id: string(item.ID), Provider: provider, Identity: &v1.ContactIMIdentityDetail{Id: string(identity.ID), ProviderUserId: identity.ProviderUserID, DisplayName: identity.DisplayName, Email: identity.Email}})
	}
	return result, nil
}
func (s *HumanInputService) ListIMIdentities(ctx context.Context, req *v1.ListIMIdentitiesRequest) (*v1.ListIMIdentitiesResponse, error) {
	query, err := humanInputPage(req.Page, req.Limit, req.Keyword)
	if err != nil {
		return nil, err
	}
	response, err := s.client.ListIdentities(ctx, query)
	if err != nil {
		return nil, humanInputError(err)
	}
	if !validHumanInputPage(response, query) {
		return nil, invalidHumanInputResponse()
	}
	result := &v1.ListIMIdentitiesResponse{Data: make([]*v1.IMIdentity, 0, len(response.Data)), Page: response.Page, Limit: response.Limit, Total: response.Total}
	for _, item := range response.Data {
		identity, err := identityFromDify(item)
		if err != nil {
			return nil, err
		}
		result.Data = append(result.Data, identity)
	}
	return result, nil
}
func (s *HumanInputService) SetContactIMBinding(ctx context.Context, req *v1.SetContactIMBindingRequest) (*v1.SetContactIMBindingResponse, error) {
	if err := req.Validate(); err != nil {
		return nil, eeerrors.ErrorInvalidArgument
	}
	response, err := s.client.SetBinding(ctx, hi.ContactId(req.ContactId), hi.SetBindingCommand{IdentityID: hi.IdentityId(req.IdentityId)})
	if err != nil {
		return nil, humanInputError(err)
	}
	if response == nil {
		return nil, invalidHumanInputResponse()
	}
	contact, err := contactFromDify(response.Contact)
	if err != nil {
		return nil, err
	}
	return &v1.SetContactIMBindingResponse{Contact: contact}, nil
}
func (s *HumanInputService) DeleteContactIMBinding(ctx context.Context, req *v1.DeleteContactIMBindingRequest) (*emptypb.Empty, error) {
	if err := req.Validate(); err != nil {
		return nil, eeerrors.ErrorInvalidArgument
	}
	response, err := s.client.DeleteBinding(ctx, hi.ContactId(req.ContactId))
	if err != nil {
		return nil, humanInputError(err)
	}
	if response == nil || response.BindingID == "" {
		return nil, invalidHumanInputResponse()
	}
	return &emptypb.Empty{}, nil
}
func (s *HumanInputService) CreateIMSyncRun(ctx context.Context, req *v1.CreateIMSyncRunRequest) (*v1.CreateIMSyncRunResponse, error) {
	actor := hiauth.ActorID(ctx)
	if actor == "" {
		return nil, eeerrors.ErrorUserUnauthenticated
	}
	response, err := s.client.CreateSyncRun(ctx, hi.CreateSyncCommand{StartedBySysUserID: actor})
	if err != nil {
		return nil, humanInputError(err)
	}
	if response == nil {
		return nil, invalidHumanInputResponse()
	}
	run, err := s.syncRunFromDify(ctx, response.Run)
	if err != nil {
		return nil, err
	}
	return &v1.CreateIMSyncRunResponse{Run: run}, nil
}
func (s *HumanInputService) GetLatestIMSyncRun(ctx context.Context, req *v1.GetLatestIMSyncRunRequest) (*v1.GetLatestIMSyncRunResponse, error) {
	response, err := s.client.GetLatestSyncRun(ctx)
	if err != nil {
		return nil, humanInputError(err)
	}
	if response == nil {
		return nil, invalidHumanInputResponse()
	}
	run, err := s.syncRunFromDify(ctx, response.Run)
	if err != nil {
		return nil, err
	}
	return &v1.GetLatestIMSyncRunResponse{Run: run}, nil
}
func (s *HumanInputService) ListLatestIMSyncRunResults(ctx context.Context, req *v1.ListLatestIMSyncRunResultsRequest) (*v1.ListLatestIMSyncRunResultsResponse, error) {
	bucket, err := resultBucket(req.Result)
	if err != nil {
		return nil, err
	}
	query, err := humanInputPage(req.Page, req.Limit, "")
	if err != nil {
		return nil, err
	}
	response, err := s.client.ListLatestSyncResults(ctx, bucket, query)
	if err != nil {
		return nil, humanInputError(err)
	}
	if !validHumanInputPage(response, query) {
		return nil, invalidHumanInputResponse()
	}
	result := &v1.ListLatestIMSyncRunResultsResponse{Data: make([]*v1.IMSyncResult, 0, len(response.Data)), Page: response.Page, Limit: response.Limit, Total: response.Total}
	for _, item := range response.Data {
		record, err := resultFromDify(item, bucket)
		if err != nil {
			return nil, err
		}
		result.Data = append(result.Data, record)
	}
	return result, nil
}
