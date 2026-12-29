package server

import (
	"context"
	"testing"

	config "github.com/langgenius/dify-enterprise/pkg/apis/connector-conf/v1"
	plugincrdv1 "github.com/langgenius/dify-enterprise/pkg/apis/plugincrd/v1"
	"github.com/langgenius/dify-enterprise/pkg/connector/selector"
	"github.com/langgenius/dify-enterprise/pkg/plugin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func testConf() *config.Bootstrap {
	return &config.Bootstrap{
		Namespace: "dify",
		Builder: &config.Builder{
			BuilderName: plugincrdv1.BuilderNone,
			None:        &config.BuilderNone{ImagePrefix: "registry.example.com/dify-plugins"},
			Kaniko:      &config.BuilderKaniko{ImagePrefix: "kaniko.example.com/plugins"},
		},
		Runner: &config.Runner{
			RunnerName: plugincrdv1.RunnerK8s,
			K8S:        &config.RunnerK8S{IngressConfig: &config.IngressConfig{}},
		},
		Storage: &config.Storage{
			LocalS3: &config.StorageS3{},
		},
		PluginScheduleInfo: &config.PluginScheduleInfo{},
	}
}

func testPlg(t *testing.T) *plugin.PluginPackageDescripter {
	plg, err := plugin.ParseName("langgenius@aws@0.0.1@dummychecksumvalue.difypkg")
	require.NoError(t, err)
	return plg
}

func TestGenerateCRDNoneBuilder(t *testing.T) {
	meta := selector.RunnerMeta{Builder: plugincrdv1.BuilderNone, Runnner: plugincrdv1.RunnerK8s, Replica: 1}
	dp, err := generateCRD(context.Background(), testPlg(t), meta, testConf(), "test-instance")
	require.NoError(t, err)
	assert.True(t, dp.Spec.SkipBuild)
	assert.Empty(t, dp.Spec.Builder.Name)
	assert.Equal(t, "registry.example.com/dify-plugins/aws-fa523ef3d7d9916396ec5630f3b78dcc:0.0.1", dp.Spec.Runner.K8sPod.Image)
}

func TestGenerateCRDUnknownBuilder(t *testing.T) {
	meta := selector.RunnerMeta{Builder: "kanikoo", Runnner: plugincrdv1.RunnerK8s, Replica: 1}
	_, err := generateCRD(context.Background(), testPlg(t), meta, testConf(), "test-instance")
	require.Error(t, err)
	assert.Contains(t, err.Error(), `unknown builder "kanikoo"`)
}

func TestGenerateCRDNoneWithoutPrefix(t *testing.T) {
	conf := testConf()
	conf.Builder.None = nil
	meta := selector.RunnerMeta{Builder: plugincrdv1.BuilderNone, Runnner: plugincrdv1.RunnerK8s, Replica: 1}
	_, err := generateCRD(context.Background(), testPlg(t), meta, conf, "test-instance")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "none.imagePrefix")
}

func TestGenerateCRDNoneWithLambdaRunner(t *testing.T) {
	meta := selector.RunnerMeta{Builder: plugincrdv1.BuilderNone, Runnner: plugincrdv1.RunnerLambda, Replica: 1}
	_, err := generateCRD(context.Background(), testPlg(t), meta, testConf(), "test-instance")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "lambda")
}

func TestGenerateCRDNoneWithoutKaniko(t *testing.T) {
	conf := testConf()
	conf.Builder.Kaniko = nil
	meta := selector.RunnerMeta{Builder: plugincrdv1.BuilderNone, Runnner: plugincrdv1.RunnerK8s, Replica: 1}
	dp, err := generateCRD(context.Background(), testPlg(t), meta, conf, "test-instance")
	require.NoError(t, err)
	assert.True(t, dp.Spec.SkipBuild)
	assert.Empty(t, dp.Spec.AWSCliImage)
}

func TestGenerateCRDGithubUnchanged(t *testing.T) {
	conf := testConf()
	conf.Builder.BuilderName = plugincrdv1.BuilderGithub
	conf.Builder.Github = &config.BuilderGithub{
		ImagePrefix: "ghcr.io/example/plugins",
		ShaderImage: "shader:latest",
		RepoName:    "plugin-builds",
	}
	conf.Storage.RemoteS3 = &config.StorageS3{}
	meta := selector.RunnerMeta{Builder: plugincrdv1.BuilderGithub, Runnner: plugincrdv1.RunnerK8s, Replica: 1}
	dp, err := generateCRD(context.Background(), testPlg(t), meta, conf, "test-instance")
	require.NoError(t, err)
	assert.False(t, dp.Spec.SkipBuild)
	assert.Equal(t, plugincrdv1.BuilderGithub, dp.Spec.Builder.Name)
	assert.Equal(t, "shader:latest", dp.Spec.Builder.GithubAction.Image)
	assert.Equal(t, "plugin-builds", dp.Spec.Builder.GithubAction.RepoName)
	assert.Equal(t, "ghcr.io/example/plugins/aws-fa523ef3d7d9916396ec5630f3b78dcc:0.0.1", dp.Spec.Runner.K8sPod.Image)
}

func TestGenerateCRDKanikoUnchanged(t *testing.T) {
	conf := testConf()
	conf.Builder.BuilderName = plugincrdv1.BuilderKaniko
	meta := selector.RunnerMeta{Builder: plugincrdv1.BuilderKaniko, Runnner: plugincrdv1.RunnerK8s, Replica: 1}
	dp, err := generateCRD(context.Background(), testPlg(t), meta, conf, "test-instance")
	require.NoError(t, err)
	assert.False(t, dp.Spec.SkipBuild)
	assert.Equal(t, plugincrdv1.BuilderKaniko, dp.Spec.Builder.Name)
	assert.Equal(t, "kaniko.example.com/plugins/aws-fa523ef3d7d9916396ec5630f3b78dcc:0.0.1", dp.Spec.Runner.K8sPod.Image)
}
