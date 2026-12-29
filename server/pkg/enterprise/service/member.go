package service

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	kratosErrors "github.com/go-kratos/kratos/v3/errors"
	"github.com/go-kratos/kratos/v3/transport"
	"github.com/langgenius/dify-enterprise/pkg/account"
	v1 "github.com/langgenius/dify-enterprise/pkg/apis/enterprise/v1"
	commonpb "github.com/langgenius/dify-enterprise/pkg/apis/pagination"
	"github.com/langgenius/dify-enterprise/pkg/difyclient"
	"github.com/langgenius/dify-enterprise/pkg/difyclient/humaninput"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/biz"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/errors"
	"github.com/langgenius/dify-enterprise/pkg/pagination"
	"github.com/langgenius/dify-enterprise/pkg/rbacclient"
	"github.com/langgenius/dify-enterprise/pkg/util/textguard"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type MemberService struct {
	v1.UnimplementedEnterpriseMemberServer
	uc         *biz.MemberUsecase
	wuc        *biz.WebAppUsecase
	defaultUc  *biz.DefaultWorkspaceUsecase
	rbac       rbacclient.MemberRoleClient
	humanInput humaninput.ControlPlane
}

func NewMemberService(uc *biz.MemberUsecase, wuc *biz.WebAppUsecase, defaultUc *biz.DefaultWorkspaceUsecase, rbac rbacclient.MemberRoleClient, difyClient difyclient.DifyInterface) *MemberService {
	var hi humaninput.ControlPlane
	if difyClient != nil {
		hi = difyClient.APIV1().HumanInput()
	}
	return &MemberService{
		uc:         uc,
		wuc:        wuc,
		defaultUc:  defaultUc,
		rbac:       rbac,
		humanInput: hi,
	}
}

func convertBizAccountListToV1(al account.AccountList, groupsJoined map[string][]*biz.GroupData) []*v1.AccountDetail {
	res := []*v1.AccountDetail{}

	for _, v := range al.Items {
		groups, ok := groupsJoined[v.ID]
		if !ok {
			groups = []*biz.GroupData{}
		}
		accountV1 := convertBizAccountToV1(v)
		accountV1.Groups = make([]*v1.AccountDetail_Group, 0, len(groups))
		for _, g := range groups {
			accountV1.Groups = append(accountV1.Groups, &v1.AccountDetail_Group{
				Id:   g.ID,
				Name: g.Name,
			})
		}
		res = append(res, accountV1)
	}
	return res
}

func convertBizAccountToV1(v *account.Account) *v1.AccountDetail {
	return &v1.AccountDetail{
		Account: &v1.Account{
			Id:    v.ID,
			Email: v.Email,
			Name:  v.Name,
		},
		Status:           v.Status,
		CreatedAt:        timestamppb.New(v.CreatedAt),
		LastActiveAt:     timestamppb.New(v.LastActiveAt),
		OwnsAnyWorkspace: v.OwnsAnyWorkspace,
		Workspaces: func() []*v1.AccountInWorkspace {
			res := []*v1.AccountInWorkspace{}
			for _, w := range v.Workspaces {
				res = append(res, &v1.AccountInWorkspace{
					WorkspaceId:   w.TenantID,
					WorkspaceName: w.TenantName,
				})
			}
			return res
		}(),
	}
}

func (m *MemberService) ListMembers(ctx context.Context, req *v1.ListMembersReq) (*v1.ListMembersReply, error) {
	al, pagination, err := m.uc.List(ctx, account.NewListOption(
		pagination.PageOption{
			PageNumber:    req.PageNumber,
			ResultPerPage: req.ResultsPerPage,
			Reverse:       req.Reverse,
		},
		&account.Selector{
			Email:       req.Email,
			Status:      req.Status,
			WorkspaceID: req.WorkspaceId,
			GroupName:   req.GroupName,
		},
	))
	if err != nil {
		return nil, err
	}

	accountIDs := make([]string, 0, len(al.Items))
	for _, a := range al.Items {
		accountIDs = append(accountIDs, a.ID)
	}
	groupsJoined, err := m.wuc.BatchGetMemberJoinedGroups(ctx, accountIDs)
	if err != nil {
		return nil, err
	}

	contacts, err := m.loadMemberIMContacts(ctx, al.Items)
	if err != nil {
		return nil, err
	}
	return &v1.ListMembersReply{
		Data:                  convertBizAccountListToV1(al, groupsJoined),
		ImContactsByAccountId: contacts,
		Pagination: &commonpb.Pagination{
			TotalCount:  pagination.TotalCount,
			PerPage:     pagination.PerPage,
			CurrentPage: pagination.CurrentPage,
			TotalPages:  pagination.TotalPages,
		},
	}, nil
}

