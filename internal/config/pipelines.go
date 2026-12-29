package config

// This file lists the features that Artemis can ask for, and what each of them
// needs in the configuration.

import (
	"slices"

	"github.com/ls1intum/Pyris/internal/api"
)

// The names of the features are part of the HTTP interface: Artemis asks for
// the variants of a feature under this name. They also select the row in
// [features].
const (
	// FeatureChat answers messages of students in all chats.
	FeatureChat = "CHAT"
	// FeatureCompetencyGeneration proposes competencies for a course
	// description.
	FeatureCompetencyGeneration = "COMPETENCY_GENERATION"
	// FeatureTutorSuggestion proposes a reply to a tutor.
	FeatureTutorSuggestion = "TUTOR_SUGGESTION"
	// FeatureAutonomousTutor answers a post in a channel without a tutor.
	FeatureAutonomousTutor = "AUTONOMOUS_TUTOR"
	// FeatureStruggleIntervention decides whether a student who struggles gets
	// help.
	FeatureStruggleIntervention = "STRUGGLE_INTERVENTION"
	// FeatureRewriting improves an FAQ or a problem statement.
	FeatureRewriting = "REWRITING"
	// FeatureInconsistencyCheck compares a problem statement with its
	// repositories.
	FeatureInconsistencyCheck = "INCONSISTENCY_CHECK"
	// FeatureLectureIngestion indexes a lecture unit.
	FeatureLectureIngestion = "LECTURE_INGESTION"
	// FeatureFAQIngestion indexes or deletes an FAQ.
	FeatureFAQIngestion = "FAQ_INGESTION"
	// FeatureLectureDeletion removes lecture units. It needs no model and is
	// not visible to Artemis.
	FeatureLectureDeletion = "LECTURE_DELETION"
)

// dependency is another pipeline that a feature uses while it runs.
type dependency struct {
	// pipeline is the name in llm_configuration.
	pipeline string
	// variant is the variant it runs with. "same" stands for the variant of the
	// feature.
	variant string
}

// featureDefinition is what a feature needs in the configuration.
type featureDefinition struct {
	// pipeline is the pipeline of the feature itself.
	pipeline string
	// roles must have a model in every variant of the pipeline.
	roles []string
	// variants are the choices that Artemis shows. The texts are part of the
	// interface.
	variants []api.FeatureDTO
	// dependencies must exist too. Without them, the feature would fail in the
	// middle of a run.
	dependencies []dependency
}

// retrievalDependencies are the pipelines behind the search for lecture and FAQ
// content. All features that can search the course use them.
var retrievalDependencies = []dependency{
	{"lecture_retrieval_pipeline", "default"},
	{"lecture_unit_segment_retrieval_pipeline", "default"},
	{"lecture_transcriptions_retrieval_pipeline", "default"},
	{"faq_retrieval_pipeline", "default"},
}

// newVariant builds the description of a variant as Artemis receives it.
func newVariant(id, name, description string) api.FeatureDTO {
	return api.FeatureDTO{Id: id, Name: name, Description: description}
}

// features contains every feature by name. A new feature needs an entry here,
// otherwise [FeatureRegistry] does not know it.
var features = map[string]featureDefinition{
	FeatureChat: {"chat_pipeline", []string{"chat"}, []api.FeatureDTO{
		newVariant("default", "Default", "Uses a smaller model for faster responses."),
		newVariant("advanced", "Advanced", "Uses a larger model, balancing speed and quality."),
	}, slices.Concat([]dependency{{"citation_pipeline", "default"}, {"session_title_generation_pipeline", "default"},
		{"interaction_suggestion_pipeline", "course"}, {"interaction_suggestion_pipeline", "exercise"},
		{"mcq_generation_pipeline", "default"}}, retrievalDependencies)},
	FeatureCompetencyGeneration: {"competency_extraction_pipeline", []string{"chat"}, []api.FeatureDTO{newVariant("default", "Default", "Default competency extraction variant")}, nil},
	FeatureInconsistencyCheck:   {"inconsistency_check_pipeline", []string{"solver", "prettify"}, []api.FeatureDTO{newVariant("default", "Default", "Standard inconsistency check implementation with efficient model usage")}, nil},
	FeatureTutorSuggestion: {"tutor_suggestion_pipeline", []string{"chat"}, []api.FeatureDTO{
		newVariant("default", "Default", "Uses a smaller model for faster and cost-efficient responses."),
		newVariant("advanced", "Advanced", "Uses a larger model, balancing speed and quality."),
	}, retrievalDependencies},
	FeatureAutonomousTutor:      {"autonomous_tutor_pipeline", []string{"chat"}, []api.FeatureDTO{newVariant("default", "Default", "Default autonomous tutor variant.")}, retrievalDependencies},
	FeatureStruggleIntervention: {"struggle_intervention_pipeline", []string{"chat"}, []api.FeatureDTO{newVariant("default", "Default", "Default struggle-intervention variant.")}, nil},
	FeatureRewriting: {"rewriting_pipeline", []string{"consistency", "rewriting"}, []api.FeatureDTO{
		newVariant("faq", "Default FAQ Variant", "Default FAQ rewriting variant."),
		newVariant("problem_statement", "Default Variant", "Default Problem statement rewriting variant."),
	}, nil},
	FeatureLectureIngestion: {"lecture_ingestion_update_pipeline", nil, []api.FeatureDTO{
		newVariant("default", "Default", "Default lecture ingestion update variant."),
		newVariant("advanced", "Advanced", "Advanced lecture ingestion update variant."),
	}, []dependency{{"lecture_unit_page_ingestion_pipeline", "same"}, {"transcription_ingestion_pipeline", "default"},
		{"lecture_unit_pipeline", "default"}, {"lecture_unit_segment_summary_pipeline", "default"}, {"lecture_unit_summary_pipeline", "default"}}},
	FeatureFAQIngestion:    {"faq_ingestion_pipeline", []string{"chat", "embedding"}, []api.FeatureDTO{newVariant("default", "Default", "Default FAQ ingestion variant using efficient models.")}, nil},
	FeatureLectureDeletion: {"lecture_unit_deletion_pipeline", nil, []api.FeatureDTO{newVariant("default", "Default", "Standard lecture unit deletion with no model requirements.")}, nil},
}
