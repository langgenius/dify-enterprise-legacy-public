package server

import (
	"testing"

	config "github.com/langgenius/dify-enterprise/pkg/apis/connector-conf/v1"
	plugincrdv1 "github.com/langgenius/dify-enterprise/pkg/apis/plugincrd/v1"
	"github.com/stretchr/testify/assert"
)

func TestValidateBuilderConfig(t *testing.T) {
	base := func() *config.Bootstrap {
		return &config.Bootstrap{
			Builder: &config.Builder{BuilderName: plugincrdv1.BuilderNone, None: &config.BuilderNone{ImagePrefix: "reg.example.com/p"}},
			Runner:  &config.Runner{RunnerName: plugincrdv1.RunnerK8s},
		}
	}

	assert.NoError(t, validateBuilderConfig(base()))

	c := base()
	c.Builder.BuilderName = "nonexistent"
	assert.ErrorContains(t, validateBuilderConfig(c), "unknown builderName")

	c = base()
	c.Builder.None = nil
	assert.ErrorContains(t, validateBuilderConfig(c), "none.imagePrefix")

	c = base()
	c.Runner.RunnerName = plugincrdv1.RunnerLambda
	assert.ErrorContains(t, validateBuilderConfig(c), "lambda")

	c = base()
	c.Builder.BuilderName = plugincrdv1.BuilderKaniko
	assert.NoError(t, validateBuilderConfig(c))

	c = base()
	c.Builder = nil
	assert.ErrorContains(t, validateBuilderConfig(c), "unknown builderName")

	c = base()
	c.Runner.RunnerName = "ecs"
	assert.ErrorContains(t, validateBuilderConfig(c), "unknown runnerName")

	c = base()
	c.Runner.RunnerName = plugincrdv1.RunnerK8s
	assert.NoError(t, validateBuilderConfig(c))

	c = base()
	c.Builder.BuilderName = plugincrdv1.BuilderKaniko
	c.Runner.RunnerName = plugincrdv1.RunnerLambda
	assert.NoError(t, validateBuilderConfig(c))

	c = base()
	c.Builder.None.ImagePrefix = "https://reg.example.com/p"
	assert.ErrorContains(t, validateBuilderConfig(c), "URL scheme")

	c = base()
	c.Builder.None.ImagePrefix = "Reg.Example.com/Dify-Plugins"
	assert.ErrorContains(t, validateBuilderConfig(c), "lowercase")
}
