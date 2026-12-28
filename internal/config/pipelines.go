package config

import (
	"slices"

	"github.com/ls1intum/Pyris/internal/api"
)

const (
	Chat           = "CHAT"
	Competencies   = "COMPETENCY_GENERATION"
	Tutor          = "TUTOR_SUGGESTION"
	Autonomous     = "AUTONOMOUS_TUTOR"
	Struggle       = "STRUGGLE_INTERVENTION"
	Rewrite        = "REWRITING"
	Inconsistency  = "INCONSISTENCY_CHECK"
	Lecture        = "LECTURE_INGESTION"
	FAQ            = "FAQ_INGESTION"
	DeleteLectures = "LECTURE_DELETION"
)

type dependency struct{ pipeline, variant string }

type feature struct {
	pipeline     string
	roles        []string
	variants     []api.FeatureDTO
	dependencies []dependency
}

var retrieval = []dependency{
	{"lecture_retrieval_pipeline", "default"},
	{"lecture_unit_segment_retrieval_pipeline", "default"},
	{"lecture_transcriptions_retrieval_pipeline", "default"},
	{"faq_retrieval_pipeline", "default"},
}

func variant(id, name, description string) api.FeatureDTO {
	return api.FeatureDTO{Id: id, Name: name, Description: description}
}

var features = map[string]feature{
	Chat: {"chat_pipeline", []string{"chat"}, []api.FeatureDTO{
		variant("default", "Default", "Uses a smaller model for faster responses."),
		variant("advanced", "Advanced", "Uses a larger model, balancing speed and quality."),
	}, slices.Concat([]dependency{{"citation_pipeline", "default"}, {"session_title_generation_pipeline", "default"},
		{"interaction_suggestion_pipeline", "course"}, {"interaction_suggestion_pipeline", "exercise"},
		{"mcq_generation_pipeline", "default"}}, retrieval)},
	Competencies:  {"competency_extraction_pipeline", []string{"chat"}, []api.FeatureDTO{variant("default", "Default", "Default competency extraction variant")}, nil},
	Inconsistency: {"inconsistency_check_pipeline", []string{"solver", "prettify"}, []api.FeatureDTO{variant("default", "Default", "Standard inconsistency check implementation with efficient model usage")}, nil},
	Tutor: {"tutor_suggestion_pipeline", []string{"chat"}, []api.FeatureDTO{
		variant("default", "Default", "Uses a smaller model for faster and cost-efficient responses."),
		variant("advanced", "Advanced", "Uses a larger model, balancing speed and quality."),
	}, retrieval},
	Autonomous: {"autonomous_tutor_pipeline", []string{"chat"}, []api.FeatureDTO{variant("default", "Default", "Default autonomous tutor variant.")}, retrieval},
	Struggle:   {"struggle_intervention_pipeline", []string{"chat"}, []api.FeatureDTO{variant("default", "Default", "Default struggle-intervention variant.")}, nil},
	Rewrite: {"rewriting_pipeline", []string{"consistency", "rewriting"}, []api.FeatureDTO{
		variant("faq", "Default FAQ Variant", "Default FAQ rewriting variant."),
		variant("problem_statement", "Default Variant", "Default Problem statement rewriting variant."),
	}, nil},
	Lecture: {"lecture_ingestion_update_pipeline", nil, []api.FeatureDTO{
		variant("default", "Default", "Default lecture ingestion update variant."),
		variant("advanced", "Advanced", "Advanced lecture ingestion update variant."),
	}, []dependency{{"lecture_unit_page_ingestion_pipeline", "same"}, {"transcription_ingestion_pipeline", "default"},
		{"lecture_unit_pipeline", "default"}, {"lecture_unit_segment_summary_pipeline", "default"}, {"lecture_unit_summary_pipeline", "default"}}},
	FAQ:            {"faq_ingestion_pipeline", []string{"chat", "embedding"}, []api.FeatureDTO{variant("default", "Default", "Default FAQ ingestion variant using efficient models.")}, nil},
	DeleteLectures: {"lecture_unit_deletion_pipeline", nil, []api.FeatureDTO{variant("default", "Default", "Standard lecture unit deletion with no model requirements.")}, nil},
}
