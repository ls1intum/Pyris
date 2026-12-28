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

// LocalFAQSearchUsesKeywordsOnly reports it for the FAQ search of the chat.
func (c *Config) LocalFAQSearchUsesKeywordsOnly() bool {
	return c.localSearchUsesKeywordsOnly("faq_retrieval_pipeline", "faq_ingestion_pipeline")
}

// LocalLectureSearchUsesKeywordsOnly reports it for the lecture search of the
// chat, which reads slides, segment summaries and transcripts.
func (c *Config) LocalLectureSearchUsesKeywordsOnly() bool {
	return c.localSearchUsesKeywordsOnly("lecture_retrieval_pipeline", "lecture_unit_page_ingestion_pipeline",
		"lecture_unit_segment_summary_pipeline", "transcription_ingestion_pipeline")
}

// LocalGlobalSearchUsesKeywordsOnly reports it for the global search. The
// slides do not count, because global search does not use their vectors.
func (c *Config) LocalGlobalSearchUsesKeywordsOnly() bool {
	// Global search uses segment summaries and transcripts, not page vectors.
	return c.localSearchUsesKeywordsOnly("global_search_pipeline", "lecture_unit_segment_summary_pipeline", "transcription_ingestion_pipeline")
}