func (m *MemberService) ListMemberOptions(ctx context.Context, req *v1.ListMemberOptionsReq) (*v1.ListMemberOptionsReply, error) {
	al, page, err := m.uc.ListOptions(ctx, account.NewListOption(
		pagination.PageOption{
			PageNumber:    req.PageNumber,
			ResultPerPage: req.ResultsPerPage,
			Reverse:       false,
		},
		&account.Selector{
			Email:       req.Email,
			Status:      req.Status,
			WorkspaceID: req.WorkspaceId,
		},
	))
	if err != nil {
		return nil, err
	}

	data := make([]*v1.Account, 0, len(al.Items))
	for _, item := range al.Items {
		if item == nil {
			continue
		}
		data = append(data, &v1.Account{
			Id:    item.ID,
			Email: item.Email,
			Name:  item.Name,
		})
	}
	return &v1.ListMemberOptionsReply{
		Data: data,
		Pagination: &commonpb.Pagination{
			TotalCount:  page.TotalCount,
			PerPage:     page.PerPage,
			CurrentPage: page.CurrentPage,
			TotalPages:  page.TotalPages,
		},
	}, nil
}

func (m *MemberService) ListMemberWorkspaces(ctx context.Context, req *v1.ListMemberWorkspacesReq) (*v1.ListMemberWorkspacesReply, error) {
	acc, err := m.uc.FindByID(ctx, req.Id)
	if err != nil {
		if errors.ErrorMemberNotFound.Is(err) {
			return nil, errors.ErrorMemberNotFound
		}
		m.uc.Logger().ErrorContext(ctx, "failed to verify member existence before listing workspaces",
			"account_id", req.Id,
			"error", err,
		)
		return nil, errors.ErrorInternal
	}
	accountID := acc.ID
	if accountID == "" {
		accountID = req.Id
	}

	workspaces, err := m.uc.ListWorkspaces(ctx, accountID)
	if err != nil {
		m.uc.Logger().ErrorContext(ctx, "failed to load member workspaces",
			"account_id", accountID,
			"error", err,
		)
		return nil, errors.ErrorInternal
	}

	rbacEnabled := biz.IsRBACEnabled()
	if !rbacEnabled {
		items := make([]*v1.MemberWorkspace, 0, len(workspaces))
		for _, ws := range workspaces {
			if ws == nil {
				continue
			}
			items = append(items, &v1.MemberWorkspace{
				WorkspaceId:   ws.TenantID,
				WorkspaceName: ws.TenantName,
				Role:          ws.Role,
			})
		}
		return &v1.ListMemberWorkspacesReply{
			AccountId:   accountID,
			RbacEnabled: false,
			Workspaces:  items,
		}, nil
	}

	if len(workspaces) == 0 {
		return &v1.ListMemberWorkspacesReply{
			AccountId:   accountID,
			RbacEnabled: true,
			Workspaces:  []*v1.MemberWorkspace{},
		}, nil
	}

	if rbacclient.IsNil(m.rbac) {
		m.uc.Logger().ErrorContext(ctx, "rbac client is not configured while listing member workspaces",
			"account_id", accountID,
			"workspace_count", len(workspaces),
		)
		return nil, unavailableRBAC()
	}

	actorAccountID, err := m.uc.GetCurrentUserId(ctx)
	if err != nil {
		return nil, err
	}

	tenantIDs := make([]string, 0, len(workspaces))
	for _, ws := range workspaces {
		if ws == nil || ws.TenantID == "" {
			continue
		}
		tenantIDs = append(tenantIDs, ws.TenantID)
	}
	if len(tenantIDs) == 0 {
		return &v1.ListMemberWorkspacesReply{
			AccountId:   accountID,
			RbacEnabled: true,
			Workspaces:  []*v1.MemberWorkspace{},
		}, nil
	}

	language := resolveRBACLanguage(ctx, req.Language)
	rolesByTenant, err := m.rbac.ListAccountRolesByTenants(ctx, actorAccountID, accountID, tenantIDs, language)
	if err != nil {
		m.uc.Logger().ErrorContext(ctx, "failed to list member RBAC roles across workspaces",
			"account_id", accountID,
			"workspace_count", len(tenantIDs),
			"error", err,
		)
		return nil, unavailableRBAC()
	}

	items := make([]*v1.MemberWorkspace, 0, len(workspaces))
	for _, ws := range workspaces {
		if ws == nil {
			continue
		}
		roles := rolesByTenant[strings.ToLower(ws.TenantID)]
		if roles == nil {
			roles = rolesByTenant[ws.TenantID]
		}
		projected := make([]*v1.MemberWorkspaceRole, 0, len(roles))
		for _, role := range roles {
			if role == nil {
				continue
			}
			projected = append(projected, &v1.MemberWorkspaceRole{
				Id:   role.Id,
				Name: role.Name,
			})
		}
		items = append(items, &v1.MemberWorkspace{
			WorkspaceId:   ws.TenantID,
			WorkspaceName: ws.TenantName,
			Role:          "",
			RbacRoles:     projected,
		})
	}
	return &v1.ListMemberWorkspacesReply{
		AccountId:   accountID,
		RbacEnabled: true,
		Workspaces:  items,
	}, nil
}

