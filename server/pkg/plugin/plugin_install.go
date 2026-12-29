package plugin

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/langgenius/dify-enterprise/pkg/apis/common"
	"github.com/langgenius/dify-enterprise/pkg/daemonclient"
	"github.com/langgenius/dify-enterprise/pkg/daemonclient/types"
	"github.com/langgenius/dify-enterprise/pkg/data"
	enterprise_ent "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/plugin_daemon/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/plugin_daemon/ent/plugininstallations"
	"github.com/langgenius/dify-enterprise/pkg/util/httpx"
)

type PluginGlobalInstallation struct {
	PluginUniqueIdentifier string `json:"plugin_unique_identifier"`
}

type PluginInstallUsecase interface {
	InstallPluginToTenant(
		ctx context.Context,
		tenantID string,
		pluginUniqueIdentifier string,
		source types.PluginSource,
	) (string, error)

	UpgradePluginForTenant(
		ctx context.Context,
		tenantID string,
		originalPluginUniqueIdentifier string,
		pluginUniqueIdentifier string,
		source types.PluginSource,
	) (string, error)

	// UninstallPluginFromTenant if the plugin is installed, otherwise do nothing
	UninstallPluginFromTenant(
		ctx context.Context,
		tenantID string,
		pluginUniqueIdentifier string,
	) error

	UninstallAllPluginsForTenant(
		ctx context.Context,
		tenantID string,
	) error

	InstalledTenantsForPlugin(
		ctx context.Context,
		pluginID string,
	) (map[string]InstalledPluginRef, error)

	UploadPluginPackage(
		ctx context.Context,
		tenantID string,
		packageData []byte,
	) (*types.PluginUploadResponse, error)

	ReinstallPlugin(
		ctx context.Context,
		pluginUniqueIdentifier string,
	) error

	UninstallPlugin(ctx context.Context, pluginUniqueIdentifier string) error
}

type pluginInstallUsecase struct {
	daemonClient             *daemonclient.DaemonClientset
	pluginClient             *ent.Client
	enterpriseClient         *enterprise_ent.Client
	globalReferenceRepo      PluginGlobalReferenceRepository
	marketplaceUrl           string
	marketplaceEnabled       bool
	pluginAggregationUsecase PluginAggregationUsecase
}

// UploadPluginPackage implements PluginInstallUsecase.
func (u *pluginInstallUsecase) UploadPluginPackage(ctx context.Context, tenantID string, packageData []byte) (*types.PluginUploadResponse, error) {
	result, err := u.daemonClient.Plugins().UploadPackage(ctx, tenantID, packageData)
	if err != nil {
		return nil, err
	}
	return &result.Data, nil
}

func (u *pluginInstallUsecase) preparePluginPackage(ctx context.Context, tenantID string, pluginUniqueIdentifier string) error {
	shouldUpload := false
	if _, err := u.daemonClient.Plugins().DecodePluginFromIdentifier(ctx, tenantID, pluginUniqueIdentifier); err != nil {
		// uncomment this when plugin daemon properly returns not found error
		// if !daemonclientErrors.IsNotFound(err) {
		// 	return err
		// }
		shouldUpload = true
	}

	if _, err := u.daemonClient.Plugins().GetPluginManifest(ctx, tenantID, pluginUniqueIdentifier); err != nil {
		// if !daemonclientErrors.IsNotFound(err) {
		// 	return err
		// }
		shouldUpload = true
	}
	if !shouldUpload {
		return nil
	}
	if err := u.ensureMarketplaceAvailable(pluginUniqueIdentifier); err != nil {
		return err
	}
	// upload if error is "not found"
	url := fmt.Sprintf("%s/api/v1/plugins/download?unique_identifier=%s", u.marketplaceUrl, pluginUniqueIdentifier)
	pkgData, err := httpx.New().Get(url).Context(ctx).Bytes()
	if err != nil {
		return err
	}
	_, err = u.daemonClient.Plugins().UploadPackage(ctx, tenantID, pkgData)
	if err != nil {
		return err
	}
	return nil
}

func (u *pluginInstallUsecase) ensureMarketplaceAvailable(pluginUniqueIdentifier string) error {
	if !u.marketplaceEnabled {
		return NewMarketplaceDisabledError(pluginUniqueIdentifier)
	}
	return nil
}

func InstallLockKey(pluginUniqueIdentifier string) string {
	return fmt.Sprintf("plugin_manager:install_plugin:%s", pluginUniqueIdentifier)
}

// NOTE: this method is not exclusive, callers are responsible for locking
func (u *pluginInstallUsecase) InstallPluginToTenant(ctx context.Context, tenantID string, pluginUniqueIdentifier string, source types.PluginSource) (string, error) {
	metas := []map[string]any{{
		"plugin_unique_identifier": pluginUniqueIdentifier,
	}}
	if err := u.preparePluginPackage(ctx, tenantID, pluginUniqueIdentifier); err != nil {
		return "", err
	}
	resp, err := u.daemonClient.Plugins().InstallFromIdentifier(
		ctx,
		tenantID,
		pluginUniqueIdentifier,
		source,
		metas,
	)
	if err != nil {
		return "", err
	}
	return resp.Data.TaskId, nil
}

