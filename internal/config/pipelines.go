package config

import (
	"slices"

	"github.com/ls1intum/Pyris/internal/api"
)

const (
	FeatureChat                 = "CHAT"
	FeatureCompetencyGeneration = "COMPETENCY_GENERATION"
	FeatureTutorSuggestion      = "TUTOR_SUGGESTION"
	FeatureAutonomousTutor      = "AUTONOMOUS_TUTOR"
	FeatureStruggleIntervention = "STRUGGLE_INTERVENTION"
	FeatureRewriting            = "REWRITING"
	FeatureInconsistencyCheck   = "INCONSISTENCY_CHECK"
	FeatureLectureIngestion     = "LECTURE_INGESTION"
	FeatureFAQIngestion         = "FAQ_INGESTION"
	FeatureLectureDeletion      = "LECTURE_DELETION"
)

type dependency struct {
	pipeline string
	variant  string
}

type featureDefinition struct {
	pipeline     string
	roles        []string
	variants     []api.FeatureDTO
	dependencies []dependency
}

var retrievalDependencies = []dependency{
	{"lecture_retrieval_pipeline", "default"},
	{"lecture_unit_segment_retrieval_pipeline", "default"},
	{"lecture_transcriptions_retrieval_pipeline", "default"},
	{"faq_retrieval_pipeline", "default"},
}

func newVariant(id, name, description string) api.FeatureDTO {
	return api.FeatureDTO{Id: id, Name: name, Description: description}
}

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
