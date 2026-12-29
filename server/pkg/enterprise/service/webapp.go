package service

import (
	"context"

	kratosErrors "github.com/go-kratos/kratos/v3/errors"
	"github.com/langgenius/dify-enterprise/pkg/access"
	v1 "github.com/langgenius/dify-enterprise/pkg/apis/enterprise/v1"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/biz"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/errors"
	"google.golang.org/protobuf/types/known/emptypb"
)

type WebAppService struct {
	v1.UnimplementedWebAppAuthServer
	wuc *biz.WebAppUsecase
	uuc *biz.UserUsecase
	muc *biz.MemberUsecase
}

func NewWebAppService(muc *biz.MemberUsecase, wuc *biz.WebAppUsecase, uuc *biz.UserUsecase) *WebAppService {
	return &WebAppService{
		wuc: wuc,
		uuc: uuc,
		muc: muc,
	}
}

func (ws *WebAppService) GetWebAppAccessMode(ctx context.Context, req *v1.GetWebAppAccessModeReq) (*v1.GetWebAppAccessModeRes, error) {
	setting, err := ws.wuc.GetWebAppSettingByAppID(ctx, req.AppId)
	if err != nil {
		return nil, err
	}
	return &v1.GetWebAppAccessModeRes{
		AccessMode: setting.AccessMode,
	}, nil
}

func (ws *WebAppService) InnerGetWebAppWhitelistSubjects(ctx context.Context, req *v1.GetWebAppWhitelistSubjectsReq) (*v1.GetWebAppWhitelistSubjectsRes, error) {
	groups, accounts, err := ws.wuc.GetWebAppWhitelistSubjects(ctx, req.AppId)
	if err != nil {
		return nil, err
	}
	groupList := make([]*v1.Subject_GroupData, 0, len(groups))
	for _, group := range groups {
		groupList = append(groupList, &v1.Subject_GroupData{
			Id:        group.ID,
			Name:      group.Name,
			GroupSize: int32(group.GroupSize),
		})
	}

	memberList := make([]*v1.GetWebAppWhitelistSubjectsRes_Member, 0, len(accounts))
	for _, account := range accounts {
		memberList = append(memberList, &v1.GetWebAppWhitelistSubjectsRes_Member{
			Id:     account.ID,
			Name:   account.Name,
			Email:  account.Email,
			Avatar: account.Avatar,
		})
	}

	return &v1.GetWebAppWhitelistSubjectsRes{
		Groups:  groupList,
		Members: memberList,
	}, nil

}

func (ws *WebAppService) SearchForWhilteListCandidates(ctx context.Context, req *v1.SearchForWhilteListCandidatesReq) (*v1.SearchForWhilteListCandidatesRes, error) {
	res, err := ws.wuc.SearchForWhiteListCandidates(ctx, req.Keyword, int(req.PageNumber), int(req.ResultsPerPage), req.GroupId)
	if err != nil {
		return nil, err
	}

	subjectList := make([]*v1.Subject, len(res.Subjects))
	for i, subject := range res.Subjects {
		subjectList[i] = bizSubjectToProto(ctx, subject)
	}

	return &v1.SearchForWhilteListCandidatesRes{
		Subjects: subjectList,
		CurrPage: int32(res.CurrPage),
		HasMore:  res.HasMore,
	}, nil
}

/** Dashboard */
func (ws *WebAppService) GetWebAppAuthInfo(ctx context.Context, _ *emptypb.Empty) (*v1.GetWebAppAuthInfoRes, error) {
	settings, err := ws.wuc.GetSystemWebAppSetting(ctx)
	if err != nil {
		return nil, err
	}

	return &v1.GetWebAppAuthInfoRes{
		AllowSso:                settings.AllowSSO,
		AllowEmailCodeLogin:     settings.AllowEmailCodeLogin,
		AllowEmailPasswordLogin: settings.AllowEmailPasswordLogin,
	}, nil

}