// NOTE: this method is not exclusive, callers are responsible for locking
func (u *pluginInstallUsecase) UpgradePluginForTenant(ctx context.Context, tenantID string, originalPluginUniqueIdentifier string, pluginUniqueIdentifier string, source types.PluginSource) (string, error) {
	if err := u.preparePluginPackage(ctx, tenantID, pluginUniqueIdentifier); err != nil {
		return "", err
	}

	resp, err := u.daemonClient.Plugins().UpgradeFromIdentifier(
		ctx,
		tenantID,
		originalPluginUniqueIdentifier,
		pluginUniqueIdentifier,
		source,
		map[string]any{
			"plugin_unique_identifier": pluginUniqueIdentifier,
		},
	)
	if err != nil {
		return "", err
	}
	return resp.Data.TaskId, nil
}

func (u *pluginInstallUsecase) UninstallPluginFromTenant(ctx context.Context, tenantID string, pluginUniqueIdentifier string) error {
	pluginInstllation, err := u.pluginClient.PluginInstallations.Query().Where(
		plugininstallations.TenantID(uuid.MustParse(tenantID)),
		plugininstallations.PluginUniqueIdentifier(pluginUniqueIdentifier)).
		First(ctx)
	if err != nil {
		if data.IsNotFound(err) {
			return nil
		}
		return err
	}
	_, err = u.daemonClient.Plugins().Uninstall(ctx, tenantID, pluginInstllation.ID.String())
	if err != nil {
		return err
	}
	return nil
}

func (u *pluginInstallUsecase) ReinstallPlugin(ctx context.Context, pluginUniqueIdentifier string) error {
	globalReference, err := u.globalReferenceRepo.GetOrCreate(ctx, pluginUniqueIdentifier)
	if err != nil {
		return err
	}
	if err := u.preparePluginPackage(ctx, globalReference.GlobalTenantId, pluginUniqueIdentifier); err != nil {
		return err
	}
	stream, err := u.daemonClient.Plugins().Reinstall(ctx, pluginUniqueIdentifier)
	if err != nil {
		return err
	}
	firstEvent, err := stream.ReadEvent()
	if err != nil {
		return err
	}
	if firstEvent.Event == "error" {
		return fmt.Errorf("failed to reinstall plugin: %s", firstEvent.Data)
	}
	stream.Close()
	return nil
}

func (u *pluginInstallUsecase) UninstallAllPluginsForTenant(ctx context.Context, tenantID string) error {
	installations, err := u.pluginClient.PluginInstallations.Query().Where(plugininstallations.TenantID(uuid.MustParse(tenantID))).All(ctx)
	if err != nil {
		return err
	}
	var errs []error
	for _, installation := range installations {
		err = u.UninstallPluginFromTenant(ctx, tenantID, installation.PluginUniqueIdentifier)
		if err != nil {
			errs = append(errs, err)
		}
	}
	if len(errs) > 0 {
		return errors.Join(errs...)
	}
	return nil
}

func (u *pluginInstallUsecase) InstalledTenantsForPlugin(ctx context.Context, pluginID string) (map[string]InstalledPluginRef, error) {
	rows, err := u.pluginClient.PluginInstallations.Query().
		Where(plugininstallations.PluginID(pluginID)).
		All(ctx)
	if err != nil {
		return nil, err
	}
	refs := make(map[string]InstalledPluginRef, len(rows))
	for _, row := range rows {
		refs[row.TenantID.String()] = InstalledPluginRef{
			PluginUniqueIdentifier: row.PluginUniqueIdentifier,
			Source:                 row.Source,
		}
	}
	return refs, nil
}

func (u *pluginInstallUsecase) UninstallPlugin(ctx context.Context, pluginUniqueIdentifier string) error {
	aggregate, err := u.pluginAggregationUsecase.GetPluginAggregation(ctx, pluginUniqueIdentifier)
	if err != nil {
		return err
	}
	installations := []*Installation{}
	globalReference, _ := u.globalReferenceRepo.Get(ctx, pluginUniqueIdentifier)

	for _, installation := range aggregate.Installations {
		if globalReference != nil && installation.TenantId == globalReference.GlobalTenantId {
			continue
		}
		installations = append(installations, installation)
	}
	for _, installation := range installations {
		err = u.UninstallPluginFromTenant(ctx, installation.TenantId, pluginUniqueIdentifier)
		if err != nil {
			return err
		}
	}

	if globalReference != nil {
		err = u.UninstallPluginFromTenant(ctx, globalReference.GlobalTenantId, pluginUniqueIdentifier)
		if err != nil {
			return err
		}
		err = u.globalReferenceRepo.Delete(ctx, pluginUniqueIdentifier)
		if err != nil {
			return err
		}
	}
	return nil
}

func NewPluginInstallUsecase(daemonClient *daemonclient.DaemonClientset,
	pluginClient data.PluginClient,
	enterpriseClient data.EnterpriseClient,
	globalReferenceRepo PluginGlobalReferenceRepository,
	marketplace *common.MarketplaceConfigs,
	pluginAggregationUsecase PluginAggregationUsecase,
) (PluginInstallUsecase, error) {
	return &pluginInstallUsecase{
		daemonClient:             daemonClient,
		pluginClient:             pluginClient,
		enterpriseClient:         enterpriseClient,
		globalReferenceRepo:      globalReferenceRepo,
		marketplaceUrl:           marketplace.Url,
		marketplaceEnabled:       marketplace.Enabled,
		pluginAggregationUsecase: pluginAggregationUsecase,
	}, nil
}
