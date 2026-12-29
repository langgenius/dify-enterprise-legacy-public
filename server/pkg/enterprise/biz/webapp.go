package biz

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/langgenius/dify-enterprise/pkg/access"
	"github.com/langgenius/dify-enterprise/pkg/account"
	"github.com/langgenius/dify-enterprise/pkg/app"
	"github.com/langgenius/dify-enterprise/pkg/data"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/errors"
	"github.com/langgenius/dify-enterprise/pkg/sysconf"
	"github.com/langgenius/dify-enterprise/pkg/util/redisutil"
	"github.com/langgenius/dify-enterprise/pkg/util/slice"
)

type UpdateSystemWebAppAuthSettingReq struct {
	AllowSSO                *bool
	AllowEmailCodeLogin     *bool
	AllowEmailPasswordLogin *bool
}

type SystemWebAppAuthSetting struct {
	AllowSSO                bool
	AllowEmailCodeLogin     bool
	AllowEmailPasswordLogin bool
}

type GroupData struct {
	ID        string
	Name      string
	GroupSize int
}

type Subject struct {
	SubjectID   string
	SubjectType string
	AccountData *account.AccountData
	GroupData   *GroupData
}

type WebAppSetting struct {
	ID         string
	AppID      string
	AppCode    string
	AccessMode string
}

type WebAppSettingSelector struct {
	ID      *string
	IDIn    []string
	IDNotIn []string

	AppID      *string
	AppIDIn    []string
	AppIDNotIn []string

	AppCode      *string
	AppCodeIn    []string
	AppCodeNotIn []string

	AccessMode      *string
	AccessModeIn    []string
	AccessModeNotIn []string
}

// WebAppAccess is who may open an app. Subjects replace the allowed list of a private app;
// other modes keep the saved list.
type WebAppAccess struct {
	AppID    string
	AppCode  string
	Mode     access.Mode
	Subjects []*Subject
}

type WebAppSettingRepo interface {
	Get(ctx context.Context, selector *WebAppSettingSelector) (*WebAppSetting, error)
	List(ctx context.Context, selector *WebAppSettingSelector, offset int, limit int) ([]*WebAppSetting, error)
	Count(ctx context.Context, selector *WebAppSettingSelector) (int, error)
	Exist(ctx context.Context, selector *WebAppSettingSelector) (bool, error)
	Delete(ctx context.Context, selector *WebAppSettingSelector) error
	// SaveAccess saves all of it or nothing.
	SaveAccess(ctx context.Context, change *WebAppAccess) error

	ListAppIDsByAccessModes(ctx context.Context, modes []access.Mode) ([]string, error)
}

type MemberGroupFields struct {
	Name  *string
	Order *int
}

type MemberGroup struct {
	ID    string
	Name  string
	Order int
}

type MemberGroupSelector struct {
	ID           *string
	IDIn         []string
	IDNotEQ      *string
	Name         *string
	NameIn       []string
	NameContains *string
	Order        *int
}

type MemberGroupRepo interface {
	Get(ctx context.Context, selector *MemberGroupSelector) (*MemberGroup, error)
	List(ctx context.Context, selector *MemberGroupSelector, offset int, limit int) ([]*MemberGroup, error)
	Count(ctx context.Context, selector *MemberGroupSelector) (int, error)
	Exists(ctx context.Context, selector *MemberGroupSelector) (bool, error)
	Delete(ctx context.Context, selector *MemberGroupSelector) error
	Create(ctx context.Context, fields *MemberGroupFields) (*MemberGroup, error)
	Update(ctx context.Context, selector *MemberGroupSelector, fields *MemberGroupFields) error

	ConvertMemberGroupToGroupData(ctx context.Context, group *MemberGroup) (*GroupData, error)
	GetMaxOrderIndex(ctx context.Context) (int, error)
}

type MemberGroupClosureFields struct {
	AncestorGroupID   *string
	DescendantGroupID *string
	Depth             *int
}

type MemberGroupClosure struct {
	ID                string
	AncestorGroupID   string
	DescendantGroupID string
	Depth             int
}

type MemberGroupClosureSelector struct {
	ID   *string
	IDIn []string

	AncestorGroupID      *string
	AncestorGroupIDIn    []string
	AncestorGroupIDNotIn []string

	DescendantGroupID      *string
	DescendantGroupIDIn    []string
	DescendantGroupIDNotIn []string

	Depth   *int
	DepthGt *int
	DepthLt *int
}

type MemberGroupClosureRepo interface {
	Get(ctx context.Context, selector *MemberGroupClosureSelector) (*MemberGroupClosure, error)
	List(ctx context.Context, selector *MemberGroupClosureSelector, offset int, limit int) ([]*MemberGroupClosure, error)
	Count(ctx context.Context, selector *MemberGroupClosureSelector) (int, error)
	Exist(ctx context.Context, selector *MemberGroupClosureSelector) (bool, error)
	Delete(ctx context.Context, selector *MemberGroupClosureSelector) error
	Create(ctx context.Context, fields *MemberGroupClosureFields) (*MemberGroupClosure, error)
	Update(ctx context.Context, selector *MemberGroupClosureSelector, fields *MemberGroupClosureFields) error

	FindAllAncestors(ctx context.Context, id string) ([]*MemberGroup, error)
	FindAllDescendants(ctx context.Context, id string) ([]*MemberGroup, error)
	FindParent(ctx context.Context, id string) (*MemberGroup, error)
	FindChildren(ctx context.Context, id string) ([]*MemberGroup, error)
	GetRootGroups(ctx context.Context) ([]*MemberGroup, error)
}

type MemberGroupJoinFields struct {
	AccountID     *string
	MemberGroupID *string
}

type MemberGroupJoin struct {
	ID            string
	AccountID     string
	MemberGroupID string
}

type MemberGroupJoinSelector struct {
	ID   *string
	IDIn []string

	AccountID      *string
	AccountIDIn    []string
	AccountIDNotIn []string

	MemberGroupID      *string
	MemberGroupIDIn    []string
	MemberGroupIDNotIn []string
}

