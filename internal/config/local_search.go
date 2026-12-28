package config

// Artemis indexes shared material without a user selection. A local query
// must use a compatible local embedding or search by keyword. Searches expect
// the default variants to have filled the index, for cloud queries too.
func (c *Config) localSearchUsesKeywordsOnly(searchPipeline string, indexPipelines ...string) bool {
	if !c.LocalLLMEnabled {
		return false
	}
	searchModel, err := c.ResolveModel(searchPipeline, "default", "embedding", true)
	if err != nil {
		return false // Resolution errors are reported by the normal model checks.
	}
	for _, pipeline := range indexPipelines {
		indexModel, err := c.ResolveModel(pipeline, "default", "embedding", false)
		if err == nil && indexModel.Model != searchModel.Model {
			return true
		}
	}
	return false
}

func (c *Config) LocalFAQSearchUsesKeywordsOnly() bool {
	return c.localSearchUsesKeywordsOnly("faq_retrieval_pipeline", "faq_ingestion_pipeline")
}

func (c *Config) LocalLectureSearchUsesKeywordsOnly() bool {
	return c.localSearchUsesKeywordsOnly("lecture_retrieval_pipeline", "lecture_unit_page_ingestion_pipeline",
		"lecture_unit_segment_summary_pipeline", "transcription_ingestion_pipeline")
}

func (c *Config) LocalGlobalSearchUsesKeywordsOnly() bool {
	// Global search uses segment summaries and transcripts, not page vectors.
	return c.localSearchUsesKeywordsOnly("global_search_pipeline", "lecture_unit_segment_summary_pipeline", "transcription_ingestion_pipeline")
}
