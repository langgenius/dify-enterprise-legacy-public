package server

import v1 "github.com/langgenius/dify-enterprise/pkg/apis/enterprise/v1"

// webapp api
var (
	webAppEnterpriseWhiteList = []string{
		v1.OperationWebAppAuthGetWebAppAccessMode,
		v1.OperationWebAppAuthGetGroupSubjects,
		v1.OperationWebAppAuthSearchForWhilteListCandidates,
		v1.OperationWebAppAuthUpdateGroupSubjects,
		v1.OperationWebAppAuthIsUserAllowedToAccessWebApp,
	}

	webAppInnerWhiteList = []string{
		v1.OperationWebAppAuthInnerGetWebAppAccessModeByID,
		v1.OperationWebAppAuthInnerGetWebAppAccessModeByCode,
		v1.OperationWebAppAuthInnerIsUserAllowedToAccessWebApp,
		v1.OperationWebAppAuthInnerGetWebAppWhitelistSubjects,
		v1.OperationWebAppAuthInnerUpdateAccessMode,
		v1.OperationWebAppAuthInnerCleanApp,
		v1.OperationWebAppAuthInnerBatchGetWebAppAccessModesByID,
		v1.OperationWebAppAuthInnerBatchIsUserAllowedToAccessWebApp,
		v1.OperationWebAppAuthInnerListExternallyAccessibleApps,
	}

	workspaceInnerWhiteList = []string{
		v1.OperationEnterpriseWorkspaceInnerGetWorkspacePermission,
		v1.OperationEnterpriseWorkspaceInnerTryAddAccountToDefaultWorkspace,
	}
)
