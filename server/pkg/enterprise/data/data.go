package data

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/google/wire"

	"github.com/langgenius/dify-enterprise/pkg/apis/common"
	conf "github.com/langgenius/dify-enterprise/pkg/apis/enterprise-conf/v1"
	"github.com/langgenius/dify-enterprise/pkg/data"
	dify_ent "github.com/langgenius/dify-enterprise/pkg/data/dify/ent"
	enterprisebootstrap "github.com/langgenius/dify-enterprise/pkg/data/enterprise/bootstrap"
	enterprise_ent "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/migration"
)

var ProviderSet = wire.NewSet(
	NewEnterpriseEntClient,
	NewDifyEntClient,
	NewDriver,
	NewData,
	NewPasswordPolicyRepo,
	NewTelemetryRepo,
	NewUserRepo,
	NewSSORepo,
	NewLicenseRepo,
	NewSecretKeyRepo,
	NewAdminMemberRepo,
	NewAdminWorkspaceRepo,
	NewAdminWorkspaceMemberRepo,
	NewAdminGroupRepo,
	NewAdminGroupMemberRepo,
	NewTOTPRepo,
	NewBackupCodeRepo,
	NewUserMFASettingRepo,
	NewMemberGroupRepo,
	NewMemberGroupClosureRepo,
	NewMemberGroupJoinRepo,
	NewWebAppACLRepo,
	NewWebAppSettingRepo,
	NewProviderRepo,
	NewDifyAppRepo,
	NewDifyAppModelConfigRepo,
	NewSSOUserTokenRepo,
	NewWebAppSSOUserTokenRepo,
)

type Data struct {
	enterpriseClient *enterprise_ent.Client
	difyClient       *dify_ent.Client
	Driver           common.DBDriver
}

func NewEnterpriseEntClient(c *conf.Data) (data.EnterpriseClient, func(), error) {
	enterpriseDataSource, err := common.ConfigFromDbInstance(c.DbInstance, c.EnterpriseDb)
	if err != nil {
		return nil, nil, err
	}
	if err := migration.Startup(migration.Open, c.GetDbInstance().GetEngine(), enterpriseDataSource, migration.AutoMigrateEnabled(c.AutoMigrate)); err != nil {
		return nil, nil, fmt.Errorf("Enterprise database startup check: %w", err)
	}
	ret, err := data.NewEnterpriseClient(enterpriseDataSource)
	if err != nil {
		return nil, nil, err
	}
	client := (*enterprise_ent.Client)(ret)
	if err := enterprisebootstrap.Ensure(context.Background(), client); err != nil {
		_ = client.Close()
		return nil, nil, err
	}
	return ret, func() { _ = client.Close() }, nil
}

func NewDifyEntClient(c *conf.Data) (data.DifyClient, func(), error) {
	difyDataSource, err := common.ConfigFromDbInstance(c.DbInstance, c.DifyDb)
	if err != nil {
		return nil, nil, err
	}
	ret, err := data.NewDifyClient(difyDataSource)
	if err != nil {
		return nil, nil, err
	}
	if err := ensureDifyTables((*dify_ent.Client)(ret)); err != nil {
		return nil, nil, err
	}
	return ret, func() {
		(*dify_ent.Client)(ret).Close()
	}, nil
}

func NewData(enterpriseClient data.EnterpriseClient, difyClient data.DifyClient, driver common.DBDriver, logger *slog.Logger) (*Data, error) {
	ret := &Data{
		enterpriseClient: enterpriseClient,
		difyClient:       difyClient,
		Driver:           driver,
	}

	return ret, nil
}

func (d *Data) EnterpriseClient() *enterprise_ent.Client {
	return d.enterpriseClient
}

func (d *Data) DifyClient() data.DifyClient {
	return d.difyClient
}

func NewDriver(c *conf.Data) common.DBDriver {
	if c == nil || c.DbInstance == nil {
		return common.EnginePostgres
	}
	switch c.DbInstance.Engine {
	case string(common.EngineMySQL):
		return common.EngineMySQL
	case string(common.EngineTiDB):
		return common.EngineTiDB
	default:
		return common.EnginePostgres
	}
}