func unavailableRBAC() error {
	return kratosErrors.New(http.StatusBadGateway, v1.ErrorReason_INTERNAL.String(), "RBAC service is unavailable")
}

func resolveRBACLanguage(ctx context.Context, explicit string) string {
	if lang := normalizeRBACLanguage(explicit); lang != "" {
		return lang
	}
	tr, ok := transport.FromServerContext(ctx)
	if !ok || tr.RequestHeader() == nil {
		return ""
	}
	header := tr.RequestHeader()
	cookieHeaders := header.Values("Cookie")
	if len(cookieHeaders) == 0 {
		if raw := header.Get("Cookie"); raw != "" {
			cookieHeaders = []string{raw}
		}
	}
	for _, rawCookie := range cookieHeaders {
		cookies, err := http.ParseCookie(rawCookie)
		if err != nil {
			continue
		}
		for _, c := range cookies {
			if c.Name == "locale" {
				if lang := normalizeRBACLanguage(c.Value); lang != "" {
					return lang
				}
			}
		}
	}
	return parseAcceptLanguage(header.Get("Accept-Language"))
}

func parseAcceptLanguage(header string) string {
	bestLang := ""
	bestQ := -1.0
	for _, part := range strings.Split(header, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		segments := strings.Split(part, ";")
		lang := normalizeRBACLanguage(segments[0])
		if lang == "" {
			continue
		}
		q := 1.0
		validQ := true
		for _, param := range segments[1:] {
			param = strings.TrimSpace(param)
			if strings.HasPrefix(strings.ToLower(param), "q=") {
				parsed, err := strconv.ParseFloat(strings.TrimSpace(param[2:]), 64)
				if err != nil || parsed < 0 || parsed > 1 {
					validQ = false
					break
				}
				q = parsed
			}
		}
		if !validQ || q == 0 {
			continue
		}
		if q > bestQ {
			bestQ = q
			bestLang = lang
		}
	}
	return bestLang
}

func normalizeRBACLanguage(raw string) string {
	trimmed := strings.ToLower(strings.TrimSpace(raw))
	if trimmed == "" {
		return ""
	}
	normalized := strings.ReplaceAll(trimmed, "_", "-")
	primary, _, _ := strings.Cut(normalized, "-")
	switch primary {
	case "en", "ja", "zh":
		return primary
	default:
		return ""
	}
}

func (m *MemberService) loadMemberIMContacts(ctx context.Context, members []*account.Account) (map[string]*v1.MemberIMContact, error) {
	if len(members) == 0 {
		return nil, nil
	}

	accountIDs := make([]string, 0, len(members))
	for _, member := range members {
		accountIDs = append(accountIDs, member.ID)
	}
	response, err := m.humanInput.BatchGetMemberIMContacts(ctx, accountIDs)
	if err != nil {
		return nil, humanInputError(err)
	}
	if response == nil || len(response.ContactsByAccountID) != len(accountIDs) {
		return nil, invalidHumanInputResponse()
	}

	contacts := make(map[string]*v1.MemberIMContact, len(accountIDs))
	for _, id := range accountIDs {
		contact := response.ContactsByAccountID[id]
		// A missing Contact or binding list cannot establish that the member is unbound.
		if contact.ContactID == "" || contact.Bindings == nil {
			return nil, invalidHumanInputResponse()
		}
		bindings, err := contactBindingsFromDify(contact.Bindings)
		if err != nil {
			return nil, err
		}
		contacts[id] = &v1.MemberIMContact{ContactId: string(contact.ContactID), ImBindings: bindings}
	}
	return contacts, nil
}

func (m *MemberService) GetMember(ctx context.Context, req *v1.GetMemberReq) (*v1.GetMemberReply, error) {
	ac, err := m.uc.Get(ctx, req.Id)
	if err != nil {
		return nil, err
	}
	return &v1.GetMemberReply{
		Account: convertBizAccountToV1(ac),
	}, nil
}

