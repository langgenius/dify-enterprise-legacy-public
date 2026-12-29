package selector

import (
	"context"
	"regexp"

	config "github.com/langgenius/dify-enterprise/pkg/apis/connector-conf/v1"
	"github.com/langgenius/dify-enterprise/pkg/connector/data"
	"github.com/langgenius/dify-enterprise/pkg/plugin"
)

type RunnerMeta struct {
	Builder string
	Runnner string
	Replica int
}

var (
	loadReplicaMap = map[string]int{
		"normal": 1,
		"busy":   3,
		"heavy":  5,
	}
)

func SelectBuilderAndRunner(ctx context.Context, plg *plugin.PluginPackageDescripter, conf *config.Bootstrap) (RunnerMeta, error) {
	defaultRunnerMeta := RunnerMeta{
		Builder: conf.Builder.BuilderName,
		Runnner: conf.Runner.RunnerName,
		Replica: 1,
	}
	rules, err := data.RulesClient.List(ctx)
	if err != nil {
		return defaultRunnerMeta, err
	}

	for _, rule := range rules {
		matched, err := regexp.MatchString(rule.Keyword, plg.DisplayName())
		if err != nil {
			return defaultRunnerMeta, err
		}
		if matched {
			return RunnerMeta{
				Builder: rule.Builder,
				Runnner: rule.Runner,
				Replica: loadReplicaMap[rule.Load],
			}, nil
		}
	}
	return defaultRunnerMeta, nil
}