type MemberGroupJoinRepo interface {
	Get(ctx context.Context, selector *MemberGroupJoinSelector) (*MemberGroupJoin, error)
	List(ctx context.Context, selector *MemberGroupJoinSelector, offset int, limit int) ([]*MemberGroupJoin, error)
	Count(ctx context.Context, selector *MemberGroupJoinSelector) (int, error)
	Exist(ctx context.Context, selector *MemberGroupJoinSelector) (bool, error)
	Delete(ctx context.Context, selector *MemberGroupJoinSelector) error
	Create(ctx context.Context, fields *MemberGroupJoinFields) (*MemberGroupJoin, error)
	Update(ctx context.Context, selector *MemberGroupJoinSelector, fields *MemberGroupJoinFields) error

	ConvertJoinToMemberGroup(ctx context.Context, join *MemberGroupJoin) (*MemberGroup, error)
	ConvertJoinToAccountData(ctx context.Context, join *MemberGroupJoin) (*account.AccountData, error)

	FindAllByGroupIDWithCleanup(ctx context.Context, groupID string) ([]*account.AccountData, error)
	FindAccountIDsByGroupID(ctx context.Context, groupID string) ([]string, error)
	FindAllByMemberID(ctx context.Context, memberID string) ([]*MemberGroup, error)
	FindAllByMemberIDs(ctx context.Context, memberIDs []string) (map[string][]*MemberGroup, error)

	BatchCountMembersByGroupIDs(ctx context.Context, groupIDs []string) (map[string]int, error)
	GetRootMembers(ctx context.Context) ([]*account.AccountData, error)
}

type WebAppACL struct {
	ID          string
	AppID       string
	AppCode     string
	SubjectID   string
	SubjectType string
}

type WebAppACLSelector struct {
	ID      *string
	IDIn    []string
	IDNotIn []string

	AppID      *string
	AppIDIn    []string
	AppIDNotIn []string

	AppCode   *string
	AppCodeIn []string

	SubjectID      *string
	SubjectIDIn    []string
	SubjectIDNotIn []string

	SubjectType *string
}

type WebAppACLRepo interface {
	Get(ctx context.Context, selector *WebAppACLSelector) (*WebAppACL, error)
	List(ctx context.Context, selector *WebAppACLSelector, offset int, limit int) ([]*WebAppACL, error)
	Count(ctx context.Context, selector *WebAppACLSelector) (int, error)
	Exist(ctx context.Context, selector *WebAppACLSelector) (bool, error)
	Delete(ctx context.Context, selector *WebAppACLSelector) error

	FindAllGroupsByAppID(ctx context.Context, appID string) ([]*MemberGroup, error)
	FindAllMembersByAppIDWithCleanup(ctx context.Context, appID string) ([]*account.AccountData, error)
}

const (
	WEB_EMAIL_CODE_LOGIN_KEY     = "WEB_EMAIL_CODE_LOGIN"
	WEB_EMAIL_PASSWORD_LOGIN_KEY = "WEB_EMAIL_PASSWORD_LOGIN"
)

type WebAppUsecase struct {
	logger    *slog.Logger
	difyRedis *redisutil.DifyRedis

	webappSettingRepo      WebAppSettingRepo
	memberGroupRepo        MemberGroupRepo
	memberGroupClosureRepo MemberGroupClosureRepo
	memberGroupJoinRepo    MemberGroupJoinRepo
	webAppACLRepo          WebAppACLRepo
	appRepo                app.AppRepo
	memberRepo             account.MemberRepo
	sysConfigRepo          sysconf.SysConfigRepo

	extAppsCache *ExternallyAccessibleAppsCache
	appUsecase   app.DifyAppCommonUsecase
}

func NewWebAppUsecase(logger *slog.Logger, difyRedis *redisutil.DifyRedis, sysConfigRepo sysconf.SysConfigRepo, memberRepo account.MemberRepo, appRepo app.AppRepo, webappSettingRepo WebAppSettingRepo, memberGroupRepo MemberGroupRepo, memberGroupClosureRepo MemberGroupClosureRepo, memberGroupJoinRepo MemberGroupJoinRepo, webAppACLRepo WebAppACLRepo, appUsecase app.DifyAppCommonUsecase) *WebAppUsecase {
	var extAppsCache *ExternallyAccessibleAppsCache
	if difyRedis != nil {
		extAppsCache = NewExternallyAccessibleAppsCache(difyRedis.Client())
	}

	return &WebAppUsecase{
		logger:    logger,
		difyRedis: difyRedis,

		webappSettingRepo:      webappSettingRepo,
		memberGroupRepo:        memberGroupRepo,
		memberGroupClosureRepo: memberGroupClosureRepo,
		memberGroupJoinRepo:    memberGroupJoinRepo,
		webAppACLRepo:          webAppACLRepo,
		appRepo:                appRepo,
		memberRepo:             memberRepo,
		sysConfigRepo:          sysConfigRepo,

		extAppsCache: extAppsCache,
		appUsecase:   appUsecase,
	}
}

// NewWebAppUsecaseForTest constructs a WebAppUsecase for tests that need to
// inject a pre-populated ExternallyAccessibleAppsCache from outside the biz
// package (e.g. service-layer tests). For tests within pkg/enterprise/biz,
// prefer the helpers in webapp_testhelper_test.go instead.
func NewWebAppUsecaseForTest(
	logger *slog.Logger,
	cache *ExternallyAccessibleAppsCache,
	appUsecase app.DifyAppCommonUsecase,
	webappSettingRepo WebAppSettingRepo,
) *WebAppUsecase {
	return &WebAppUsecase{
		logger:            logger,
		extAppsCache:      cache,
		appUsecase:        appUsecase,
		webappSettingRepo: webappSettingRepo,
	}
}

// InvalidateExternallyAccessibleAppsCache best-effort drops the cached list
// of externally-accessible apps. Callers should use this after any write that
// may change the public/sso_verified app set. A nil cache is a no-op (cache
// not configured for this deployment). Errors are returned so callers can log
// them, but TTL acts as a safety net regardless.
func (w *WebAppUsecase) InvalidateExternallyAccessibleAppsCache(ctx context.Context) error {
	if w.extAppsCache == nil {
		return nil
	}
	return w.extAppsCache.Del(ctx)
}

// unsetWebAppSetting is what an app without a saved setting reads as: assume public.
func unsetWebAppSetting() *WebAppSetting {
	return &WebAppSetting{AccessMode: access.ModePublic.String()}
}

func (w *WebAppUsecase) GetWebAppSettingByAppCode(ctx context.Context, appCode string) (*WebAppSetting, error) {
	setting, err := w.webappSettingRepo.Get(ctx, &WebAppSettingSelector{AppCode: new(appCode)})
	if err != nil {
		if data.IsNotFound(err) {
			return unsetWebAppSetting(), nil
		}
		return nil, err
	}
	return setting, nil
}

func (w *WebAppUsecase) GetWebAppSettingByAppID(ctx context.Context, appID string) (*WebAppSetting, error) {
	setting, err := w.webappSettingRepo.Get(ctx, &WebAppSettingSelector{AppID: new(appID)})
	if err != nil {
		if data.IsNotFound(err) {
			return unsetWebAppSetting(), nil
		}
		return nil, err
	}
	return setting, nil
}

