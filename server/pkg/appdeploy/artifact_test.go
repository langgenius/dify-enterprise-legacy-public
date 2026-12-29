package appdeploy_test

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
)

func artifactFixture() *appdeploy.Artifact {
	artifact := &appdeploy.Artifact{
		Kind: appdeploy.KindWorkflow,
		DSL:  []byte(`{"app":{"name":"客服摘要"}}`),
		EnvVars: []appdeploy.EnvVarDeclaration{
			{Key: "REGION", ValueType: appdeploy.EnvVarValueTypeString, Description: "deploy region"},
		},
		CredentialSlots: []appdeploy.CredentialSlot{{ProviderID: "langgenius/openai/openai", Category: appdeploy.PluginCategoryModel}},
	}
	artifact.DSLHash = artifact.ComputeDSLHash()
	return artifact
}

func TestArtifactDigestDeterministic(t *testing.T) {
	a, b := artifactFixture(), artifactFixture()
	if a.ComputeDigest() != b.ComputeDigest() {
		t.Fatalf("digest not deterministic: %s vs %s", a.ComputeDigest(), b.ComputeDigest())
	}
	if got := a.ComputeDigest(); len(got) == 0 || got[:7] != "sha256:" {
		t.Fatalf("digest format: %s", got)
	}
}

func TestArtifactDigestCoversContentFields(t *testing.T) {
	base := artifactFixture().ComputeDigest()
	for name, mutate := range map[string]func(*appdeploy.Artifact){
		"kind":                func(s *appdeploy.Artifact) { s.Kind = appdeploy.KindChatflow },
		"dsl hash":            func(s *appdeploy.Artifact) { s.DSLHash = "sha256:changed" },
		"envvar key":          func(s *appdeploy.Artifact) { s.EnvVars[0].Key = "ZONE" },
		"envvar type":         func(s *appdeploy.Artifact) { s.EnvVars[0].ValueType = appdeploy.EnvVarValueTypeSecret },
		"envvar description":  func(s *appdeploy.Artifact) { s.EnvVars[0].Description = "changed" },
		"credential provider": func(s *appdeploy.Artifact) { s.CredentialSlots[0].ProviderID = "langgenius/anthropic/anthropic" },
		"credential category": func(s *appdeploy.Artifact) { s.CredentialSlots[0].Category = appdeploy.PluginCategoryTool },
	} {
		s := artifactFixture()
		mutate(s)
		if got := s.ComputeDigest(); got == base {
			t.Errorf("mutating %s did not change digest", name)
		}
	}
}

func TestArtifactDigestIgnoresSlotOrder(t *testing.T) {
	ordered := artifactFixture()
	ordered.EnvVars = []appdeploy.EnvVarDeclaration{
		{Key: "A", ValueType: appdeploy.EnvVarValueTypeString},
		{Key: "B", ValueType: appdeploy.EnvVarValueTypeSecret},
	}
	ordered.CredentialSlots = []appdeploy.CredentialSlot{
		{ProviderID: "a/a/a", Category: appdeploy.PluginCategoryModel},
		{ProviderID: "b/b/b", Category: appdeploy.PluginCategoryTool},
	}
	reversed := artifactFixture()
	reversed.EnvVars = []appdeploy.EnvVarDeclaration{
		{Key: "B", ValueType: appdeploy.EnvVarValueTypeSecret},
		{Key: "A", ValueType: appdeploy.EnvVarValueTypeString},
	}
	reversed.CredentialSlots = []appdeploy.CredentialSlot{
		{ProviderID: "b/b/b", Category: appdeploy.PluginCategoryTool},
		{ProviderID: "a/a/a", Category: appdeploy.PluginCategoryModel},
	}

	if ordered.ComputeDigest() != reversed.ComputeDigest() {
		t.Fatalf("slot order changed digest: %s vs %s", ordered.ComputeDigest(), reversed.ComputeDigest())
	}
}

func TestArtifactSerializationDoesNotContainEnvValues(t *testing.T) {
	artifact := artifactFixture()
	secret := "sk-super-secret"
	raw, err := json.Marshal(artifact)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if bytes.Contains(raw, []byte(secret)) || bytes.Contains(raw, []byte("configured_value")) {
		t.Fatalf("marshaled artifact contains an env value: %s", raw)
	}
}

func TestArtifactSerializationKeepsStoredWorkflowToolBindingShape(t *testing.T) {
	raw, err := json.Marshal(dependentArtifactFixture(`{"app":{"name":"order"}}`))
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if !bytes.Contains(raw, []byte(`"workflow_tool_bindings"`)) || !bytes.Contains(raw, []byte(`"node_id"`)) {
		t.Fatalf("marshaled artifact does not contain workflow tool binding names: %s", raw)
	}
	if bytes.Contains(raw, []byte(`"workflow_call_sites"`)) || bytes.Contains(raw, []byte(`"tool_node_id"`)) {
		t.Fatalf("marshaled artifact contains retired workflow call site names: %s", raw)
	}
}

func TestKindValid(t *testing.T) {
	for _, tc := range []struct {
		kind appdeploy.Kind
		want bool
	}{{appdeploy.KindWorkflow, true}, {appdeploy.KindChatflow, true}, {appdeploy.Kind("agent"), false}, {appdeploy.Kind(""), false}} {
		if got := tc.kind.Valid(); got != tc.want {
			t.Errorf("Kind(%q).Valid() = %v, want %v", tc.kind, got, tc.want)
		}
	}
}

