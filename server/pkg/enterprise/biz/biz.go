package biz

import (
	"github.com/google/wire"
	conf "github.com/langgenius/dify-enterprise/pkg/apis/enterprise-conf/v1"
	auditevents "github.com/langgenius/dify-enterprise/pkg/audit/events"
	"github.com/langgenius/dify-enterprise/pkg/auth"
	"github.com/langgenius/dify-enterprise/pkg/membersync"
)

// NewAuditEmitter creates the enterprise-side audit producer. The MQ broker
// shares the main data.redis instance, so we hand the producer the same
// Redis config the rest of the service uses. shard_count stays on
// Server.Enterprise because it is a producer/consumer protocol parameter,
// not a property of the broker.
func NewAuditEmitter(c *conf.Server, d *conf.Data) (*auditevents.AuditEmitter, error) {
	return auditevents.NewAuditEmitter(d.GetRedis(), int(c.Enterprise.AuditMqShardCount))
}

// ProviderSet is biz providers.
var ProviderSet = wire.NewSet(
	NewAuditEmitter,
	auth.NewRedisSessionStore,
	NewRedisStateNonceStore,
	wire.Bind(new(StateNonceStore), new(*RedisStateNonceStore)),
	NewTelemetryUsecase,
	NewPasswordPolicyUsecase,
	NewUserUsecase,
	NewWorkspaceUsecase,
	NewMemberUsecase,
	NewSSOUsecase,
	NewSysConfigUsecase,
	NewLicenseUsecase,
	NewSecretKeyUsecase,
	NewAdminMemberUsecase,
	NewAdminWorkspaceUsecase,
	NewAdminWorkspaceMemberUsecase,
	NewAdminGroupUsecase,
	NewAdminGroupMemberUsecase,
	NewAdminAppUsecase,
	NewBrandingUsecase,
	NewMFAUsecase,
	NewWebAppUsecase,
	NewSCIMUsecase,
	NewSCIMUserUsecase,
	NewSCIMGroupUsecase,
	NewPluginUsecase,
	NewDefaultWorkspaceUsecase,
	NewAccountFilterStagingCleanupUsecase,
	NewSSOTokenManagerProvider,
	NewMCPIdentityVerifier,
	membersync.ProviderSet,
)
