package config

// This file checks at startup which features can run, and refuses requests for
// those that cannot.

import (
	"fmt"
	"slices"
	"strings"

	"github.com/ls1intum/Pyris/internal/api"
)

// FeatureRegistry knows for every feature whether its models are configured. It
// is built once at startup and never changes. The health route, the variants
// route, the admission of a request and the worker all use the same result.
type FeatureRegistry struct {
	// variants contains the variants of the features that can run.
	variants map[string][]api.FeatureDTO
	// problems contains the reason for each feature that cannot run.
	problems map[string]string
	// localEnabled is [Config.LocalLLMEnabled].
	localEnabled bool
	// Health is the module "Pipelines" of the health response. It is DOWN if
	// the chat cannot run, DEGRADED if another feature cannot run, and UP
	// otherwise.
	Health api.ModuleStatus
}

// CheckFeatures checks the models of all features and summarizes the result.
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

// checkFeature returns why a feature cannot run, or nil. The texts appear in
// the health response.
func (c *Config) checkFeature(feature featureDefinition) error {
	for _, variant := range feature.variants {
		for _, role := range feature.roles {
			if _, err := c.ResolveModel(feature.pipeline, variant.Id, role, false); err != nil {
				return err
			}
		}
		// It is enough that the variant exists. [Config.validate] has already
		// resolved every role in the file.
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

// Variants returns the variants of a feature for the user interface of Artemis.
// The list is empty if the feature cannot run. The second result is false if
// there is no feature with this name.
func (r *FeatureRegistry) Variants(feature string) ([]api.FeatureDTO, bool) {
	if _, ok := features[feature]; !ok || feature == FeatureLectureDeletion {
		return nil, false
	}
	if variants := r.variants[feature]; len(variants) > 0 {
		return variants, true
	}
	return []api.FeatureDTO{}, true
}

// AdmissionError tells Artemis why Pyris does not accept a request. It becomes
// the body of the response.
type AdmissionError struct {
	// Type is a stable code that Artemis can check.
	Type string `json:"type"`
	// Message is an explanation for the operator.
	Message string `json:"errorMessage"`
}

// Error returns the message.
func (e *AdmissionError) Error() string { return e.Message }

// ValidateSelection refuses LOCAL_AI while local models are disabled. Pyris
// must not use the cloud for a user who asked for local models. The result is
// nil if the selection is fine.
func (r *FeatureRegistry) ValidateSelection(selection string) *AdmissionError {
	if selection == "LOCAL_AI" && !r.localEnabled {
		return &AdmissionError{"local_llm_disabled", "Local LLM usage is disabled. Configure Artemis to use CLOUD_AI."}
	}
	return nil
}

// ValidateRequest checks the selection and the variant before a run starts. A
// request without a variant gets "default". Pass an empty feature for the
// global search, which has no variants. The result is nil if the run may start.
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