func workflowTemplateFixture(dsl string) appdeploy.WorkflowTemplate {
	template := appdeploy.WorkflowTemplate{
		SourceAppID:      "11111111-1111-1111-1111-111111111111",
		SourceWorkflowID: "22222222-2222-2222-2222-222222222222",
		SourceVersion:    "2026-08-01",
		DSL:              []byte(dsl),
	}
	template.DSLHash = template.ComputeDSLHash()
	template.ID = appdeploy.NewWorkflowTemplateID(template.SourceAppID, template.SourceWorkflowID, template.DSLHash)
	return template
}

func dependentArtifactFixture(dsl string) *appdeploy.Artifact {
	artifact := artifactFixture()
	template := workflowTemplateFixture(dsl)
	artifact.WorkflowTemplates = []appdeploy.WorkflowTemplate{template}
	artifact.WorkflowToolBindings = []appdeploy.WorkflowToolBinding{
		{ToolNodeID: "tool-1", CalleeTemplateID: template.ID},
	}
	artifact.EnvVars = append(artifact.EnvVars, appdeploy.EnvVarDeclaration{
		TemplateID: template.ID,
		Key:        "REGION",
		ValueType:  appdeploy.EnvVarValueTypeString,
	})
	return artifact
}

func TestArtifactDigestCoversTheWholeDependencyTree(t *testing.T) {
	same := dependentArtifactFixture(`{"app":{"name":"order"}}`)
	changed := dependentArtifactFixture(`{"app":{"name":"order v2"}}`)

	if dependentArtifactFixture(`{"app":{"name":"order"}}`).ComputeDigest() != same.ComputeDigest() {
		t.Fatal("the same dependency tree produced two digests")
	}
	if same.ComputeDigest() == changed.ComputeDigest() {
		t.Fatal("a changed dependency version did not change the digest")
	}
	if same.ComputeDigest() == artifactFixture().ComputeDigest() {
		t.Fatal("adding a dependency did not change the digest")
	}
}

func TestArtifactDigestCoversDependencyFields(t *testing.T) {
	base := dependentArtifactFixture(`{"app":{"name":"order"}}`).ComputeDigest()
	for name, mutate := range map[string]func(*appdeploy.Artifact){
		"template source version": func(a *appdeploy.Artifact) { a.WorkflowTemplates[0].SourceVersion = "2026-08-02" },
		"template source app": func(a *appdeploy.Artifact) {
			a.WorkflowTemplates[0].SourceAppID = "33333333-3333-3333-3333-333333333333"
		},
		"tool binding node":   func(a *appdeploy.Artifact) { a.WorkflowToolBindings[0].ToolNodeID = "tool-2" },
		"tool binding caller": func(a *appdeploy.Artifact) { a.WorkflowToolBindings[0].CallerTemplateID = "other" },
		"env var scope":       func(a *appdeploy.Artifact) { a.EnvVars[1].TemplateID = "" },
	} {
		artifact := dependentArtifactFixture(`{"app":{"name":"order"}}`)
		mutate(artifact)
		if artifact.ComputeDigest() == base {
			t.Errorf("mutating %s did not change digest", name)
		}
	}
}

func TestArtifactDigestIgnoresWorkflowDisplayName(t *testing.T) {
	base := dependentArtifactFixture(`{"app":{"name":"order"}}`)
	renamed := dependentArtifactFixture(`{"app":{"name":"order"}}`)
	renamed.WorkflowTemplates[0].SourceAppName = "renamed child app"

	if base.ComputeDigest() != renamed.ComputeDigest() {
		t.Fatal("workflow display name changed the execution artifact digest")
	}
}

// A stored digest is re-verified every time an artifact is read back, so an
// artifact that calls no workflow must keep the digest it was written with
// before templates existed. This value predates them.
func TestArtifactDigestOfADependencyFreeArtifactIsUnchanged(t *testing.T) {
	const want = "sha256:c99f93ccb9dec8b65a42cd7aa3a805c41d2558a5e3c5be574780e279a78589e2"
	if got := artifactFixture().ComputeDigest(); got != want {
		t.Fatalf("digest of an artifact without workflow templates changed: got %s, want %s", got, want)
	}
}

func TestArtifactDigestIgnoresDependencyOrder(t *testing.T) {
	ordered := dependentArtifactFixture(`{"app":{"name":"order"}}`)
	second := workflowTemplateFixture(`{"app":{"name":"shipping"}}`)
	ordered.WorkflowTemplates = append(ordered.WorkflowTemplates, second)
	ordered.WorkflowToolBindings = append(ordered.WorkflowToolBindings,
		appdeploy.WorkflowToolBinding{ToolNodeID: "tool-2", CalleeTemplateID: second.ID})

	reversed := dependentArtifactFixture(`{"app":{"name":"order"}}`)
	reversed.WorkflowTemplates = append([]appdeploy.WorkflowTemplate{second}, reversed.WorkflowTemplates...)
	reversed.WorkflowToolBindings = append(
		[]appdeploy.WorkflowToolBinding{{ToolNodeID: "tool-2", CalleeTemplateID: second.ID}},
		reversed.WorkflowToolBindings...)

	if ordered.ComputeDigest() != reversed.ComputeDigest() {
		t.Fatal("template order changed the digest")
	}
}