// BatchGetWebAppSettingByAppIDs returns a setting for every requested app.
func (w *WebAppUsecase) BatchGetWebAppSettingByAppIDs(ctx context.Context, appIDs []string) (map[string]*WebAppSetting, error) {
	settings, err := w.webappSettingRepo.List(ctx, &WebAppSettingSelector{AppIDIn: appIDs}, 0, -1)
	if err != nil {
		return nil, err
	}
	ret := make(map[string]*WebAppSetting, len(appIDs))
	for _, appID := range appIDs {
		ret[appID] = unsetWebAppSetting()
	}
	for _, setting := range settings {
		ret[setting.AppID] = setting
	}
	return ret, nil
}

func (w *WebAppUsecase) IsWebAppReadyForVisit(ctx context.Context, code string) (bool, error) {
	return w.appRepo.IsWebAppReadyForVisit(ctx, code)
}

func (w *WebAppUsecase) IsUserAllowedToAccessWebAppByEmail(ctx context.Context, appCode string, email string, sso_verified bool) (bool, error) {
	user, err := w.memberRepo.FindByEmailIgnoreCase(ctx, email)
	if err != nil {
		if errors.ErrorMemberNotFound.Is(err) {
			return false, fmt.Errorf("user with email %s not found", email)
		}
		return false, err
	}
	return w.IsUserAllowedToAccessWebApp(ctx, appCode, user.ID)
}

func (w *WebAppUsecase) IsUserAllowedToAccessWebAppByAppID(ctx context.Context, appID string, userID string) (bool, error) {
	webAppSetting, err := w.webappSettingRepo.Get(ctx, &WebAppSettingSelector{AppID: new(appID)})
	if err != nil {
		if data.IsNotFound(err) {
			// assume public
			return true, nil
		}
		return false, err
	}

	if webAppSetting.AccessMode == access.ModePublic.String() {
		return true, nil
	}

	if userID == webSSOExternalUserID {
		return false, nil
	}

	// ensure user is active
	user, err := w.memberRepo.FindByID(ctx, userID)
	if err != nil {
		return false, err
	}
	if user.Status != account.MemberStatusActive.String() {
		return false, nil
	}

	if webAppSetting.AccessMode == access.ModePrivateAll.String() {
		return true, nil
	}

	// The allowed list is kept when an app leaves private mode, but only private mode uses it.
	if webAppSetting.AccessMode != access.ModePrivate.String() {
		return false, nil
	}

	// find if user id is directly in acl table

	exist, err := w.webAppACLRepo.Exist(ctx, &WebAppACLSelector{
		AppID:       &appID,
		SubjectID:   &userID,
		SubjectType: new(access.SubjectTypeAccount.String()),
	})
	if err != nil {
		return false, err
	}
	if exist {
		return true, nil
	}

	// find if user id is in any group that has access to the app
	// groupsJoined, err := w.memberGroupJoinRepo.FindAllByMemberID(ctx, userID)
	groupsJoined, err := w.memberGroupJoinRepo.List(ctx, &MemberGroupJoinSelector{AccountID: &userID}, 0, -1)
	if err != nil {
		return false, err
	}
	decendantGroupIDs := make([]string, 0, len(groupsJoined))
	for _, group := range groupsJoined {
		decendantGroupIDs = append(decendantGroupIDs, group.MemberGroupID)
	}

	// whitelistGroups, err := w.webAppACLRepo.FindAllGroupsByAppID(ctx, appID)
	whitelistGroups, err := w.webAppACLRepo.List(ctx, &WebAppACLSelector{AppID: &appID, SubjectType: new(access.SubjectTypeGroup.String())}, 0, -1)
	if err != nil {
		return false, err
	}
	ancestorGroupIDs := make([]string, 0, len(whitelistGroups))
	for _, group := range whitelistGroups {
		ancestorGroupIDs = append(ancestorGroupIDs, group.SubjectID)
	}

	// find if there is any intersection between the two sets
	// if there is, then user is allowed to access the app
	intersects := slice.HasIntersection(decendantGroupIDs, ancestorGroupIDs)
	if intersects {
		return true, nil
	}

	// user may be in a group that is not in the whitelist, but has a parent group in the whitelist
	valid, err := w.memberGroupClosureRepo.Exist(ctx, &MemberGroupClosureSelector{
		AncestorGroupIDIn:   ancestorGroupIDs,
		DescendantGroupIDIn: decendantGroupIDs,
	})
	if err != nil {
		return false, err
	}
	if valid {
		return true, nil
	}

	// not allowed
	return false, nil
}

func (w *WebAppUsecase) IsUserAllowedToAccessWebApp(ctx context.Context, appCode string, user_id string) (bool, error) {
	appID, err := w.appRepo.GetAppIDByCode(ctx, appCode)
	if err != nil {
		return false, err
	}

	return w.IsUserAllowedToAccessWebAppByAppID(ctx, appID, user_id)

}

func (w *WebAppUsecase) UpdateAccess(ctx context.Context, appID string, mode access.Mode, subjects []*Subject) error {
	appCode, err := w.appRepo.GetAppCodeByID(ctx, appID)
	if err != nil {
		return err
	}
	change := &WebAppAccess{AppID: appID, AppCode: appCode, Mode: mode, Subjects: subjects}
	if err := w.webappSettingRepo.SaveAccess(ctx, change); err != nil {
		return err
	}
	w.invalidateExtAppsCache(ctx, "UpdateAccess")
	return nil
}

// invalidateExtAppsCache best-effort drops the externally-accessible apps
// cache after a write. Failures are logged but never propagated — TTL is the
// safety net so the write itself stays successful.
func (w *WebAppUsecase) invalidateExtAppsCache(ctx context.Context, site string) {
	if w.extAppsCache == nil {
		return
	}
	if err := w.extAppsCache.Del(ctx); err != nil {
		w.logger.Warn("ext_apps_cache_del_failed", "site", site, "err", err)
	}
}

func (w *WebAppUsecase) GetWebAppWhitelistSubjects(ctx context.Context, appID string) ([]*GroupData, []*account.AccountData, error) {
	groups, err := w.webAppACLRepo.FindAllGroupsByAppID(ctx, appID)
	if err != nil {
		if data.IsNotFound(err) {
			groups = make([]*MemberGroup, 0)
		} else {
			return nil, nil, err
		}
	}

	// batch count members in groups
	groupIDs := make([]string, 0, len(groups))
	for _, group := range groups {
		groupIDs = append(groupIDs, group.ID)
	}
	groupSizes, err := w.memberGroupJoinRepo.BatchCountMembersByGroupIDs(ctx, groupIDs)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to batch count members: %w", err)
	}
	// convert groups to group data
	groupData := make([]*GroupData, len(groups))
	for i, group := range groups {
		if _, ok := groupSizes[group.ID]; !ok {
			groupSizes[group.ID] = 0
		}
		data := &GroupData{
			ID:        group.ID,
			Name:      group.Name,
			GroupSize: groupSizes[group.ID],
		}
		groupData[i] = data
	}

	members, err := w.webAppACLRepo.FindAllMembersByAppIDWithCleanup(ctx, appID)
	if err != nil {
		if data.IsNotFound(err) {
			members = make([]*account.AccountData, 0)
		} else {
			return nil, nil, err
		}
	}

	return groupData, members, nil
}

