package config

// This file decides when a search with local models must not use vectors.

// localSearchUsesKeywordsOnly reports whether the local embedding model of
// searchPipeline differs from the model that one of the indexPipelines used for
// the stored vectors.
//
// Vectors of two models cannot be compared. Artemis starts the ingestion
// without a user, so the stored vectors always come from the cloud selection of
// the default variant. A user who selected local models must not send the
// question to the cloud model. The search then compares words only.
//
// Both sides are compared by model name, not by ID. The same model can have two
// entries with different addresses.
func (c *Config) localSearchUsesKeywordsOnly(searchPipeline string, indexPipelines ...string) bool {
	if !c.LocalLLMEnabled {
		return false
	}
	searchModel, err := c.ResolveModel(searchPipeline, "default", "embedding", true)
	if err != nil {
		return false // The check of the models at the start reports the error.
	}
	for _, pipeline := range indexPipelines {
		indexModel, err := c.ResolveModel(pipeline, "default", "embedding", false)
		if err == nil && indexModel.Model != searchModel.Model {
			return true
		}
	}
	return false
}

// LocalFAQSearchUsesKeywordsOnly reports whether the FAQ search of the chat
// must compare words only if the user selected local models. The reason is
// explained at [Config.localSearchUsesKeywordsOnly].
func (c *Config) LocalFAQSearchUsesKeywordsOnly() bool {
	return c.localSearchUsesKeywordsOnly("faq_retrieval_pipeline", "faq_ingestion_pipeline")
}

// LocalLectureSearchUsesKeywordsOnly is
// [Config.LocalFAQSearchUsesKeywordsOnly] for the lecture search of the chat,
// which reads slides, segment summaries and transcripts.
func (c *Config) LocalLectureSearchUsesKeywordsOnly() bool {
	return c.localSearchUsesKeywordsOnly("lecture_retrieval_pipeline", "lecture_unit_page_ingestion_pipeline",
		"lecture_unit_segment_summary_pipeline", "transcription_ingestion_pipeline")
}

// LocalGlobalSearchUsesKeywordsOnly is
// [Config.LocalFAQSearchUsesKeywordsOnly] for the global search.
func (c *Config) LocalGlobalSearchUsesKeywordsOnly() bool {
	// Global search uses segment summaries and transcripts, not page vectors.
	return c.localSearchUsesKeywordsOnly("global_search_pipeline", "lecture_unit_segment_summary_pipeline", "transcription_ingestion_pipeline")
}