func (ws *WebAppService) UpdateWebAppAuthInfo(ctx context.Context, req *v1.UpdateWebAppAuthInfoReq) (*v1.UpdateWebAppAuthInfoRes, error) {
	settingsReq := &biz.UpdateSystemWebAppAuthSettingReq{
		AllowSSO:                req.AllowSso,
		AllowEmailCodeLogin:     req.AllowEmailCodeLogin,
		AllowEmailPasswordLogin: req.AllowEmailPasswordLogin,
	}

	currUser, err := ws.uuc.CurrentUser(ctx)
	if err != nil {
		return nil, err
	}

	err = ws.wuc.SetSystemWebAppSetting(ctx, settingsReq, currUser.ID)
	if err != nil {
		return nil, err
	}

	return &v1.UpdateWebAppAuthInfoRes{
		Message: "success",
	}, nil
}

func (ws *WebAppService) GetGroupSubjects(ctx context.Context, req *v1.GetGroupSubjectsReq) (*v1.GetGroupSubjectsRes, error) {
	res, err := ws.wuc.GetGroupSubjects(ctx, req.GroupId)
	if err != nil {
		return nil, err
	}

	subjectList := make([]*v1.Subject, 0, len(res))
	for _, subject := range res {
		subjectList = append(subjectList, bizSubjectToProto(ctx, subject))
	}

	return &v1.GetGroupSubjectsRes{
		Subjects: subjectList,
	}, nil
}

func (ws *WebAppService) UpdateGroupSubjects(ctx context.Context, req *v1.UpdateGroupSubjectsReq) (*v1.UpdateGroupSubjectsRes, error) {
	subjectList, err := subjectsFromProto(req.Subjects)
	if err != nil {
		return nil, err
	}

	err = ws.wuc.UpdateGroupSubjects(ctx, req.GroupId, subjectList)
	if err != nil {
		return nil, err
	}
	return &v1.UpdateGroupSubjectsRes{
		Message: "success",
	}, nil
}

func (ws *WebAppService) GetJoinedGroups(ctx context.Context, req *v1.GetJoinedGroupsReq) (*v1.GetJoinedGroupsRes, error) {
	groups, err := ws.wuc.GetMemberJoinedGroups(ctx, req.AccountId)
	if err != nil {
		return nil, err
	}
	groupList := make([]*v1.Subject_GroupData, 0, len(groups))
	for _, group := range groups {
		groupList = append(groupList, &v1.Subject_GroupData{
			Id:        group.ID,
			Name:      group.Name,
			GroupSize: int32(group.GroupSize),
		})
	}
	return &v1.GetJoinedGroupsRes{
		Groups: groupList,
	}, nil
}

func (ws *WebAppService) UpdateJoinedGroups(ctx context.Context, req *v1.UpdateJoinedGroupsReq) (*v1.UpdateJoinedGroupsRes, error) {
	err := ws.wuc.UpdateJoinedGroups(ctx, req.AccountId, req.GroupIds)
	if err != nil {
		return nil, err
	}

	return &v1.UpdateJoinedGroupsRes{
		Message: "success",
	}, nil
}

func (ws *WebAppService) UpdateMembersInGroups(ctx context.Context, req *v1.UpdateMembersInGroupsReq) (*v1.UpdateMembersInGroupsRes, error) {
	err := ws.wuc.UpdateMembersInGroups(ctx, req.GroupId, req.AccountIds)
	if err != nil {
		return nil, err
	}

	return &v1.UpdateMembersInGroupsRes{
		Message: "success",
	}, nil
}

func (ws *WebAppService) IsUserAllowedToAccessWebApp(ctx context.Context, req *v1.IsUserAllowedToAccessWebAppReq) (*v1.IsUserAllowedToAccessWebAppRes, error) {
	difyUser, err := ws.muc.CurrentDifyUser(ctx)
	if err != nil {
		return nil, err
	}

	allowed, err := ws.wuc.IsUserAllowedToAccessWebAppByAppID(ctx, req.AppId, difyUser.ID)
	if err != nil {
		return nil, err
	}
	return &v1.IsUserAllowedToAccessWebAppRes{
		Result: allowed,
	}, nil
}

