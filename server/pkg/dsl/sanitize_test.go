package dsl_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/dsl"
)

func TestSanitizeDeploymentDSLRemovesRuntimeBoundValues(t *testing.T) {
	raw := []byte(`app:
  name: secrets
workflow:
  environment_variables:
    - name: token
      value: super-secret
      value_type: secret
    - name: region
      value: us-east
      value_type: string
  graph:
    nodes:
      - id: tool-node
        data:
          type: tool
          provider_id: langgenius/google/google
          credential_id: tool-credential-secret
          metadata:
            credential_id: retained-tool-metadata
      - id: agent-node
        data:
          type: agent
          credential_id: retained-agent-data
          agent_parameters:
            tools:
              value:
                - provider_name: langgenius/tavily/tavily
                  credential_id: agent-tool-credential-secret
            credential_id: retained-agent-parameters
      - id: code-node
        data:
          type: code
          credential_id: retained-code-data
`)
	out, err := dsl.SanitizeDeploymentDSL(raw)
	require.NoError(t, err)
	assert.NotContains(t, string(out), "super-secret")
	assert.NotContains(t, string(out), "us-east")
	assert.NotContains(t, string(out), "tool-credential-secret")
	assert.NotContains(t, string(out), "agent-tool-credential-secret")
	assert.Contains(t, string(out), "retained-tool-metadata")
	assert.Contains(t, string(out), "retained-agent-data")
	assert.Contains(t, string(out), "retained-agent-parameters")
	assert.Contains(t, string(out), "retained-code-data")
	assert.Contains(t, string(out), "langgenius/google/google")
	assert.Contains(t, string(out), "langgenius/tavily/tavily")

	parsed, err := dsl.ParseApp(out)
	require.NoError(t, err)
	require.Len(t, parsed.EnvVars, 2)
	for _, env := range parsed.EnvVars {
		require.NotNil(t, env.DefaultValue)
		assert.Equal(t, "", *env.DefaultValue)
	}
	assert.Equal(t, "secret", parsed.EnvVars[0].ValueType)
}

func TestSanitizeDeploymentDSLReturnsUnchangedDSLWithoutRuntimeBoundValues(t *testing.T) {
	raw := []byte("app:\n  name: no-envs\nworkflow:\n  graph:\n    nodes: []\n")
	out, err := dsl.SanitizeDeploymentDSL(raw)
	require.NoError(t, err)
	assert.Equal(t, raw, out)
}

func TestSanitizeDeploymentDSLMalformedYAMLPreservesParserCause(t *testing.T) {
	out, err := dsl.SanitizeDeploymentDSL([]byte("{{{not yaml"))
	require.Error(t, err)
	requireInvalidDSLWithParserCause(t, err, "dsl: parse dsl for deployment sanitization")
	assert.Nil(t, out)
}
