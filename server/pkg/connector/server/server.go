package server

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/langgenius/dify-enterprise/pkg/clusterid"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"

	"github.com/langgenius/dify-cloud-kit/oss"
	"github.com/langgenius/dify-cloud-kit/oss/factory"
	"github.com/langgenius/dify-enterprise/pkg/apis/common"
	config "github.com/langgenius/dify-enterprise/pkg/apis/connector-conf/v1"
	genConfig "github.com/langgenius/dify-enterprise/pkg/apis/generator/v1"
	plugincrdv1 "github.com/langgenius/dify-enterprise/pkg/apis/plugincrd/v1"
	pluginClient "github.com/langgenius/dify-enterprise/pkg/client/clientset/versioned"
	"github.com/langgenius/dify-enterprise/pkg/connector/data"
	connectorDR "github.com/langgenius/dify-enterprise/pkg/connector/dr"
	"github.com/langgenius/dify-enterprise/pkg/connector/injection"
	commonData "github.com/langgenius/dify-enterprise/pkg/data"
	plugin_ent "github.com/langgenius/dify-enterprise/pkg/data/plugin_daemon/ent"
	"github.com/langgenius/dify-enterprise/pkg/generator"
	"github.com/langgenius/dify-enterprise/pkg/kube/informers"
	"github.com/langgenius/dify-enterprise/pkg/plugin"
	"github.com/langgenius/dify-enterprise/pkg/plugin/dr"
	plugincrd "github.com/langgenius/dify-enterprise/pkg/plugincrd"
	"github.com/langgenius/dify-enterprise/pkg/util/k8senv"
)

var (
	gen               *generator.Generator
	dpClient          *pluginClient.Clientset
	kubeClient        *kubernetes.Clientset
	ossTool           oss.OSS
	pluginWatcher     *plugincrd.PluginWatcher
	plugincrdInformer informers.GenericInformer[*plugincrdv1.DifyPlugin]
)

func setupPluginWatcher(ctx context.Context, config *config.Bootstrap, k8sConfig *rest.Config) (<-chan error, error) {
	var err error
	plugincrdInformer, err = informers.NewGenericInformer[*plugincrdv1.DifyPlugin](ctx, &informers.GenericInformerConfig{
		GroupVersionResource: informers.GVRDifyPlugin(),
		Namespace:            config.Namespace,
		ResyncPeriod:         time.Hour,
	}, k8sConfig)
	if err != nil {
		return nil, err
	}
	err = plugincrdInformer.Start(ctx)
	if err != nil {
		return nil, err
	}
	pluginWatcher = plugincrd.NewPluginWatcher(plugincrdInformer)
	watcherErrCh := make(chan error, 1)
	go func() {
		stopped := make(chan struct{})
		pluginWatcher.Start(ctx, stopped)
		select {
		case <-ctx.Done():
			return
		case <-stopped:
		}
		if ctx.Err() != nil {
			return
		}
		watcherErrCh <- fmt.Errorf("plugin watcher stopped unexpectedly")
	}()
	return watcherErrCh, nil
}

func Run(ctx context.Context, cfg *config.Bootstrap, generatorConfig *genConfig.GeneratorBootstrap, logger *slog.Logger) error {
	logger.Info("starting plugin-connector")

	if err := validateBuilderConfig(cfg); err != nil {
		return err
	}

	drEnabled := cfg.GetPluginDr().GetEnabled()
	if err := initDataClients(cfg, drEnabled); err != nil {
		return fmt.Errorf("init data clients: %w", err)
	}

	if err := initEnterprise(cfg, logger); err != nil {
		return fmt.Errorf("init enterprise features: %w", err)
	}

	drEntClient, err := initDR(cfg, logger, drEnabled)
	if err != nil {
		return fmt.Errorf("init DR: %w", err)
	}

	watcherErrCh, err := Init(ctx, cfg, generatorConfig)
	if err != nil {
		return fmt.Errorf("init connector: %w", err)
	}

	applyPodInjections(ctx, cfg, logger)

	if err := startDRReconciler(ctx, cfg, logger, drEnabled, drEntClient); err != nil {
		return fmt.Errorf("start DR reconciler: %w", err)
	}

	httpErrCh := server(cfg)
	logger.Info("plugin-connector started")
	select {
	case <-ctx.Done():
		logger.Info("plugin-connector stopping", "reason", ctx.Err())
		return nil
	case err := <-watcherErrCh:
		return fmt.Errorf("plugin watcher: %w", err)
	case err := <-httpErrCh:
		if err != nil {
			return err
		}
		return fmt.Errorf("http server stopped unexpectedly")
	}
}

func initDataClients(cfg *config.Bootstrap, drEnabled bool) error {
	ru, err := data.NewEntClient(cfg.Data, drEnabled)
	if err != nil {
		return err
	}
	data.RulesClient = ru
	return nil
}