func (m *MemberService) CreateMember(ctx context.Context, req *v1.CreateMemberReq) (*v1.CreateMemberReply, error) {
	name, email, err := validateMemberIdentity(req.Name, req.Email)
	if err != nil {
		return nil, err
	}
	acc, err := m.uc.Create(ctx, biz.AccountMeta{
		Email:  email,
		Name:   name,
		Status: req.Status,
	})
	if err != nil {
		return nil, err
	}

	// Best-effort: auto-join the default workspace if the member has no workspace
	m.defaultUc.TryJoinDefaultWorkspace(ctx, acc.ID)

	return &v1.CreateMemberReply{
		Id:       acc.ID,
		Password: acc.Password,
	}, nil
}

func (m *MemberService) GetMemberRBACRoles(ctx context.Context, req *v1.GetMemberRBACRolesReq) (*v1.GetMemberRBACRolesReply, error) {
	currentUser, currentWorkspace, err := m.uc.CurrentUserAndWorkspace(ctx)
	if err != nil {
		return nil, err
	}
	roles, err := m.rbac.ListMemberRoles(ctx, currentWorkspace.ID, currentUser.ID, req.Id)
	if err != nil {
		return nil, err
	}
	return &v1.GetMemberRBACRolesReply{
		AccountId: req.Id,
		Roles:     convertRBACRolesToV1(roles),
	}, nil
}

func (m *MemberService) UpdateMemberRBACRoles(ctx context.Context, req *v1.UpdateMemberRBACRolesReq) (*v1.UpdateMemberRBACRolesReply, error) {
	currentUser, currentWorkspace, err := m.uc.CurrentUserAndWorkspace(ctx)
	if err != nil {
		return nil, err
	}
	roles, err := m.rbac.ReplaceMemberRoles(ctx, currentWorkspace.ID, currentUser.ID, req.Id, req.RoleIds)
	if err != nil {
		return nil, err
	}
	return &v1.UpdateMemberRBACRolesReply{
		AccountId: req.Id,
		Roles:     convertRBACRolesToV1(roles),
	}, nil
}

func convertRBACRolesToV1(roles []*rbacclient.Role) []*v1.RBACRole {
	res := make([]*v1.RBACRole, 0, len(roles))
	for _, role := range roles {
		if role == nil {
			continue
		}
		res = append(res, &v1.RBACRole{
			Id:          role.Id,
			Name:        role.Name,
			Description: role.Description,
			Permissions: role.Permissions,
		})
	}
	return res
}

func (m *MemberService) UpdateMember(ctx context.Context, req *v1.UpdateMemberReq) (*v1.UpdateMemberReply, error) {
	name, email, err := validateMemberIdentity(req.Name, req.Email)
	if err != nil {
		return nil, err
	}
	err = m.uc.Update(ctx, &account.Account{
		ID:     req.Id,
		Email:  email,
		Name:   name,
		Status: req.Status,
	})
	return &v1.UpdateMemberReply{
		Account: &v1.Account{
			Id:    req.Id,
			Email: email,
			Name:  name,
		},
	}, err
}

// validateMemberIdentity normalizes and validates a member's name and email,
// rejecting Unicode homoglyph impersonation and invisible-character injection.
func validateMemberIdentity(name, email string) (string, string, error) {
	normalizedName, err := textguard.NormalizeName(name)
	if err != nil {
		return "", "", errors.NewInvalidRequestParameter("name: %v", err)
	}
	normalizedEmail, err := textguard.NormalizeEmail(email)
	if err != nil {
		return "", "", errors.NewInvalidRequestParameter("email: %v", err)
	}
	return normalizedName, normalizedEmail, nil
}

func (m *MemberService) DeleteMember(ctx context.Context, req *v1.DeleteMemberReq) (*v1.DeleteMemberReply, error) {
	if !m.uc.IsMemberDeletable(ctx, req.Id) {
		return nil, errors.ErrorMemberIsOwner
	}
	acc, err := m.uc.Delete(ctx, req.Id)
	if err != nil {
		return nil, err
	}

	// Delete webapp related data
	if err := m.wuc.CleanUpOnMemberDeletion(ctx, req.Id); err != nil {
		return nil, err
	}

	return &v1.DeleteMemberReply{
		Account: &v1.Account{
			Id:    acc.ID,
			Email: acc.Email,
			Name:  acc.Name,
		},
	}, nil
}

func (m *MemberService) ResetMemberPassword(ctx context.Context, req *v1.ResetMemberPasswordReq) (*v1.ResetMemberPasswordReply, error) {
	acc, err := m.uc.ResetPassword(ctx, req.Id)
	if err != nil {
		return nil, err
	}
	return &v1.ResetMemberPasswordReply{
		Id:       acc.ID,
		Password: acc.Password,
	}, nil
}