type SearchForWhilteListCandidatesRes struct {
	Subjects []*Subject
	CurrPage int
	HasMore  bool
}

func (w *WebAppUsecase) SearchForWhiteListCandidates(ctx context.Context, keyword string, pageNum int, results_per_page int, groupID *string) (*SearchForWhilteListCandidatesRes, error) {
	if groupID != nil && *groupID != "" {
		return w.searchForWhiteListCandidatesWithGroupID(ctx, keyword, pageNum, results_per_page, *groupID)
	} else {
		return w.searchForWhiteListCandidatesNoGroupID(ctx, keyword, pageNum, results_per_page)
	}

}

func (w *WebAppUsecase) searchForWhiteListCandidatesWithGroupID(ctx context.Context, keyword string, pageNum int, results_per_page int, groupID string) (*SearchForWhilteListCandidatesRes, error) {
	var (
		numGroups, numMembers int
		groupsErr, membersErr error
	)

	childrenGroups, err := w.memberGroupClosureRepo.FindChildren(ctx, groupID)
	if err != nil {
		return nil, err
	}
	childrenGroupIDs := make([]string, len(childrenGroups))
	for i, group := range childrenGroups {
		childrenGroupIDs[i] = group.ID
	}

	joinedMembers, err := w.memberGroupJoinRepo.FindAllByGroupIDWithCleanup(ctx, groupID)
	if err != nil {
		return nil, err
	}
	joinedMemberIDs := make([]string, len(joinedMembers))
	for i, member := range joinedMembers {
		joinedMemberIDs[i] = member.ID
	}

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		numGroups, groupsErr = w.memberGroupRepo.Count(ctx, &MemberGroupSelector{
			NameContains: new(keyword),
			IDIn:         childrenGroupIDs,
		})
	}()
	go func() {
		defer wg.Done()
		numMembers, membersErr = w.memberRepo.CountMembersByKeywordAndWhitelist(ctx, keyword, joinedMemberIDs)
	}()
	wg.Wait()

	if groupsErr != nil {
		return nil, fmt.Errorf("failed to count groups: %w", groupsErr)
	}
	if membersErr != nil {
		return nil, fmt.Errorf("failed to count members: %w", membersErr)
	}

	total := numGroups + numMembers
	globalStart := (pageNum - 1) * results_per_page
	globalEnd := globalStart + results_per_page

	// pagination
	groupStart := max(0, globalStart)
	groupEnd := min(globalEnd, numGroups)
	groupCount := max(0, groupEnd-groupStart)

	memberStart := max(0, globalStart-numGroups)
	memberEnd := max(0, globalEnd-numGroups)
	memberCount := max(0, memberEnd-memberStart)

	var (
		groups  []*MemberGroup
		members []*account.AccountData
	)

	wg.Add(2)
	go func() {
		defer wg.Done()
		if groupCount > 0 {
			groups, groupsErr = w.memberGroupRepo.List(ctx, &MemberGroupSelector{
				NameContains: new(keyword),
				IDIn:         childrenGroupIDs,
			}, groupStart, groupCount)
		}
	}()
	go func() {
		defer wg.Done()
		if memberCount > 0 {
			members, membersErr = w.memberRepo.FindMembersByKeywordAndWhitelist(ctx, keyword, joinedMemberIDs, memberStart, memberCount)
		}
	}()
	wg.Wait()

	if groupsErr != nil {
		return nil, fmt.Errorf("failed to query groups: %w", groupsErr)
	}
	if membersErr != nil {
		return nil, fmt.Errorf("failed to query members: %w", membersErr)
	}

	// batch count members in groups
	groupSizes := make(map[string]int)
	if len(groups) > 0 {
		groupIDs := make([]string, 0, len(groups))
		for _, g := range groups {
			groupIDs = append(groupIDs, g.ID)
		}
		sizes, err := w.memberGroupJoinRepo.BatchCountMembersByGroupIDs(ctx, groupIDs)
		if err != nil {
			return nil, fmt.Errorf("failed to batch count members: %w", err)
		}
		groupSizes = sizes
	}

	// combine groups and members
	subjects := make([]*Subject, 0, len(groups)+len(members))
	for _, group := range groups {
		subjects = append(subjects, &Subject{
			SubjectID:   group.ID,
			SubjectType: access.SubjectTypeGroup.String(),
			GroupData: &GroupData{
				ID:        group.ID,
				Name:      group.Name,
				GroupSize: groupSizes[group.ID],
			},
		})
	}
	for _, member := range members {
		subjects = append(subjects, &Subject{
			SubjectID:   member.ID,
			SubjectType: access.SubjectTypeAccount.String(),
			AccountData: member,
		})
	}

	hasMore := globalEnd < total

	return &SearchForWhilteListCandidatesRes{
		Subjects: subjects,
		CurrPage: pageNum,
		HasMore:  hasMore,
	}, nil
}