func initEnterprise(cfg *config.Bootstrap, logger *slog.Logger) error {
	if cfg.Data.EnterpriseDb == nil {
		logger.Info("enterprise features are disabled")
		return nil
	}

	dataSource, err := common.ConfigFromDbInstance(cfg.Data.DbInstance, cfg.Data.EnterpriseDb)
	if err != nil {
		return err
	}
	enterpriseClient, err := commonData.NewEnterpriseClient(dataSource)
	if err != nil {
		return err
	}
	data.PluginConfigRepo = plugin.NewPluginInstanceConfigRepository(
		enterpriseClient,
	)
	return nil
}

func initDR(cfg *config.Bootstrap, logger *slog.Logger, drEnabled bool) (*plugin_ent.Client, error) {
	if !drEnabled {
		logger.Info("plugin DR disabled")
		return nil, nil
	}

	pluginDataSource, err := common.ConfigFromDbInstance(cfg.Data.DbInstance, cfg.Data.PluginDb)
	if err != nil {
		return nil, err
	}
	pluginClient, err := commonData.NewPluginClient(pluginDataSource)
	if err != nil {
		return nil, err
	}
	drEntClient := (*plugin_ent.Client)(pluginClient)
	dr.RegisterHooks(drEntClient)
	data.DRCoordinator = dr.NewCoordinator(
		dr.NewDesiredStateRepo(drEntClient),
		dr.NewDesiredConfigRepo(drEntClient),
		dr.NewInstanceSeqRepo(drEntClient),
		logger,
		drEnabled,
	)
	logger.Info("plugin DR coordinator initialized")
	return drEntClient, nil
}

func applyPodInjections(ctx context.Context, cfg *config.Bootstrap, logger *slog.Logger) {
	plugins, err := plugincrdInformer.List()
	if err != nil {
		logger.Error("apply pod injections: list DifyPlugins", "error", err)
		return
	}
	patched, err := injection.ApplyToPlugins(ctx, dpClient, plugins, injection.FromConf(cfg))
	if patched > 0 {
		logger.Info("apply pod injections: rollout scheduled for existing plugins", "patched", patched)
	}
	if err != nil {
		logger.Error("apply custom CA: some plugins were not updated", "patched", patched, "error", err)
	}
}

func startDRReconciler(
	ctx context.Context,
	cfg *config.Bootstrap,
	logger *slog.Logger,
	drEnabled bool,
	drEntClient *plugin_ent.Client,
) error {
	// Start DR reconciler after Init (dpClient and plugincrdInformer are now ready).
	if !drEnabled || drEntClient == nil {
		return nil
	}

	_, clusterID, err := clusterid.ClusterID()
	if err != nil {
		return err
	}
	reconciler := connectorDR.NewReconciler(
		cfg,
		clusterID,
		dpClient,
		plugincrdInformer,
		dr.NewDesiredStateRepo(drEntClient),
		dr.NewDesiredConfigRepo(drEntClient),
		dr.NewClusterObservedRepo(drEntClient),
		dr.NewClusterHeartbeatRepo(drEntClient),
		dr.NewInstanceSeqRepo(drEntClient),
		logger,
	)
	go reconciler.Start(ctx)
	logger.Info("plugin DR reconciler started", "cluster_id", clusterID)
	return nil
}

func Init(ctx context.Context, conf *config.Bootstrap, generatorConfig *genConfig.GeneratorBootstrap) (<-chan error, error) {
	var err error
	gen = generator.NewGenerator(generatorConfig.Generator)
	k8sConfig, err := k8senv.K8sConfig()
	if err != nil {
		return nil, err
	}
	dpClient, err = pluginClient.NewForConfig(k8sConfig)
	if err != nil {
		return nil, err
	}
	kubeClient, err = kubernetes.NewForConfig(k8sConfig)
	if err != nil {
		return nil, err
	}
	watcherErrCh, err := setupPluginWatcher(ctx, conf, k8sConfig)
	if err != nil {
		return nil, err
	}

	ossTool, err = factory.Load("s3", oss.OSSArgs{
		S3: &oss.S3{
			Endpoint:     conf.Storage.LocalS3.Endpoint,
			UsePathStyle: true,
			AccessKey:    conf.Storage.LocalS3.AccessKey,
			SecretKey:    conf.Storage.LocalS3.SecretKey,
			Region:       conf.Storage.LocalS3.Region,
			Bucket:       conf.Storage.LocalS3.Bucket,
			UseAws:       conf.Storage.LocalS3.UseAws,
			UseIamRole:   conf.Storage.LocalS3.UseIam,
		},
	})
	if err != nil {
		return nil, err
	}

	return watcherErrCh, nil
}
