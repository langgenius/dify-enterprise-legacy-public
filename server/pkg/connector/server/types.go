package server

import (
	"fmt"
	"mime/multipart"
	"strconv"
	"strings"

	"github.com/langgenius/dify-enterprise/pkg/connector/errors"
	"github.com/langgenius/dify-enterprise/pkg/plugin"
)

type RunnerInstance struct {
	ID           string
	Name         string
	Endpoint     string
	ResourceName string
	Status       *RunnerStatus
	LatestVer    int
}

type RunnerStatus struct {
	State string
}

type RunnerInstanceList struct {
	Items []*RunnerInstance
}

type LaunchStage string

type LaunchState string

const (
	LaunchStageHealthz LaunchStage = "healthz"
	LaunchStageStart   LaunchStage = "start"
	LaunchStageBuild   LaunchStage = "build"
	LaunchStageRun     LaunchStage = "run"
	LaunchStageEnd     LaunchStage = "end"

	LaunchStateSuccess LaunchState = "success"
	LaunchStateRunning LaunchState = "running"
	LaunchStateFailed  LaunchState = "failed"
)

type LaunchResponse struct {
	Stage   LaunchStage
	Obj     string
	State   LaunchState
	Message string
}

type buildHandlerReq struct {
	Plg        *plugin.PluginPackageDescripter
	ContextTar *multipart.FileHeader
	Verified   bool
	Author     string
}

type RunnerInstanceV2 struct {
	ID       string
	Name     string
	Versions []RunnerVersion
}

type RunnerVersion struct {
	Ver          int
	Endpoint     string
	ResourceName string
	Status       *RunnerStatus
}

func (r *RunnerInstanceV2) Latest() *RunnerInstance {
	if len(r.Versions) == 0 {
		return nil
	}

	tmp := 0
	resIndex := 0
	for k, v := range r.Versions {
		if v.Ver > tmp {
			tmp = v.Ver
			resIndex = k
		}
	}

	return &RunnerInstance{
		ID:           r.ID,
		Name:         r.Name,
		Endpoint:     r.Versions[resIndex].Endpoint,
		ResourceName: r.Versions[resIndex].ResourceName,
		Status:       r.Versions[resIndex].Status,
		LatestVer:    r.Versions[resIndex].Ver,
	}
}

func ParseVersionFromName(pluginName string) (id string, ver int, err error) {
	ss := strings.Split(pluginName, "--")
	if len(ss) == 1 {
		return ss[0], 1, nil
	}
	if len(ss) == 2 {
		v, err := strconv.Atoi(ss[1])
		if err != nil {
			return "", 0, err
		}
		return ss[0], v, nil
	}
	return "", 0, errors.ErrInvalidIdentity
}

func PluginNameWithVersion(id string, ver int) string {
	return fmt.Sprintf("%s--%d", id, ver)
}

type PluginMetadata struct {
	PluginUniqueIdentifier string `json:"plugin_unique_identifier"`
}
