package server

import (
	"sort"
	"strings"

	config "github.com/langgenius/dify-enterprise/pkg/apis/connector-conf/v1"
	plugincrdv1 "github.com/langgenius/dify-enterprise/pkg/apis/plugincrd/v1"
	"github.com/langgenius/dify-enterprise/pkg/plugin"
)

type builderStrategy struct {
	skipBuild   bool
	imagePrefix func(*config.Bootstrap) string
	spec        func(*plugin.PluginPackageDescripter, *config.Bootstrap) *plugincrdv1.Builder
}

func knownBuilders() string {
	names := make([]string, 0, len(builderStrategies))
	for name := range builderStrategies {
		names = append(names, name)
	}
	sort.Strings(names)
	return strings.Join(names, ", ")
}

var builderStrategies = map[string]builderStrategy{
	plugincrdv1.BuilderKaniko: {
		imagePrefix: func(c *config.Bootstrap) string { return c.Builder.GetKaniko().GetImagePrefix() },
		spec: func(p *plugin.PluginPackageDescripter, c *config.Bootstrap) *plugincrdv1.Builder {
			b := kanikoComplete(p, c)
			return &b
		},
	},
	plugincrdv1.BuilderGithub: {
		imagePrefix: func(c *config.Bootstrap) string { return c.Builder.GetGithub().GetImagePrefix() },
		spec: func(p *plugin.PluginPackageDescripter, c *config.Bootstrap) *plugincrdv1.Builder {
			b := githubComplete(p, c)
			return &b
		},
	},
	plugincrdv1.BuilderNone: {
		skipBuild:   true,
		imagePrefix: func(c *config.Bootstrap) string { return c.Builder.GetNone().GetImagePrefix() },
	},
}
