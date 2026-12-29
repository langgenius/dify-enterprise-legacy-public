package biz

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
	"golang.org/x/sync/errgroup"

	"github.com/langgenius/dify-enterprise/pkg/workflow"
)

type AppCatalogDetail struct {
	*AppCatalogItem
	Deployments []AppCatalogDeployment
}

type AppCatalogDeployment struct {
	AppCatalogEnvironment
	Version        *ConsoleWorkflowVersion
	VersionsBehind *uint32
	// Built-in reads when its version was published.
	DeployedAt *time.Time
	Access     AppCatalogAccess
}

// MCP and triggers only ever come from Dify: managed environments do not serve either.
type AppCatalogAccess struct {
	WebAppEnabled bool
	WebAppCode    string
	APIEnabled    bool
	MCPEnabled    bool
	Triggers      []AppCatalogTrigger
}

// AppCatalogTrigger keeps Dify's own spelling of type and status; webhook URLs are credentials and never read.
type AppCatalogTrigger struct {
	Type         string
	Title        string
	ProviderName string
	Status       string
}

// Sees exactly the apps List does, so one gone from the list is ErrAppNotFound here too.
func (uc *AppCatalogUsecase) Get(ctx context.Context, appID uuid.UUID) (*AppCatalogDetail, error) {
	source, err := uc.source.Get(ctx, appID)
	if err != nil {
		return nil, err
	}
	rows := []*AppCatalogRow{source.AppCatalogRow}
	deployed, err := uc.readDeployments(ctx, rows)
	if err != nil {
		return nil, err
	}
	item := appCatalogItems(rows, deployed)[0]
	managed := slices.ContainsFunc(item.Environments, func(environment AppCatalogEnvironment) bool {
		return !environment.BuiltIn()
	})
	var published []*workflow.DifyWorkflow
	if managed {
		if published, err = uc.versions.ListByApp(ctx, source.WorkspaceID, source.ID); err != nil {
			return nil, fmt.Errorf("app catalog: read versions: %w", err)
		}
	}
	access, err := uc.readAccess(ctx, source, managed)
	if err != nil {
		return nil, err
	}

	versions := newConsoleWorkflowVersionCatalog(published)
	detail := &AppCatalogDetail{
		AppCatalogItem: item,
		Deployments:    make([]AppCatalogDeployment, 0, len(item.Environments)),
	}
	for _, environment := range item.Environments {
		deployment := appCatalogDeployment(environment, source, versions)
		deployment.Access = access[appCatalogAccessKey(environment)]
		detail.Deployments = append(detail.Deployments, deployment)
	}
	return detail, nil
}

// Activity reads the built-in environment from Dify and every other one from the ledger's logs.
func (uc *AppCatalogUsecase) Activity(ctx context.Context, appID uuid.UUID) (AppActivity, error) {
	var source *AppCatalogSourceDetail
	var activity AppActivity
	group, groupCtx := errgroup.WithContext(ctx)
	group.Go(func() (err error) {
		source, err = uc.source.Get(groupCtx, appID)
		return err
	})
	group.Go(func() (err error) {
		activity, err = uc.invocations.ManagedAppActivity(groupCtx, appID)
		return err
	})
	if err := group.Wait(); err != nil {
		return AppActivity{}, err
	}
	if source.BuiltIn.Invocations == 0 && source.LastInvokedAt == nil {
		return activity, nil
	}
	builtIn := AppEnvironmentActivity{
		InvocationCount: source.BuiltIn.Invocations,
		ErrorCount:      source.FailedInvocations,
		LastInvokedAt:   source.LastInvokedAt,
	}
	activity.Environments = append([]AppEnvironmentActivity{builtIn}, activity.Environments...)
	return activity, nil
}

func (uc *AppCatalogUsecase) readAccess(
	ctx context.Context,
	source *AppCatalogSourceDetail,
	managed bool,
) (map[uuid.UUID]AppCatalogAccess, error) {
	access := map[uuid.UUID]AppCatalogAccess{uuid.Nil: source.Access}
	if !managed {
		return access, nil
	}
	webApps, err := uc.webApps.ListByApp(ctx, source.WorkspaceID, source.ID)
	if err != nil {
		return nil, fmt.Errorf("app catalog: read web app settings: %w", err)
	}
	apis, err := uc.apis.ListByApp(ctx, source.WorkspaceID, source.ID)
	if err != nil {
		return nil, fmt.Errorf("app catalog: read api settings: %w", err)
	}
	for _, setting := range webApps {
		entry := access[setting.EnvironmentID]
		entry.WebAppEnabled = setting.Enabled
		entry.WebAppCode = setting.AppCode
		access[setting.EnvironmentID] = entry
	}
	for _, setting := range apis {
		entry := access[setting.EnvironmentID]
		entry.APIEnabled = setting.Enabled
		access[setting.EnvironmentID] = entry
	}
	return access, nil
}

func appCatalogAccessKey(environment AppCatalogEnvironment) uuid.UUID {
	if environment.BuiltIn() {
		return uuid.Nil
	}
	return environment.Environment.ID
}

func appCatalogDeployment(
	environment AppCatalogEnvironment,
	source *AppCatalogSourceDetail,
	versions consoleWorkflowVersionCatalog,
) AppCatalogDeployment {
	out := AppCatalogDeployment{AppCatalogEnvironment: environment}
	if environment.BuiltIn() {
		out.DeployedAt = source.PublishedAt
		out.Version = source.Version
		out.VersionsBehind = source.versionsBehind()
		return out
	}
	// Only classify() fills the state in.
	if environment.state == nil {
		return out
	}
	serving := environment.state.ServingRevision
	if serving == nil || serving.IsUndeploy() {
		return out
	}
	out.Version = consoleServingWorkflowVersion(serving, environment.state.ServingOperation, versions)
	out.VersionsBehind = versions.lag(serving)
	out.DeployedAt = serving.FinalizedAt
	return out
}
