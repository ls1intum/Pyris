package config

// This file finds the model for a role.

import (
	"fmt"

	"go.yaml.in/yaml/v3"
)

// RoleModels contains the IDs of the two models of a role. In the file, a
// single ID can stand for both.
type RoleModels struct {
	Cloud string `yaml:"cloud"`
	Local string `yaml:"local"`
}

// UnmarshalYAML accepts one ID or a mapping with cloud and local.
func (m *RoleModels) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind == yaml.ScalarNode && node.Tag == "!!str" {
		m.Local, m.Cloud = node.Value, node.Value
		return nil
	}
	type plain RoleModels
	return node.Decode((*plain)(m))
}

// ResolveModel returns the model for a role. An empty variant means "default".
//
// If local is true while local models are disabled, the cloud model is
// returned. A user never gets there, because
// [FeatureRegistry.ValidateSelection] refuses the request first. The error
// names the missing entry of llm_configuration.
func (c *Config) ResolveModel(pipeline, variant, role string, local bool) (Model, error) {
	if variant == "" {
		variant = "default"
	}
	models, ok := c.LLMConfiguration[pipeline][variant][role]
	if !ok {
		return Model{}, fmt.Errorf("Missing llm_configuration.%s.%s.%s", pipeline, variant, role)
	}
	id, selection := models.Cloud, "cloud"
	if local && c.LocalLLMEnabled {
		id, selection = models.Local, "local"
	}
	if id == "" {
		return Model{}, fmt.Errorf("Missing llm_configuration.%s.%s.%s.%s", pipeline, variant, role, selection)
	}
	model, ok := c.Models[id]
	if !ok {
		return Model{}, fmt.Errorf("llm_configuration.%s.%s.%s.%s references unknown model id %q", pipeline, variant, role, selection, id)
	}
	return model, nil
}
