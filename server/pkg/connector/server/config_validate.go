package server

import (
	"fmt"
	"sort"
	"strings"

	config "github.com/langgenius/dify-enterprise/pkg/apis/connector-conf/v1"
	plugincrdv1 "github.com/langgenius/dify-enterprise/pkg/apis/plugincrd/v1"
)

var knownRunners = map[string]struct{}{
	plugincrdv1.RunnerK8s:    {},
	plugincrdv1.RunnerLambda: {},
}

func knownRunnerNames() string {
	names := make([]string, 0, len(knownRunners))
	for name := range knownRunners {
		names = append(names, name)
	}
	sort.Strings(names)
	return strings.Join(names, ", ")
}

func validateBuilderConfig(cfg *config.Bootstrap) error {
	name := cfg.GetBuilder().GetBuilderName()
	if _, ok := builderStrategies[name]; !ok {
		return fmt.Errorf("unknown builderName %q: must be one of %s", name, knownBuilders())
	}
	runnerName := cfg.GetRunner().GetRunnerName()
	if _, ok := knownRunners[runnerName]; !ok {
		return fmt.Errorf("unknown runnerName %q: must be one of %s", runnerName, knownRunnerNames())
	}
	if name == plugincrdv1.BuilderNone {
		if err := validateImagePrefix(cfg.GetBuilder().GetNone().GetImagePrefix()); err != nil {
			return err
		}
		if runnerName == plugincrdv1.RunnerLambda {
			return fmt.Errorf(`builderName "none" cannot be used with the lambda runner`)
		}
	}
	return nil
}

func validateImagePrefix(prefix string) error {
	if prefix == "" {
		return fmt.Errorf(`builderName is "none" but builder.none.imagePrefix is not set`)
	}
	if strings.Contains(prefix, "://") {
		return fmt.Errorf("builder.none.imagePrefix must be a registry path without a URL scheme (e.g. registry.example.com/dify-plugins), got %q", prefix)
	}
	if prefix != strings.ToLower(prefix) {
		return fmt.Errorf("builder.none.imagePrefix must be lowercase (OCI image references reject uppercase repository paths), got %q", prefix)
	}
	return nil
}
