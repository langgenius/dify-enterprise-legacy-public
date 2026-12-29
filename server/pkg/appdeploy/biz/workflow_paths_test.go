package biz

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
)

func TestBuildWorkflowPaths_BuildsAnOrderedRootToTemplatePath(t *testing.T) {
	scopes := workflowPathScopes("root", "a", "b")
	paths, err := buildWorkflowPaths([]appdeploy.WorkflowToolBinding{
		{CallerTemplateID: rootTemplateID, ToolNodeID: "root-a", CalleeTemplateID: "a"},
		{CallerTemplateID: "a", ToolNodeID: "a-b", CalleeTemplateID: "b"},
	}, scopes)

	require.NoError(t, err)
	require.Equal(t, []string{"root", "a", "b"}, workflowPathNames(paths["b"][0]))
}

func TestBuildWorkflowPaths_RetainsDiamondPathsForSharedDescendants(t *testing.T) {
	scopes := workflowPathScopes("root", "a", "b", "shared", "leaf")
	paths, err := buildWorkflowPaths([]appdeploy.WorkflowToolBinding{
		{ToolNodeID: "root-a", CalleeTemplateID: "a"},
		{ToolNodeID: "root-b", CalleeTemplateID: "b"},
		{CallerTemplateID: "a", ToolNodeID: "a-shared", CalleeTemplateID: "shared"},
		{CallerTemplateID: "b", ToolNodeID: "b-shared", CalleeTemplateID: "shared"},
		{CallerTemplateID: "shared", ToolNodeID: "shared-leaf", CalleeTemplateID: "leaf"},
	}, scopes)

	require.NoError(t, err)
	require.Equal(t, [][]string{
		{"root", "a", "shared"},
		{"root", "b", "shared"},
	}, workflowPathNameList(paths["shared"]))
	require.Equal(t, [][]string{
		{"root", "a", "shared", "leaf"},
		{"root", "b", "shared", "leaf"},
	}, workflowPathNameList(paths["leaf"]))
}

func TestBuildWorkflowPaths_DeduplicatesRepeatedBindingsByWorkflowIdentity(t *testing.T) {
	scopes := workflowPathScopes("root", "child")
	paths, err := buildWorkflowPaths([]appdeploy.WorkflowToolBinding{
		{ToolNodeID: "first", CalleeTemplateID: "child"},
		{ToolNodeID: "second", CalleeTemplateID: "child"},
	}, scopes)

	require.NoError(t, err)
	require.Equal(t, [][]string{{"root", "child"}}, workflowPathNameList(paths["child"]))
}

func TestBuildWorkflowPaths_PreservesFirstBindingOrder(t *testing.T) {
	scopes := workflowPathScopes("root", "first", "second", "shared")
	paths, err := buildWorkflowPaths([]appdeploy.WorkflowToolBinding{
		{ToolNodeID: "root-second", CalleeTemplateID: "second"},
		{ToolNodeID: "root-first", CalleeTemplateID: "first"},
		{CallerTemplateID: "first", ToolNodeID: "first-shared", CalleeTemplateID: "shared"},
		{CallerTemplateID: "second", ToolNodeID: "second-shared", CalleeTemplateID: "shared"},
	}, scopes)

	require.NoError(t, err)
	require.Equal(t, [][]string{
		{"root", "second", "shared"},
		{"root", "first", "shared"},
	}, workflowPathNameList(paths["shared"]))
}

func TestBuildWorkflowPaths_RejectsABindingWithoutAScope(t *testing.T) {
	_, err := buildWorkflowPaths([]appdeploy.WorkflowToolBinding{
		{ToolNodeID: "root-missing", CalleeTemplateID: "missing"},
	}, workflowPathScopes("root"))

	require.ErrorContains(t, err, `callee workflow scope "missing" is missing`)
}

func workflowPathScopes(names ...string) map[string]WorkflowScope {
	scopes := make(map[string]WorkflowScope, len(names))
	for _, name := range names {
		templateID := name
		root := name == "root"
		if root {
			templateID = rootTemplateID
		}
		scopes[templateID] = WorkflowScope{
			AppID:      uuid.NewSHA1(uuid.NameSpaceOID, []byte("app:"+name)),
			WorkflowID: uuid.NewSHA1(uuid.NameSpaceOID, []byte("workflow:"+name)),
			Name:       name,
			Root:       root,
		}
	}
	return scopes
}

func workflowPathNameList(paths []WorkflowPath) [][]string {
	names := make([][]string, 0, len(paths))
	for _, path := range paths {
		names = append(names, workflowPathNames(path))
	}
	return names
}