func (w *WebAppUsecase) searchForWhiteListCandidatesNoGroupID(ctx context.Context, keyword string, pageNum int, results_per_page int) (*SearchForWhilteListCandidatesRes, error) {
	var (
		numGroups, numMembers int
		groupsErr, membersErr error
	)

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		numGroups, groupsErr = w.memberGroupRepo.Count(ctx, &MemberGroupSelector{
			NameContains: new(keyword),
		})
	}()
	go func() {
		defer wg.Done()
		numMembers, membersErr = w.memberRepo.CountMembersByKeyword(ctx, keyword)
	}()
	wg.Wait()

	if groupsErr != nil {
		return nil, fmt.Errorf("failed to count groups: %w", groupsErr)
	}
	if membersErr != nil {
		return nil, fmt.Errorf("failed to count members: %w", membersErr)
	}

	total := numGroups + numMembers
	globalStart := (pageNum - 1) * results_per_page
	globalEnd := globalStart + results_per_page

	// pagination
	groupStart := max(0, globalStart)
	groupEnd := min(globalEnd, numGroups)
	groupCount := max(0, groupEnd-groupStart)

	memberStart := max(0, globalStart-numGroups)
	memberEnd := max(0, globalEnd-numGroups)
	memberCount := max(0, memberEnd-memberStart)

	var (
		groups  []*MemberGroup
		members []*account.AccountData
	)
	wg.Add(2)
	go func() {
		defer wg.Done()
		if groupCount > 0 {
			groups, groupsErr = w.memberGroupRepo.List(ctx, &MemberGroupSelector{
				NameContains: new(keyword),
			}, groupStart, groupCount)
		}
	}()
	go func() {
		defer wg.Done()
		if memberCount > 0 {
			members, membersErr = w.memberRepo.FindMembersByKeyword(ctx, keyword, memberStart, memberCount)
		}
	}()
	wg.Wait()

	if groupsErr != nil {
		return nil, fmt.Errorf("failed to query groups: %w", groupsErr)
	}
	if membersErr != nil {
		return nil, fmt.Errorf("failed to query members: %w", membersErr)
	}

	// batch count members in groups
	groupSizes := make(map[string]int)
	if len(groups) > 0 {
		groupIDs := make([]string, 0, len(groups))
		for _, g := range groups {
			groupIDs = append(groupIDs, g.ID)
		}
		sizes, err := w.memberGroupJoinRepo.BatchCountMembersByGroupIDs(ctx, groupIDs)
		if err != nil {
			return nil, fmt.Errorf("failed to batch count members: %w", err)
		}
		groupSizes = sizes
	}

	// combine groups and members
	subjects := make([]*Subject, 0, len(groups)+len(members))
	for _, group := range groups {
		subjects = append(subjects, &Subject{
			SubjectID:   group.ID,
			SubjectType: access.SubjectTypeGroup.String(),
			GroupData: &GroupData{
				ID:        group.ID,
				Name:      group.Name,
				GroupSize: groupSizes[group.ID],
			},
		})
	}
	for _, member := range members {
		subjects = append(subjects, &Subject{
			SubjectID:   member.ID,
			SubjectType: access.SubjectTypeAccount.String(),
			AccountData: member,
		})
	}

	hasMore := globalEnd < total

	return &SearchForWhilteListCandidatesRes{
		Subjects: subjects,
		CurrPage: pageNum,
		HasMore:  hasMore,
	}, nil
}

func (w *WebAppUsecase) CreateMemberGroup(ctx context.Context, name string) (*MemberGroup, error) {
	group, err := w.memberGroupRepo.Create(ctx, &MemberGroupFields{
		Name: new(name),
	})
	if err != nil {
		return nil, err
	}
	return group, nil
}

func (w *WebAppUsecase) SetSystemWebAppSetting(ctx context.Context, settings *UpdateSystemWebAppAuthSettingReq, user_id string) error {
	// update sso settings
	if settings.AllowSSO != nil {
		// get current settings
		var ssoSettings *sysconf.SSOSettings
		var err error
		ssoSettings, err = sysconf.GetOrDefault(ctx, w.sysConfigRepo, sysconf.WEB_SSO_SETTINGS)
		if err != nil {
			return err
		}
		ssoSettings.SSOEnforced = *settings.AllowSSO

		err = sysconf.SetWithUserId(ctx, w.sysConfigRepo, sysconf.WEB_SSO_SETTINGS, ssoSettings, user_id)
		if err != nil {
			return err
		}
	}

	// update email password settings
	if settings.AllowEmailPasswordLogin != nil {
		// get current settings
		var emailPassSettings *sysconf.SystemWebAppEmailPasswordLoginSettings
		emailPassSettings, err := sysconf.GetOrDefault(ctx, w.sysConfigRepo, sysconf.SYSTEM_WEB_APP_EMAIL_PASSWORD_LOGIN_SETTINGS)
		if err != nil {
			return err
		}
		emailPassSettings.Enabled = *settings.AllowEmailPasswordLogin
		err = sysconf.SetWithUserId(ctx, w.sysConfigRepo, sysconf.SYSTEM_WEB_APP_EMAIL_PASSWORD_LOGIN_SETTINGS, emailPassSettings, user_id)
		if err != nil {
			return err
		}
	}

	// update email code settings
	if settings.AllowEmailCodeLogin != nil {
		// get current settings
		var emailCodeSettings *sysconf.SystemWebAppEmailCodeLoginSettings
		emailCodeSettings, err := sysconf.GetOrDefault(ctx, w.sysConfigRepo, sysconf.SYSTEM_WEB_APP_EMAIL_CODE_LOGIN_SETTINGS)
		if err != nil {
			return err
		}
		emailCodeSettings.Enabled = *settings.AllowEmailCodeLogin
		err = sysconf.SetWithUserId(ctx, w.sysConfigRepo, sysconf.SYSTEM_WEB_APP_EMAIL_CODE_LOGIN_SETTINGS, emailCodeSettings, user_id)
		if err != nil {
			return err
		}
	}
	return nil
}

func (w *WebAppUsecase) GetSystemWebAppSetting(ctx context.Context) (*SystemWebAppAuthSetting, error) {
	ret := &SystemWebAppAuthSetting{}

	// find sso settings
	var ssoSettings *sysconf.SSOSettings
	ssoSettings, err := sysconf.GetOrDefault(ctx, w.sysConfigRepo, sysconf.WEB_SSO_SETTINGS)
	if err != nil {
		w.logger.Error("failed to find sso settings", "error", err)
		ret.AllowSSO = false
	} else {
		ret.AllowSSO = ssoSettings.SSOEnforced
	}

	// find email password settings
	var emailPassSettings *sysconf.SystemWebAppEmailPasswordLoginSettings
	emailPassSettings, err = sysconf.GetOrDefault(ctx, w.sysConfigRepo, sysconf.SYSTEM_WEB_APP_EMAIL_PASSWORD_LOGIN_SETTINGS)
	if err == nil {
		ret.AllowEmailPasswordLogin = emailPassSettings.Enabled
	} else {
		w.logger.Error("failed to find email password settings", "error", err)
		ret.AllowEmailPasswordLogin = false
	}

	// find email code settings
	var emailCodeSettings *sysconf.SystemWebAppEmailCodeLoginSettings
	emailCodeSettings, err = sysconf.GetOrDefault(ctx, w.sysConfigRepo, sysconf.SYSTEM_WEB_APP_EMAIL_CODE_LOGIN_SETTINGS)
	if err == nil {
		ret.AllowEmailCodeLogin = emailCodeSettings.Enabled
	} else {
		w.logger.Error("failed to find email code settings", "error", err)
		ret.AllowEmailCodeLogin = false
	}

	return ret, nil

}