// CRUD for groups
func (ws *WebAppService) GetRootGroups(ctx context.Context, req *emptypb.Empty) (*v1.GetGroupsRes, error) {
	groups, err := ws.wuc.GetRootGroups(ctx)
	if err != nil {
		return nil, err
	}
	groupList := make([]*v1.Subject_GroupData, 0, len(groups))
	for _, group := range groups {
		groupList = append(groupList, &v1.Subject_GroupData{
			Id:        group.ID,
			Name:      group.Name,
			GroupSize: int32(group.GroupSize),
		})
	}

	return &v1.GetGroupsRes{
		Groups: groupList,
	}, nil
}

func (ws *WebAppService) CreateNewGroups(ctx context.Context, req *v1.CreateNewGroupsReq) (*v1.CreateNewGroupsRes, error) {
	infos := make([]*biz.CreateGroupInfo, 0, len(req.Groups))
	for _, group := range req.Groups {
		infos = append(infos, &biz.CreateGroupInfo{
			Name: group.Name,
		})
	}

	groups, err := ws.wuc.AddNewRootGroups(ctx, infos)
	if err != nil {
		return nil, err
	}
	groupList := make([]*v1.Subject_GroupData, 0, len(groups))
	for _, group := range groups {
		groupList = append(groupList, &v1.Subject_GroupData{
			Id:        group.ID,
			Name:      group.Name,
			GroupSize: int32(group.GroupSize),
		})
	}

	return &v1.CreateNewGroupsRes{
		Groups: groupList,
	}, nil
}

func (ws *WebAppService) UpdateGroups(ctx context.Context, req *v1.UpdateGroupsReq) (*v1.UpdateGroupsRes, error) {
	infos := make([]*biz.UpdateGroupReq, 0, len(req.Groups))
	for _, group := range req.Groups {
		infos = append(infos, &biz.UpdateGroupReq{
			ID:   group.Id,
			Name: group.Name,
		})
	}

	groups, err := ws.wuc.UpdateGroups(ctx, infos)
	if err != nil {
		return nil, err
	}
	groupList := make([]*v1.Subject_GroupData, 0, len(req.Groups))
	for _, group := range groups {
		groupList = append(groupList, &v1.Subject_GroupData{
			Id:        group.ID,
			Name:      group.Name,
			GroupSize: int32(group.GroupSize),
		})
	}

	return &v1.UpdateGroupsRes{
		Groups: groupList,
	}, nil
}

func (ws *WebAppService) DeleteGroups(ctx context.Context, req *v1.DeleteGroupsReq) (*v1.DeleteGroupsRes, error) {
	err := ws.wuc.DeleteGroups(ctx, req.GroupIds)
	if err != nil {
		return nil, err
	}

	return &v1.DeleteGroupsRes{
		Message: "success",
	}, nil
}

/** Inner API */
func (ws *WebAppService) InnerGetWebAppAccessModeByID(ctx context.Context, req *v1.InnerGetWebAppAccessModeByIDReq) (*v1.InnerGetWebAppAccessModeByIDRes, error) {
	setting, err := ws.wuc.GetWebAppSettingByAppID(ctx, req.AppId)
	if err != nil {
		return nil, err
	}
	return &v1.InnerGetWebAppAccessModeByIDRes{
		AccessMode: setting.AccessMode,
	}, nil
}

func (ws *WebAppService) InnerBatchGetWebAppAccessModesByID(ctx context.Context, req *v1.InnerBatchGetWebAppAccessModesByIDReq) (*v1.InnerBatchGetWebAppAccessModesByIDRes, error) {
	ret := map[string]string{}

	settings, err := ws.wuc.BatchGetWebAppSettingByAppIDs(ctx, req.AppIds)
	if err != nil {
		return nil, err
	}
	for _, appID := range req.AppIds {
		ret[appID] = settings[appID].AccessMode
	}
	return &v1.InnerBatchGetWebAppAccessModesByIDRes{
		AccessModes: ret,
	}, nil
}

