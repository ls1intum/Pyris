package config

import (
	"fmt"
	"slices"
	"strings"

	"github.com/ls1intum/Pyris/internal/api"
)

// Registry holds the immutable startup result of resolving the model graph.
// Health probes, variant discovery and job admission all use this snapshot.
type FeatureRegistry struct {
	variants     map[string][]api.FeatureDTO
	problems     map[string]string
	localEnabled bool
	Health       api.ModuleStatus
}

func (c *Config) CheckFeatures() *FeatureRegistry {
	registry := &FeatureRegistry{variants: make(map[string][]api.FeatureDTO), problems: make(map[string]string), localEnabled: c.LocalLLMEnabled}
	featuresByProblem := map[string][]string{}
	total, valid := 0, 0
	status := api.ServiceStatus("UP")
	for name, feature := range features {
		if name == FeatureLectureDeletion {
			registry.variants[name] = feature.variants
			continue
		}
		total++
		if err := c.checkFeature(feature); err != nil {
			registry.problems[name] = err.Error()
			featuresByProblem[err.Error()] = append(featuresByProblem[err.Error()], strings.ToLower(name))
			if name == FeatureChat {
				status = "DOWN"
			} else if status != "DOWN" {
				status = "DEGRADED"
			}
		} else {
			registry.variants[name] = feature.variants
			valid++
		}
	}
	summary := fmt.Sprintf("%d/%d pipelines have valid LLM configurations", valid, total)
	if len(featuresByProblem) > 0 {
		summary += ".\nMissing models/configuration:"
		problems := make([]string, 0, len(featuresByProblem))
		for problem := range featuresByProblem {
			problems = append(problems, problem)
		}
		slices.Sort(problems)
		for _, problem := range problems {
			slices.Sort(featuresByProblem[problem])
			summary += "\n- " + problem + " (" + strings.Join(featuresByProblem[problem], ", ") + ")"
		}
	}
	registry.Health = api.ModuleStatus{Status: status, MetaData: &summary}
	return registry
}

func (c *Config) checkFeature(feature featureDefinition) error {
	for _, variant := range feature.variants {
		for _, role := range feature.roles {
			if _, err := c.ResolveModel(feature.pipeline, variant.Id, role, false); err != nil {
				return err
			}
		}
		// Each declared dependency role has already been checked at startup.
		// Missing dependencies must still make an orchestrator unavailable.
		for _, dependency := range feature.dependencies {
			variants, ok := c.LLMConfiguration[dependency.pipeline]
			if !ok {
				return fmt.Errorf("Dependency pipeline '%s' not found in llm_configuration", dependency.pipeline)
			}
			variantID := dependency.variant
			if variantID == "same" {
				variantID = variant.Id
			}
			if _, ok := variants[variantID]; !ok {
				return fmt.Errorf("Variant '%s' not found for dependency pipeline '%s' in llm_configuration", variantID, dependency.pipeline)
			}
		}
	}
	return nil
}

func (r *FeatureRegistry) Variants(feature string) ([]api.FeatureDTO, bool) {
	if _, ok := features[feature]; !ok || feature == FeatureLectureDeletion {
		return nil, false
	}
	if variants := r.variants[feature]; len(variants) > 0 {
		return variants, true
	}
	return []api.FeatureDTO{}, true
}

type AdmissionError struct {
	Type    string `json:"type"`
	Message string `json:"errorMessage"`
}

func (e *AdmissionError) Error() string { return e.Message }

func (r *FeatureRegistry) ValidateSelection(selection string) *AdmissionError {
	if selection == "LOCAL_AI" && !r.localEnabled {
		return &AdmissionError{"local_llm_disabled", "Local LLM usage is disabled. Configure Artemis to use CLOUD_AI."}
	}
	return nil
}

func (r *FeatureRegistry) ValidateRequest(feature string, settings api.PipelineExecutionSettingsDTO) *AdmissionError {
	if issue := r.ValidateSelection(api.Value(settings.Selection)); issue != nil {
		return issue
	}
	// Global search has a single answer role, not a feature variant.
	if feature == "" {
		return nil
	}
	if problem := r.problems[feature]; problem != "" {
		return &AdmissionError{"llm_configuration_invalid", problem}
	}
	var available []string
	requested := api.Value(settings.Variant)
	if settings.Variant == nil {
		requested = "default"
	}
	for _, variant := range r.variants[feature] {
		if variant.Id == requested {
			return nil
		}
		available = append(available, variant.Id)
	}
	return &AdmissionError{"variant_not_available", fmt.Sprintf("Variant %q is not available. Available variants: %s", requested, strings.Join(available, ", "))}
}