func (w *WebAppUsecase) CleanUpWebApp(appID string) {
	// delete all subjects
	ctx1, cancel1 := context.WithTimeout(context.Background(), 5*time.Minute)
	// err := w.webAppACLRepo.DeleteAllSubjectsByAppID(ctx1, appID)
	err := w.webAppACLRepo.Delete(ctx1, &WebAppACLSelector{AppID: &appID})
	if err != nil {
		w.logger.Error("failed to delete all subjects", "error", err, "app_id", appID)
	}
	cancel1()

	// delete webapp setting
	ctx2, cancel2 := context.WithTimeout(context.Background(), 1*time.Minute)
	// err = w.webappSettingRepo.DeleteByAppID(ctx2, appID)
	err = w.webappSettingRepo.Delete(ctx2, &WebAppSettingSelector{AppID: &appID})
	if err != nil {
		w.logger.Error("failed to delete webapp setting", "error", err, "app_id", appID)
	}
	cancel2()

	// the deleted setting may have been public/sso_verified — invalidate the
	// externally-accessible apps cache best-effort.
	ctx3, cancel3 := context.WithTimeout(context.Background(), 30*time.Second)
	w.invalidateExtAppsCache(ctx3, "CleanUpWebApp")
	cancel3()
}

func (w *WebAppUsecase) UpdateGroupSubjects(ctx context.Context, groupID string, subjects []*Subject) error {
	// delete all subgroups
	err := w.deleteGroup(ctx, groupID)
	if err != nil {
		return err
	}

	// create all subjects
	for _, subject := range subjects {
		// for member
		if subject.SubjectType == access.SubjectTypeAccount.String() {
			_, err = w.memberGroupJoinRepo.Create(ctx, &MemberGroupJoinFields{
				AccountID:     new(subject.SubjectID),
				MemberGroupID: new(groupID),
			})

			if err != nil {
				return err
			}
		}

		// for group
		if subject.SubjectType == access.SubjectTypeGroup.String() {
			err = w.addNewSubGroup(ctx, subject.SubjectID, groupID)
			if err != nil {
				return err
			}
		}
	}

	return nil
}

func (w *WebAppUsecase) GetMemberJoinedGroups(ctx context.Context, memberID string) ([]*GroupData, error) {
	// groups, err := w.memberGroupJoinRepo.FindAllByMemberID(ctx, memberID)
	joins, err := w.memberGroupJoinRepo.List(ctx, &MemberGroupJoinSelector{AccountID: &memberID}, 0, -1)
	if err != nil {
		return nil, err
	}
	groups := make([]*MemberGroup, len(joins))
	for i, join := range joins {
		groups[i], err = w.memberGroupJoinRepo.ConvertJoinToMemberGroup(ctx, join)
		if err != nil {
			return nil, err
		}
	}
	// batch count members in groups
	groupIDs := make([]string, 0, len(groups))
	for _, group := range groups {
		groupIDs = append(groupIDs, group.ID)
	}
	groupSizes, err := w.memberGroupJoinRepo.BatchCountMembersByGroupIDs(ctx, groupIDs)
	if err != nil {
		return nil, fmt.Errorf("failed to batch count members: %w", err)
	}
	// combine groups and members
	ret := make([]*GroupData, 0, len(groups))
	for _, group := range groups {
		ret = append(ret, &GroupData{
			ID:        group.ID,
			Name:      group.Name,
			GroupSize: groupSizes[group.ID],
		})
	}

	return ret, nil
}

func (w *WebAppUsecase) BatchGetMemberJoinedGroups(ctx context.Context, memberIDs []string) (map[string][]*GroupData, error) {
	if len(memberIDs) == 0 {
		return map[string][]*GroupData{}, nil
	}
	groupsByMember, err := w.memberGroupJoinRepo.FindAllByMemberIDs(ctx, memberIDs)
	if err != nil {
		return nil, err
	}
	result := make(map[string][]*GroupData, len(memberIDs))
	for _, memberID := range memberIDs {
		groups := groupsByMember[memberID]
		if groups == nil {
			groups = groupsByMember[strings.ToLower(strings.TrimSpace(memberID))]
		}
		items := make([]*GroupData, 0, len(groups))
		for _, group := range groups {
			if group == nil {
				continue
			}
			items = append(items, &GroupData{
				ID:   group.ID,
				Name: group.Name,
			})
		}
		result[memberID] = items
	}
	return result, nil
}

func (w *WebAppUsecase) UpdateJoinedGroups(ctx context.Context, accountID string, groupIDs []string) error {
	// delete old groups
	// err := w.memberGroupJoinRepo.DeleteAllByUserID(ctx, accountID)
	err := w.memberGroupJoinRepo.Delete(ctx, &MemberGroupJoinSelector{AccountID: &accountID})
	if err != nil {
		return err
	}

	// create all groups
	for _, groupID := range groupIDs {
		// _, err = w.memberGroupJoinRepo.Create(ctx, accountID, groupID)
		_, err = w.memberGroupJoinRepo.Create(ctx, &MemberGroupJoinFields{
			AccountID:     new(accountID),
			MemberGroupID: new(groupID),
		})
		if err != nil {
			return err
		}
	}

	return nil
}

func (w *WebAppUsecase) UpdateMembersInGroups(ctx context.Context, groupID string, memberIDs []string) error {
	// delete old members
	// err := w.memberGroupJoinRepo.DeleteAllByGroupID(ctx, groupID)
	err := w.memberGroupJoinRepo.Delete(ctx, &MemberGroupJoinSelector{MemberGroupID: &groupID})
	if err != nil {
		return err
	}

	// create all members
	for _, memberID := range memberIDs {
		// _, err = w.memberGroupJoinRepo.Create(ctx, memberID, groupID)
		_, err = w.memberGroupJoinRepo.Create(ctx, &MemberGroupJoinFields{
			AccountID:     new(memberID),
			MemberGroupID: new(groupID),
		})
		if err != nil {
			return err
		}
	}

	return nil
}

// CRUD for groups
func (w *WebAppUsecase) GetRootGroups(ctx context.Context) ([]*GroupData, error) {
	groups, err := w.getRootGroups(ctx)
	if err != nil {
		return nil, err
	}

	return groups, nil
}

type CreateGroupInfo struct {
	Name string
}

func (w *WebAppUsecase) AddNewRootGroups(ctx context.Context, infos []*CreateGroupInfo) ([]*GroupData, error) {
	// check if group name already exists?
	seenNames := make(map[string]struct{}, len(infos))
	for _, info := range infos {
		if _, dup := seenNames[info.Name]; dup {
			return nil, errors.ErrorMemberGroupAlreadyExists(info.Name)
		}
		seenNames[info.Name] = struct{}{}
		exist, err := w.memberGroupRepo.Exists(ctx, &MemberGroupSelector{Name: &info.Name})
		if err != nil {
			return nil, err
		}
		if exist {
			return nil, errors.ErrorMemberGroupAlreadyExists(info.Name)
		}
	}

	ret := make([]*GroupData, 0, len(infos))
	for _, info := range infos {

		// count all groups
		currMax, err := w.memberGroupRepo.GetMaxOrderIndex(ctx)
		if err != nil {
			return nil, err
		}

		// group, err := w.memberGroupRepo.Create(ctx, info.Name)
		group, err := w.memberGroupRepo.Create(ctx, &MemberGroupFields{
			Name:  new(info.Name),
			Order: new(currMax + 1),
		})
		if err != nil {
			return nil, err
		}

		ret = append(ret, &GroupData{
			ID:        group.ID,
			Name:      group.Name,
			GroupSize: 0,
		})
	}
	return ret, nil

}

