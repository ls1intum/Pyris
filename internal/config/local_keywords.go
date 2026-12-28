package config

// Artemis indexes shared material without a user selection. A local query
// must use a compatible local embedding or search by keyword. Searches expect
// the default variants to have filled the index, for cloud queries too.
func (c *Config) localKeywordOnly(queryPipeline string, indexes ...string) bool {
	if !c.LocalLLMEnabled {
		return false
	}
	query, err := c.Resolve(queryPipeline, "default", "embedding", true)
	if err != nil {
		return false // Resolution errors are reported by the normal model checks.
	}
	for _, pipeline := range indexes {
		model, err := c.Resolve(pipeline, "default", "embedding", false)
		if err == nil && model.Model != query.Model {
			return true
		}
	}
	return false
}

func (c *Config) LocalFAQKeywordOnly() bool {
	return c.localKeywordOnly("faq_retrieval_pipeline", "faq_ingestion_pipeline")
}

func (c *Config) LocalLectureKeywordOnly() bool {
	return c.localKeywordOnly("lecture_retrieval_pipeline", "lecture_unit_page_ingestion_pipeline",
		"lecture_unit_segment_summary_pipeline", "transcription_ingestion_pipeline")
}

func (c *Config) LocalGlobalKeywordOnly() bool {
	// Global search uses segment summaries and transcripts, not page vectors.
	return c.localKeywordOnly("global_search_pipeline", "lecture_unit_segment_summary_pipeline", "transcription_ingestion_pipeline")
}