func (ws *WebAppService) InnerGetWebAppAccessModeByCode(ctx context.Context, req *v1.InnerGetWebAppAccessModeByCodeReq) (*v1.InnerGetWebAppAccessModeByCodeRes, error) {
	setting, err := ws.wuc.GetWebAppSettingByAppCode(ctx, req.AppCode)
	if err != nil {
		return nil, err
	}
	return &v1.InnerGetWebAppAccessModeByCodeRes{
		AccessMode: setting.AccessMode,
	}, nil
}

func (ws *WebAppService) InnerIsUserAllowedToAccessWebApp(ctx context.Context, req *v1.InnerIsUserAllowedToAccessWebAppReq) (*v1.InnerIsUserAllowedToAccessWebAppRes, error) {
	allowed, err := ws.wuc.IsUserAllowedToAccessWebAppByAppID(ctx, req.AppId, req.UserId)
	if err != nil {
		return nil, err
	}
	return &v1.InnerIsUserAllowedToAccessWebAppRes{
		Result: allowed,
	}, nil
}

func (ws *WebAppService) InnerBatchIsUserAllowedToAccessWebApp(ctx context.Context, req *v1.InnerBatchIsUserAllowedToAccessWebAppReq) (*v1.InnerBatchIsUserAllowedToAccessWebAppRes, error) {
	ret := make(map[string]bool, len(req.AppIds))
	for _, appId := range req.AppIds {
		allowed, err := ws.wuc.IsUserAllowedToAccessWebAppByAppID(ctx, appId, req.UserId)
		if err != nil {
			return nil, err
		}
		ret[appId] = allowed
	}
	return &v1.InnerBatchIsUserAllowedToAccessWebAppRes{
		Permissions: ret,
	}, nil
}

// InnerUpdateAccessMode saves who opens an app. Dify decides whether the caller may.
func (ws *WebAppService) InnerUpdateAccessMode(ctx context.Context, req *v1.UpdateAccessModeReq) (*v1.UpdateAccessModeRes, error) {
	mode := access.Mode(req.AccessMode)
	if !mode.Valid() {
		return nil, errors.ErrorInvalidAccessMode
	}
	subjects, err := subjectsFromProto(req.Subjects)
	if err != nil {
		return nil, err
	}
	if err := ws.wuc.UpdateAccess(ctx, req.AppId, mode, subjects); err != nil {
		return nil, err
	}
	return &v1.UpdateAccessModeRes{
		Message: "success",
	}, nil
}

func (ws *WebAppService) InnerCleanApp(ctx context.Context, req *v1.InnerCleanAppReq) (*v1.InnerCleanAppRes, error) {
	go ws.wuc.CleanUpWebApp(req.AppId)

	return &v1.InnerCleanAppRes{
		Message: "success",
	}, nil
}

func (ws *WebAppService) InnerListExternallyAccessibleApps(
	ctx context.Context,
	req *v1.InnerListExternallyAccessibleAppsReq,
) (*v1.InnerListExternallyAccessibleAppsRes, error) {
	page, err := ws.wuc.ListExternallyAccessibleApps(
		ctx,
		int(req.GetPage()),
		int(req.GetLimit()),
		req.GetMode(),
		req.GetName(),
	)
	if err != nil {
		return nil, kratosErrors.InternalServer("LIST_EXT_APPS_FAILED", "failed to list externally accessible apps").WithCause(err)
	}

	data := make([]*v1.ExternallyAccessibleApp, len(page.Apps))
	for i, a := range page.Apps {
		data[i] = &v1.ExternallyAccessibleApp{
			AppId:     a.AppID,
			TenantId:  a.TenantID,
			Mode:      a.Mode,
			Name:      a.Name,
			UpdatedAt: a.UpdatedAt.Unix(),
		}
	}
	return &v1.InnerListExternallyAccessibleAppsRes{
		Data:    data,
		Total:   int32(page.Total),
		HasMore: page.HasMore,
	}, nil
}