type UpdateGroupReq struct {
	ID   string
	Name *string
}

func (w *WebAppUsecase) UpdateGroups(ctx context.Context, req []*UpdateGroupReq) ([]*GroupData, error) {
	// first check if group name already exists except for the current group
	seenNames := make(map[string]struct{}, len(req))
	for _, groupReq := range req {
		if groupReq.Name == nil {
			return nil, errors.NewInvalidRequestParameter("group name is nil")
		}
		if _, dup := seenNames[*groupReq.Name]; dup {
			return nil, errors.ErrorMemberGroupAlreadyExists(*groupReq.Name)
		}
		seenNames[*groupReq.Name] = struct{}{}
		exist, err := w.memberGroupRepo.Exists(ctx, &MemberGroupSelector{Name: groupReq.Name, IDNotEQ: &groupReq.ID})
		if err != nil {
			return nil, err
		}
		if exist {
			return nil, errors.ErrorMemberGroupAlreadyExists(*groupReq.Name)
		}
	}

	// if only one group is given, then update group name and keep order
	if len(req) == 1 {
		group := req[0]
		if group.Name != nil {
			// group, err := w.memberGroupRepo.Update(ctx, group.ID, *group.Name)
			if err := w.memberGroupRepo.Update(ctx, &MemberGroupSelector{ID: &group.ID}, &MemberGroupFields{
				Name: new(*group.Name),
			}); err != nil {
				return nil, err
			}
			group, err := w.memberGroupRepo.Get(ctx, &MemberGroupSelector{ID: &group.ID})
			if err != nil {
				return nil, err
			}
			groupData, err := w.memberGroupRepo.ConvertMemberGroupToGroupData(ctx, group)
			if err != nil {
				return nil, err
			}
			return []*GroupData{groupData}, nil
		}
	}

	// then update group name and order
	ret := make([]*GroupData, 0, len(req))
	for i, group := range req {
		if group.Name != nil {
			// group, err := w.memberGroupRepo.Update(ctx, group.ID, *group.Name)
			if err := w.memberGroupRepo.Update(ctx, &MemberGroupSelector{ID: &group.ID}, &MemberGroupFields{
				Name:  new(*group.Name),
				Order: new(i),
			}); err != nil {
				return nil, err
			}

			group, err := w.memberGroupRepo.Get(ctx, &MemberGroupSelector{ID: &group.ID})
			if err != nil {
				return nil, err
			}

			groupData, err := w.memberGroupRepo.ConvertMemberGroupToGroupData(ctx, group)
			if err != nil {
				return nil, err
			}
			ret = append(ret, groupData)
		}
	}

	return ret, nil
}

func (w *WebAppUsecase) DeleteGroups(ctx context.Context, groupIDs []string) error {
	for _, groupID := range groupIDs {
		err := w.deleteGroup(ctx, groupID)
		if err != nil {
			return err
		}
	}

	return nil
}

func (w *WebAppUsecase) GetGroupSubjects(ctx context.Context, groupID string) ([]*Subject, error) {
	if groupID == "" {
		return w.getRootSubjects(ctx)
	}

	// find all children groups
	groups, err := w.memberGroupClosureRepo.FindChildren(ctx, groupID)
	if err != nil {
		return nil, err
	}

	groupIDs := make([]string, 0, len(groups))
	for _, group := range groups {
		groupIDs = append(groupIDs, group.ID)
	}
	// batch count members in groups
	groupSizes, err := w.memberGroupJoinRepo.BatchCountMembersByGroupIDs(ctx, groupIDs)
	if err != nil {
		return nil, fmt.Errorf("failed to batch count members: %w", err)
	}

	// find all members in this group
	members, err := w.memberGroupJoinRepo.FindAllByGroupIDWithCleanup(ctx, groupID)
	if err != nil {
		return nil, err
	}

	ret := make([]*Subject, 0, len(groups)+len(members))
	for _, group := range groups {
		ret = append(ret, &Subject{
			SubjectID:   group.ID,
			SubjectType: access.SubjectTypeGroup.String(),
			GroupData: &GroupData{
				ID:        group.ID,
				Name:      group.Name,
				GroupSize: groupSizes[group.ID],
			},
		})
	}
	for _, member := range members {
		ret = append(ret, &Subject{
			SubjectID:   member.ID,
			SubjectType: access.SubjectTypeAccount.String(),
			AccountData: member,
		})
	}
	return ret, nil

}

func (w *WebAppUsecase) CleanUpOnMemberDeletion(ctx context.Context, memberID string) error {
	// quit all groups
	err := w.memberGroupJoinRepo.Delete(ctx, &MemberGroupJoinSelector{AccountID: &memberID})
	if err != nil {
		return nil
	}

	// quit all app acls
	err = w.webAppACLRepo.Delete(ctx, &WebAppACLSelector{SubjectID: &memberID, SubjectType: new(access.SubjectTypeAccount.String())})
	if err != nil {
		return nil
	}

	return nil
}

func (w *WebAppUsecase) getRootSubjects(ctx context.Context) ([]*Subject, error) {
	// find all root groups
	rootGroups, err := w.getRootGroups(ctx)
	if err != nil {
		return nil, err
	}

	// find all root members
	rootMembers, err := w.memberGroupJoinRepo.GetRootMembers(ctx)
	if err != nil {
		return nil, err
	}

	ret := make([]*Subject, 0, len(rootGroups)+len(rootMembers))
	for _, group := range rootGroups {
		ret = append(ret, &Subject{
			SubjectID:   group.ID,
			SubjectType: access.SubjectTypeGroup.String(),
			GroupData:   group,
		})
	}

	for _, member := range rootMembers {
		ret = append(ret, &Subject{
			SubjectID:   member.ID,
			SubjectType: access.SubjectTypeAccount.String(),
			AccountData: member,
		})
	}

	return ret, nil
}

