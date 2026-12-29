package data

import (
	"fmt"
	"log/slog"

	conf "github.com/langgenius/dify-enterprise/pkg/apis/audit-conf/v1"
	"github.com/langgenius/dify-enterprise/pkg/apis/common"
	"github.com/langgenius/dify-enterprise/pkg/data"
	audit_ent "github.com/langgenius/dify-enterprise/pkg/data/audit/ent"
	dify_ent "github.com/langgenius/dify-enterprise/pkg/data/dify/ent"
	enterprise_ent "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/migration"

	"github.com/google/wire"

	"github.com/langgenius/dify-cloud-kit/oss"
	"github.com/langgenius/dify-cloud-kit/oss/factory"

	_ "github.com/lib/pq"
)

var _ common.DataSource = &common.PostgresDataSource{}

// ProviderSet is data providers.
var ProviderSet = wire.NewSet(
	NewData,
	NewAuditOtelEmitter,
	NewAuditLogRepo,
	NewAuditLogOSSRepo,
	NewSysConfigRepo,
	NewResourceLookupRepo,
	NewDifyRepo,
	NewEnterpriseRepo,
)

// Data .
type Data struct {
	client           *audit_ent.Client
	difyClient       *dify_ent.Client
	enterpriseClient *enterprise_ent.Client
	ossStore         oss.OSS
}

// NewData .
func NewData(c *conf.Data, logger *slog.Logger) (*Data, func(), error) {
	auditDataSource, err := common.ConfigFromDbInstance(c.DbInstance, c.AuditDb)
	if err != nil {
		return nil, nil, err
	}

	difyDataSource, err := common.ConfigFromDbInstance(c.DbInstance, c.DifyDb)
	if err != nil {
		return nil, nil, err
	}

	enterpriseDataSource, err := common.ConfigFromDbInstance(c.DbInstance, c.EnterpriseDb)
	if err != nil {
		return nil, nil, err
	}

	if err := migration.Startup(migration.OpenAudit, c.GetDbInstance().GetEngine(), auditDataSource, migration.AutoMigrateEnabled(c.AutoMigrate)); err != nil {
		return nil, nil, fmt.Errorf("audit database startup check: %w", err)
	}

	auditClient, err := data.NewAuditClient(auditDataSource)
	if err != nil {
		return nil, nil, err
	}
	difyClient, err := data.NewDifyClient(difyDataSource)
	if err != nil {
		return nil, nil, err
	}
	enterpriseClient, err := data.NewEnterpriseClient(enterpriseDataSource)
	if err != nil {
		return nil, nil, err
	}

	ossStore, err := getOSS(c)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to initialize OSS: %w", err)
	}

	ret := &Data{
		client:           auditClient,
		difyClient:       difyClient,
		enterpriseClient: enterpriseClient,
		ossStore:         ossStore,
	}

	cleanup := func() {
		ret.client.Close()
		ret.difyClient.Close()
		ret.enterpriseClient.Close()
	}

	return ret, cleanup, nil
}

func getOSS(c *conf.Data) (oss.OSS, error) {
	ossType := c.Oss.StorageType
	if ossType == "" {
		return nil, fmt.Errorf("oss type cannot be empty")
	}

	store, err := factory.Load(ossType, oss.OSSArgs{
		S3: &oss.S3{
			Region:       c.Oss.S3Region,
			AccessKey:    c.Oss.S3AccessKey,
			SecretKey:    c.Oss.S3SecretKey,
			Bucket:       c.Oss.StorageBucketName,
			Endpoint:     c.Oss.S3Endpoint,
			UseAws:       c.Oss.UseAwsS3,
			UseIamRole:   c.Oss.S3UseAwsManagedIam,
			UsePathStyle: c.Oss.S3UsePathStyle,
		},
		Local: &oss.Local{
			Path: c.Oss.StorageLocalPath,
		},
		AzureBlob: &oss.AzureBlob{
			ConnectionString:   c.Oss.AzureBlobStorageConnectionString,
			ContainerName:      c.Oss.AzureBlobContainerName,
			UseManagedIdentity: c.Oss.AzureBlobStorageUseManagedIdentity,
			ServiceURL:         c.Oss.AzureBlobAccountUrl,
		},
		AliyunOSS: &oss.AliyunOSS{
			Region:      c.Oss.AliyunOssRegion,
			Endpoint:    c.Oss.AliyunOssEndpoint,
			AccessKey:   c.Oss.AliyunOssAccessKey,
			SecretKey:   c.Oss.AliyunOssSecretKey,
			AuthVersion: c.Oss.AliyunOssAuthVersion,
			Path:        c.Oss.AliyunOssPath,
			Bucket:      c.Oss.StorageBucketName,
		},

		TencentCOS: &oss.TencentCOS{
			Region:    c.Oss.TencentCosRegion,
			SecretID:  c.Oss.TencentCosSecretId,
			SecretKey: c.Oss.TencentCosSecretKey,
			Bucket:    c.Oss.StorageBucketName,
		},

		GoogleCloudStorage: &oss.GoogleCloudStorage{
			Bucket:         c.Oss.StorageBucketName,
			CredentialsB64: c.Oss.GoogleStorageServiceAccountJsonBase64,
		},

		HuaweiOBS: &oss.HuaweiOBS{
			Bucket:    c.Oss.StorageBucketName,
			AccessKey: c.Oss.HuaweiObsAccessKey,
			SecretKey: c.Oss.HuaweiObsSecretKey,
			Server:    c.Oss.HuaweiObsServer,
		},

		VolcengineTOS: &oss.VolcengineTOS{
			Region:    c.Oss.VolcengineTosRegion,
			Endpoint:  c.Oss.VolcengineTosEndpoint,
			AccessKey: c.Oss.VolcengineTosAccessKey,
			SecretKey: c.Oss.VolcengineTosSecretKey,
			Bucket:    c.Oss.StorageBucketName,
		},
	})

	if err != nil {
		return nil, fmt.Errorf("failed to load OSS store: %w", err)
	}

	slog.Info("OSS store initialized", "type", store.Type())

	return store, nil
}
