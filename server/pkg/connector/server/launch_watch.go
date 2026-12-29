package server

import (
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	config "github.com/langgenius/dify-enterprise/pkg/apis/connector-conf/v1"
	plugincrdv1 "github.com/langgenius/dify-enterprise/pkg/apis/plugincrd/v1"
	"github.com/langgenius/dify-enterprise/pkg/connector/errors"
	plugincrd "github.com/langgenius/dify-enterprise/pkg/plugincrd"
)

func watchLaunch(c *gin.Context, conf *config.Bootstrap, dp *plugincrdv1.DifyPlugin, drInstanceName string, lch chan LaunchResponse) error {
	state := newLaunchWatchState()
	pluginWatcher.Watch(newLaunchObservation(conf, dp, drInstanceName, lch, state))

	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			sendLaunchResponse(lch, LaunchStageHealthz, "", LaunchStateRunning, "healthz")
		case <-c.Request.Context().Done():
			state.cancelled = true
			if !state.success {
				// there could be multiple instances created under some extream cases
				// when TTL of lock in plugin daemon is shorter than the duration of building a plugin
				// in this case we just keep both instances to ensure plugin is always accessible
				slog.Warn(
					"client closed the connection, installation stopped",
					"instance_name", dp.Name,
				)
				return errors.ErrCtxCanceled
			}
		case <-state.watchFinish:
			if state.success {
				sendLaunchResponse(lch, LaunchStageEnd, "", LaunchStateSuccess, "")
				return nil
			}

			sendLaunchResponse(lch, LaunchStageEnd, "", LaunchStateFailed, "plugin installation failed")
			return fmt.Errorf("plugin %s installation failed", dp.Name)
		}
	}
}

func newLaunchObservation(conf *config.Bootstrap, dp *plugincrdv1.DifyPlugin, drInstanceName string, lch chan LaunchResponse, state *launchWatchState) *plugincrd.Observation {
	return &plugincrd.Observation{
		Name:      dp.Name,
		Namespace: dp.Namespace,
		ExpireAt:  time.Now().Add(time.Duration(conf.Server.MaxWaitSeconds) * time.Second),
		Terminated: func() bool {
			return state.success || state.failed || state.cancelled
		},
		OnBuildFail: func(dpn *plugincrdv1.DifyPlugin) {
			sendLaunchResponse(lch, LaunchStageRun, dpn.Name, LaunchStateFailed, fmt.Sprintf("plugin %s build failed", dpn.Name))
			markDRFailedOnce(drInstanceName, &state.drTerminalOnce, "DR mark failed error")
			state.markFailed()
		},
		OnBuildComplete: func(dpn *plugincrdv1.DifyPlugin) {
			sendLaunchResponse(lch, LaunchStageBuild, dpn.Name, LaunchStateSuccess, fmt.Sprintf("plugin %s build success", dpn.Name))
			setDRImageRefOnce(
				drInstanceName,
				&state.drTerminalOnce,
				dpn,
				"DR: build complete but no image ref, marking failed",
				"DR mark failed (no image ref) error",
			)
		},
		OnTimeout: func() {
			sendLaunchResponse(lch, LaunchStageEnd, "", LaunchStateFailed, "time limit exceeded")
			markDRFailedOnce(drInstanceName, &state.drTerminalOnce, "DR mark failed (timeout) error")
			state.markFailed()
		},
		OnRunning: func(dpn *plugincrdv1.DifyPlugin) {
			sendLaunchResponse(lch, LaunchStageRun, dpn.Name, LaunchStateRunning, fmt.Sprintf("plugin %s run unhealthy", dpn.Name))
		},
		OnRunningSuccess: func(dpn *plugincrdv1.DifyPlugin) {
			sendLaunchResponse(
				lch,
				LaunchStageRun,
				dpn.Name,
				LaunchStateSuccess,
				fmt.Sprintf("endpoint=%s,name=%s,id=%s", dpn.Status.Endpoint, dpn.Name, dpn.Name),
			)
			// For SkipBuild=true CRDs, OnBuildComplete never fires because the
			// state goes directly from Init to Running. Set image ref here as
			// a fallback so the DR reconciler can replicate to other clusters.
			setDRImageRefOnce(
				drInstanceName,
				&state.drTerminalOnce,
				dpn,
				"DR: running but no image ref, marking failed",
				"DR mark failed (no image ref at running) error",
			)
			state.markSuccess()
		},
		OnError: func(err error) {
			sendLaunchResponse(lch, LaunchStageRun, dp.Name, LaunchStateFailed, err.Error())
			markDRFailedOnce(drInstanceName, &state.drTerminalOnce, "DR mark failed (error) error")
			state.markFailed()
		},
	}
}

type launchWatchState struct {
	watchFinish chan struct{}
	failed      bool
	success     bool
	cancelled   bool

	// drTerminalOnce ensures only one of build-success / build-fail / timeout
	// writes the terminal DR state.
	drTerminalOnce sync.Once
	// watchCloseOnce protects watchFinish from being closed by multiple
	// callbacks (e.g. OnBuildFail + OnTimeout racing).
	watchCloseOnce sync.Once
}

func newLaunchWatchState() *launchWatchState {
	return &launchWatchState{
		watchFinish: make(chan struct{}),
	}
}

func (s *launchWatchState) markFailed() {
	s.failed = true
	s.watchCloseOnce.Do(func() { close(s.watchFinish) })
}

func (s *launchWatchState) markSuccess() {
	s.success = true
	s.watchCloseOnce.Do(func() { close(s.watchFinish) })
}