func (w *WebAppUsecase) getRootGroups(ctx context.Context) ([]*GroupData, error) {
	// find all root groups
	rootGroups, err := w.memberGroupClosureRepo.GetRootGroups(ctx)
	if err != nil {
		return nil, err
	}
	rootGroupIDs := make([]string, 0, len(rootGroups))
	for _, group := range rootGroups {
		rootGroupIDs = append(rootGroupIDs, group.ID)
	}
	rootGroupDatas, err := w.memberGroupJoinRepo.BatchCountMembersByGroupIDs(ctx, rootGroupIDs)
	if err != nil {
		return nil, err
	}

	ret := make([]*GroupData, 0, len(rootGroups))
	for _, group := range rootGroups {
		ret = append(ret, &GroupData{
			ID:        group.ID,
			Name:      group.Name,
			GroupSize: rootGroupDatas[group.ID],
		})
	}
	return ret, nil
}

func (w *WebAppUsecase) deleteGroup(ctx context.Context, groupID string) error {
	// find all descendants
	descendants, err := w.memberGroupClosureRepo.FindAllDescendants(ctx, groupID)
	if err != nil {
		return err
	}
	// self, err := w.memberGroupRepo.FindByID(ctx, groupID)
	self, err := w.memberGroupRepo.Get(ctx, &MemberGroupSelector{ID: &groupID})
	if err != nil {
		return err
	}
	descendants = append(descendants, self)

	// for each descendant, delete all closures that has this group as descendant and members
	for _, descendant := range descendants {
		// err = w.memberGroupClosureRepo.DeleteAllByDescendant(ctx, descendant.ID)
		err = w.memberGroupClosureRepo.Delete(ctx, &MemberGroupClosureSelector{DescendantGroupID: &descendant.ID})
		if err != nil {
			return err
		}

		// err = w.memberGroupJoinRepo.DeleteAllByGroupID(ctx, descendant.ID)
		err = w.memberGroupJoinRepo.Delete(ctx, &MemberGroupJoinSelector{MemberGroupID: &descendant.ID})
		if err != nil {
			return err
		}

		err = w.memberGroupRepo.Delete(ctx, &MemberGroupSelector{ID: &descendant.ID})
		if err != nil {
			return err
		}

		// delete all acls
		err = w.webAppACLRepo.Delete(ctx, &WebAppACLSelector{SubjectID: &descendant.ID, SubjectType: new(access.SubjectTypeGroup.String())})
		if err != nil {
			return err
		}
	}

	return nil
}

func (w *WebAppUsecase) addNewSubGroup(ctx context.Context, groupID string, parentGroupID string) error {
	// potentials, err := w.memberGroupClosureRepo.FindClosuresByDescendant(ctx, parentGroupID)
	potentials, err := w.memberGroupClosureRepo.List(ctx, &MemberGroupClosureSelector{DescendantGroupID: &parentGroupID}, 0, -1)
	if err != nil {
		return err
	}

	// for each potential, create a new closure
	for _, potential := range potentials {
		// _, err = w.memberGroupClosureRepo.Create(ctx, potential.AncestorGroupID, groupID, potential.Depth+1)
		_, err = w.memberGroupClosureRepo.Create(ctx, &MemberGroupClosureFields{
			AncestorGroupID:   new(potential.AncestorGroupID),
			DescendantGroupID: new(groupID),
			Depth:             new(potential.Depth + 1),
		})
		if err != nil {
			return err
		}
	}

	// create a new closure for parent
	// _, err = w.memberGroupClosureRepo.Create(ctx, parentGroupID, groupID, 1)
	_, err = w.memberGroupClosureRepo.Create(ctx, &MemberGroupClosureFields{
		AncestorGroupID:   new(parentGroupID),
		DescendantGroupID: new(groupID),
		Depth:             new(1),
	})
	if err != nil {
		return err
	}

	return nil
}

type ExternallyAccessibleApp struct {
	AppID     string
	TenantID  string
	Mode      string
	Name      string
	UpdatedAt time.Time
}

type ExternallyAccessibleAppsPage struct {
	Apps    []ExternallyAccessibleApp
	Total   int
	HasMore bool
}

const (
	extAppsDefaultPage  = 1
	extAppsDefaultLimit = 20
	extAppsMaxLimit     = 200
)

// ListExternallyAccessibleApps returns app_ids of apps whose webapp setting
// access mode is public or sso_verified, optionally filtered by mode/name,
// then paginated. The access-mode-controlled id set is cached; mode/name
// filtering is delegated to the dify ent layer (pkg/app).
func (w *WebAppUsecase) ListExternallyAccessibleApps(
	ctx context.Context,
	page, limit int,
	modeFilter, nameFilter string,
) (*ExternallyAccessibleAppsPage, error) {
	if page < 1 {
		page = extAppsDefaultPage
	}
	if limit < 1 {
		limit = extAppsDefaultLimit
	}
	if limit > extAppsMaxLimit {
		limit = extAppsMaxLimit
	}

	permittedIDs, err := w.loadExternallyAccessibleAppIDs(ctx)
	if err != nil {
		return nil, err
	}

	matched := make([]ExternallyAccessibleApp, 0)
	if len(permittedIDs) > 0 {
		rows, err := w.appUsecase.ListNormalByIDs(ctx, permittedIDs, modeFilter, nameFilter)
		if err != nil {
			return nil, fmt.Errorf("list apps by ids: %w", err)
		}
		for _, r := range rows {
			matched = append(matched, ExternallyAccessibleApp{
				AppID:     r.ID,
				TenantID:  r.TenantID,
				Mode:      r.Mode,
				Name:      r.Name,
				UpdatedAt: r.UpdatedAt,
			})
		}
	}

	total := len(matched)
	start := (page - 1) * limit
	end := start + limit
	if start > total {
		start = total
	}
	if end > total {
		end = total
	}
	return &ExternallyAccessibleAppsPage{
		Apps:    matched[start:end],
		Total:   total,
		HasMore: end < total,
	}, nil
}

func (w *WebAppUsecase) loadExternallyAccessibleAppIDs(ctx context.Context) ([]string, error) {
	if w.extAppsCache != nil {
		if cached, hit, cerr := w.extAppsCache.Get(ctx); cerr != nil {
			w.logger.Warn("ext_apps_cache_get_failed", "err", cerr)
		} else if hit {
			return cached, nil
		}
	}

	appIDs, err := w.webappSettingRepo.ListAppIDsByAccessModes(ctx, []access.Mode{
		access.ModePublic,
		access.ModeSSOVerified,
	})
	if err != nil {
		return nil, fmt.Errorf("list app ids by access modes: %w", err)
	}

	if w.extAppsCache != nil {
		if serr := w.extAppsCache.Set(ctx, appIDs); serr != nil {
			w.logger.Warn("ext_apps_cache_set_failed", "err", serr)
		}
	}
	return appIDs, nil
}
