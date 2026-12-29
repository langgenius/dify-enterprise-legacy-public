package biz

import (
	"fmt"
	"slices"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
)

func buildWorkflowPaths(
	bindings []appdeploy.WorkflowToolBinding,
	scopes map[string]WorkflowScope,
) (map[string][]WorkflowPath, error) {
	root, ok := scopes[rootTemplateID]
	if !ok {
		return nil, fmt.Errorf("root workflow scope is missing: %w", ErrInvalidArgument)
	}

	byCaller := make(map[string][]appdeploy.WorkflowToolBinding)
	for _, binding := range bindings {
		if _, ok := scopes[binding.CallerTemplateID]; !ok {
			return nil, fmt.Errorf("caller workflow scope %q is missing: %w", binding.CallerTemplateID, ErrInvalidArgument)
		}
		if _, ok := scopes[binding.CalleeTemplateID]; !ok {
			return nil, fmt.Errorf("callee workflow scope %q is missing: %w", binding.CalleeTemplateID, ErrInvalidArgument)
		}
		byCaller[binding.CallerTemplateID] = append(byCaller[binding.CallerTemplateID], binding)
	}

	paths := map[string][]WorkflowPath{
		rootTemplateID: {{Workflows: []WorkflowScope{root}}},
	}
	var walk func(string, WorkflowPath)
	walk = func(callerID string, path WorkflowPath) {
		for _, binding := range byCaller[callerID] {
			next := WorkflowPath{Workflows: append(slices.Clone(path.Workflows), scopes[binding.CalleeTemplateID])}
			if !appendWorkflowPath(paths, binding.CalleeTemplateID, next) {
				continue
			}
			walk(binding.CalleeTemplateID, next)
		}
	}
	walk(rootTemplateID, paths[rootTemplateID][0])

	for templateID := range scopes {
		if len(paths[templateID]) == 0 {
			return nil, fmt.Errorf("workflow scope %q is unreachable: %w", templateID, ErrInvalidArgument)
		}
	}
	return paths, nil
}

func appendWorkflowPath(paths map[string][]WorkflowPath, templateID string, candidate WorkflowPath) bool {
	for _, existing := range paths[templateID] {
		if sameWorkflowIdentityPath(existing, candidate) {
			return false
		}
	}
	paths[templateID] = append(paths[templateID], candidate)
	return true
}

func sameWorkflowIdentityPath(a, b WorkflowPath) bool {
	return slices.EqualFunc(a.Workflows, b.Workflows, func(a, b WorkflowScope) bool {
		return a.AppID == b.AppID && a.WorkflowID == b.WorkflowID
	})
}
