package config

import (
	"fmt"

	"go.yaml.in/yaml/v3"
)

// RoleModels accepts both a shared model id and an explicit pair of selections.
type RoleModels struct {
	Cloud string `yaml:"cloud"`
	Local string `yaml:"local"`
}

func (m *RoleModels) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind == yaml.ScalarNode && node.Tag == "!!str" {
		m.Local, m.Cloud = node.Value, node.Value
		return nil
	}
	type plain RoleModels
	return node.Decode((*plain)(m))
}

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
