package server

import (
	"fmt"
	"log/slog"

	"github.com/langgenius/dify-enterprise/pkg/plugincrd"

	"github.com/gin-gonic/gin"
	config "github.com/langgenius/dify-enterprise/pkg/apis/connector-conf/v1"
	plugincrdv1 "github.com/langgenius/dify-enterprise/pkg/apis/plugincrd/v1"
	"github.com/langgenius/dify-enterprise/pkg/plugin"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func listRunnerInstances(conf *config.Bootstrap) func(c *gin.Context) {
	return func(c *gin.Context) {
		pluginName := ""
		filename := c.Query("filename")
		if filename != "" {
			plg, err := plugin.ParseName(filename)
			if err != nil {
				c.JSON(400, gin.H{"error": err.Error()})
				return
			}
			pluginName = plg.ID
		}

		dpList, err := dpClient.EnterpriseV1().DifyPlugins(conf.Namespace).List(c, metav1.ListOptions{
			LabelSelector: fmt.Sprintf("%s=%s", plugincrd.LabelKeyPluginId, pluginName),
		})
		if err != nil {
			slog.Error("failed to list plugins", "error", err)
			return
		}

		res := &RunnerInstanceList{}
		var ins *RunnerInstance
		tmpVer := 0
		for _, v := range dpList.Items {
			if v.Status.State == plugincrdv1.PluginStateRunning {
				name, ver, err := ParseVersionFromName(v.Name)
				if err != nil {
					slog.Error("failed to parse version from name", "error", err)
					return
				}

				if ver > tmpVer {
					ins = &RunnerInstance{
						ID:       name,
						Name:     name,
						Endpoint: v.Status.Endpoint,
						Status: &RunnerStatus{
							State: string(v.Status.State),
						},
						ResourceName: "",
						LatestVer:    ver,
					}
				}
			}
		}
		if ins != nil {
			res.Items = append(res.Items, ins)
		}

		c.JSON(200, res)
	}
}
