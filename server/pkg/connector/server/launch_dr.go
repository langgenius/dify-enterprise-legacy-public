package server

import (
	"context"
	"log/slog"
	"sync"
	"time"

	config "github.com/langgenius/dify-enterprise/pkg/apis/connector-conf/v1"
	plugincrdv1 "github.com/langgenius/dify-enterprise/pkg/apis/plugincrd/v1"
	"github.com/langgenius/dify-enterprise/pkg/connector/data"
	"github.com/langgenius/dify-enterprise/pkg/connector/selector"
	"github.com/langgenius/dify-enterprise/pkg/plugin"
	dr "github.com/langgenius/dify-enterprise/pkg/plugin/dr"
)

func installDRInstance(ctx context.Context, plg *plugin.PluginPackageDescripter, conf *config.Bootstrap, lch chan LaunchResponse) (string, error) {
	if data.DRCoordinator == nil || !data.DRCoordinator.Enabled() {
		return "", nil
	}

	runnerMeta, err := selector.SelectBuilderAndRunner(ctx, plg, conf)
	if err != nil {
		sendLaunchResponse(lch, LaunchStageStart, "", LaunchStateFailed, "resolve runner/builder failed: "+err.Error())
		return "", err
	}

	result, err := data.DRCoordinator.Install(
		ctx,
		plg.ID,
		plg.PluginUniqueIdentifier,
		plg.DisplayName(),
		runnerMeta.Builder,
	)
	if err != nil {
		sendLaunchResponse(lch, LaunchStageStart, "", LaunchStateFailed, "DR install failed: "+err.Error())
		return "", err
	}
	if result == nil {
		return "", nil
	}

	slog.Info("DR install completed", "dr_instance_name", result.InstanceName)
	return result.InstanceName, nil
}

func syncInitialDRConfig(ctx context.Context, drInstanceName string, dp *plugincrdv1.DifyPlugin) {
	// Sync the CRD's env + resource config to DR desired_config so remote
	// clusters receive the correct global environment variables. The initial
	// Create() in coordinator.Install() stores an empty config; this fills
	// it with the values that were just placed into the CRD spec.
	if drInstanceName == "" || data.DRCoordinator == nil {
		return
	}

	replica := dp.Spec.Runner.K8sPod.Replica
	if replica <= 0 {
		replica = 1
	}
	if err := data.DRCoordinator.SyncConfig(
		ctx,
		drInstanceName,
		dr.EncodeEnvJSON(dp.Spec.Runner.K8sPod.Env),
		dr.EncodeResourceJSON(dp.Spec.Resources),
		replica,
	); err != nil {
		slog.Warn("failed to sync initial config to DR, will be corrected on restart",
			"error", err, "dr_instance", drInstanceName)
	}
}

func markDRFailedOnce(drInstanceName string, drTerminalOnce *sync.Once, warnMessage string) {
	if drInstanceName == "" || data.DRCoordinator == nil {
		return
	}

	drTerminalOnce.Do(func() {
		if err := data.DRCoordinator.MarkFailed(context.Background(), drInstanceName); err != nil {
			slog.Warn(warnMessage, "error", err, "dr_instance", drInstanceName)
		}
	})
}

func setDRImageRefOnce(
	drInstanceName string,
	drTerminalOnce *sync.Once,
	dpn *plugincrdv1.DifyPlugin,
	noImageWarnMessage string,
	markFailedWarnMessage string,
) {
	if drInstanceName == "" || data.DRCoordinator == nil {
		return
	}

	drTerminalOnce.Do(func() {
		imageRef := dpn.Spec.Runner.K8sPod.Image
		if imageRef == "" {
			slog.Warn(noImageWarnMessage, "dp_name", dpn.Name)
			if err := data.DRCoordinator.MarkFailed(context.Background(), drInstanceName); err != nil {
				slog.Warn(markFailedWarnMessage, "error", err, "dr_instance", drInstanceName)
			}
			return
		}
		go retrySetImageRef(data.DRCoordinator, drInstanceName, imageRef)
	})
}

// retrySetImageRef attempts to set the DR image ref with exponential backoff.
// Runs in a goroutine — fire-and-forget since drTerminalOnce already guarantees
// single execution. If all retries fail, the ERROR log serves as an alert;
// DeleteOrphanPending will eventually clean up rows with nil image_ref.
func retrySetImageRef(coordinator *dr.Coordinator, instanceName, imageRef string) {
	const maxRetries = 5
	delay := 2 * time.Second
	for attempt := 1; attempt <= maxRetries; attempt++ {
		if err := coordinator.SetImageRef(context.Background(), instanceName, imageRef); err != nil {
			slog.Warn("DR set image ref failed, will retry",
				"error", err, "dr_instance", instanceName,
				"attempt", attempt, "max_retries", maxRetries)
			if attempt < maxRetries {
				time.Sleep(delay)
				delay *= 2
				if delay > 30*time.Second {
					delay = 30 * time.Second
				}
			} else {
				slog.Error("DR set image ref failed after all retries",
					"error", err, "dr_instance", instanceName)
			}
			continue
		}
		return
	}
}
