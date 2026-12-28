package config

import (
	"fmt"
	"slices"
	"strings"

	"github.com/ls1intum/Pyris/internal/api"
)

// Registry holds the immutable startup result of resolving the model graph.
// Health probes, variant discovery and job admission all use this snapshot.
type Registry struct {
	variants map[string][]api.FeatureDTO
	problems map[string]string
	local    bool
	Health   api.ModuleStatus
}

func (c *Config) Registry() *Registry {
	reg := &Registry{variants: make(map[string][]api.FeatureDTO), problems: make(map[string]string), local: c.LocalLLMEnabled}
	missing := map[string][]string{}
	total, valid := 0, 0
	status := api.ServiceStatus("UP")
	for key, f := range features {
		if key == DeleteLectures {
			reg.variants[key] = f.variants
			continue
		}
		total++
		if err := c.checkRoles(f); err != nil {
			reg.problems[key] = err.Error()
			missing[err.Error()] = append(missing[err.Error()], strings.ToLower(key))
			if key == Chat {
				status = "DOWN"
			} else if status != "DOWN" {
				status = "DEGRADED"
			}
		} else {
			reg.variants[key] = f.variants
			valid++
		}
	}
	summary := fmt.Sprintf("%d/%d pipelines have valid LLM configurations", valid, total)
	if len(missing) > 0 {
		summary += ".\nMissing models/configuration:"
		keys := make([]string, 0, len(missing))
		for k := range missing {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		for _, k := range keys {
			slices.Sort(missing[k])
			summary += "\n- " + k + " (" + strings.Join(missing[k], ", ") + ")"
		}
	}
	reg.Health = api.ModuleStatus{Status: status, MetaData: &summary}
	return reg
}

func (c *Config) checkRoles(f feature) error {
	for _, v := range f.variants {
		for _, name := range f.roles {
			if _, err := c.Resolve(f.pipeline, v.Id, name, false); err != nil {
				return err
			}
		}
		// Each declared dependency role has already been checked at startup.
		// Missing dependencies must still make an orchestrator unavailable.
		for _, dep := range f.dependencies {
			variants, ok := c.LLMConfiguration[dep.pipeline]
			if !ok {
				return fmt.Errorf("Dependency pipeline '%s' not found in llm_configuration", dep.pipeline)
			}
			id := dep.variant
			if id == "same" {
				id = v.Id
			}
			if _, ok := variants[id]; !ok {
				return fmt.Errorf("Variant '%s' not found for dependency pipeline '%s' in llm_configuration", id, dep.pipeline)
			}
		}
	}
	return nil
}

func (r *Registry) Variants(feature string) ([]api.FeatureDTO, bool) {
	if _, ok := features[feature]; !ok || feature == DeleteLectures {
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

func (r *Registry) ValidateSelection(selection string) *AdmissionError {
	if selection == "LOCAL_AI" && !r.local {
		return &AdmissionError{"local_llm_disabled", "Local LLM usage is disabled. Configure Artemis to use CLOUD_AI."}
	}
	return nil
}

func (r *Registry) Validate(feature string, s api.PipelineExecutionSettingsDTO) *AdmissionError {
	if issue := r.ValidateSelection(api.Value(s.Selection)); issue != nil {
		return issue
	}
	// Global search has a single answer role, not a feature variant.
	if feature == "" {
		return nil
	}
	if problem := r.problems[feature]; problem != "" {
		return &AdmissionError{"llm_configuration_invalid", problem}
	}
	var ids []string
	requested := api.Value(s.Variant)
	if s.Variant == nil {
		requested = "default"
	}
	for _, v := range r.variants[feature] {
		if v.Id == requested {
			return nil
		}
		ids = append(ids, v.Id)
	}
	return &AdmissionError{"variant_not_available", fmt.Sprintf("Variant %q is not available. Available variants: %s", requested, strings.Join(ids, ", "))}
}
