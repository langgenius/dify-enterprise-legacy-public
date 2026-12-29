package dsl

import (
	"fmt"

	"gopkg.in/yaml.v3"
)

// SanitizeDeploymentDSL removes values that are resolved from a deployment's
// binding snapshot at runtime. It preserves the remaining DSL structure and
// unknown fields.
func SanitizeDeploymentDSL(raw []byte) ([]byte, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("dsl: parse dsl for deployment sanitization: %w (%w)", ErrInvalidDSL, err)
	}
	root := &doc
	if doc.Kind == yaml.DocumentNode && len(doc.Content) > 0 {
		root = doc.Content[0]
	}
	workflow := yamlMappingValue(root, "workflow")
	changed := clearEnvironmentVariableValues(yamlMappingValue(workflow, "environment_variables"))
	if clearWorkflowCredentialIDs(yamlMappingValue(yamlMappingValue(workflow, "graph"), "nodes")) {
		changed = true
	}
	if !changed {
		return raw, nil
	}
	out, err := yaml.Marshal(&doc)
	if err != nil {
		return nil, fmt.Errorf("dsl: re-marshal dsl after deployment sanitization: %w", err)
	}
	return out, nil
}

func clearEnvironmentVariableValues(envVars *yaml.Node) bool {
	if envVars == nil || envVars.Kind != yaml.SequenceNode {
		return false
	}
	changed := false
	for _, item := range envVars.Content {
		value := yamlMappingValue(item, "value")
		if value == nil {
			continue
		}
		value.Kind = yaml.ScalarNode
		value.Tag = "!!str"
		value.Value = ""
		value.Style = 0
		value.Content = nil
		changed = true
	}
	return changed
}

func clearWorkflowCredentialIDs(nodes *yaml.Node) bool {
	if nodes == nil || nodes.Kind != yaml.SequenceNode {
		return false
	}
	changed := false
	for _, node := range nodes.Content {
		data := yamlMappingValue(node, "data")
		nodeType := yamlMappingValue(data, "type")
		if nodeType == nil || nodeType.Kind != yaml.ScalarNode {
			continue
		}
		switch nodeType.Value {
		case "tool":
			if deleteYAMLMappingKey(data, "credential_id") {
				changed = true
			}
		case "agent":
			agentParameters := yamlMappingValue(data, "agent_parameters")
			toolsParameter := yamlMappingValue(agentParameters, "tools")
			tools := yamlMappingValue(toolsParameter, "value")
			if tools == nil || tools.Kind != yaml.SequenceNode {
				continue
			}
			for _, tool := range tools.Content {
				if deleteYAMLMappingKey(tool, "credential_id") {
					changed = true
				}
			}
		}
	}
	return changed
}

func yamlMappingValue(node *yaml.Node, key string) *yaml.Node {
	if node == nil || node.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(node.Content); i += 2 {
		if node.Content[i].Value == key {
			return node.Content[i+1]
		}
	}
	return nil
}

func deleteYAMLMappingKey(node *yaml.Node, key string) bool {
	if node == nil || node.Kind != yaml.MappingNode {
		return false
	}
	for i := 0; i+1 < len(node.Content); i += 2 {
		if node.Content[i].Value != key {
			continue
		}
		node.Content = append(node.Content[:i], node.Content[i+2:]...)
		return true
	}
	return false
}
