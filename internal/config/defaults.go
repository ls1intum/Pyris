package config

// This file contains the values of all settings that an operator can leave out.

// Defaults returns the settings that apply before the application file is read.
// The values in the file replace them one by one. Tests use it to build a small
// configuration.
func Defaults() Config {
	return Config{
		LocalLLMEnabled: true, WatchdogEnabled: true, Langfuse: Langfuse{Host: "https://cloud.langfuse.com"},
		IngestionWorker: Worker{Capacity: 2, PollIntervalSeconds: 2, HeartbeatIntervalSeconds: 5, HeartbeatTimeoutSeconds: 10},
		LectureIngestion: LectureIngestion{VisionMaxAttempts: 3, VisionConcurrency: 4, SegmentSummaryConcurrency: 4, SkipCheckFetchLimit: 10000,
			CensusConfirmConcurrency: 16, LanguageDetectionMinChars: 200, LanguageDetectionMaxChars: 10000, DefaultLanguage: "en"},
		Transcription: Transcription{TempDir: "/tmp/iris-transcription", ChunkDurationSeconds: 900, WhisperModel: "whisper",
			WhisperMaxWorkers: 2, WhisperRequestTimeoutSeconds: 300, WhisperMaxRetries: 6, DownloadTimeoutSeconds: 3600,
			ExtractAudioTimeoutSeconds: 600, YoutubeMaxDurationSeconds: 21600, YoutubeDownloadTimeoutSeconds: 3600, NoSpeechFilterThreshold: 0.8},
		GlobalSearchRerankFloor: 0.10, GlobalSearchExpandUnits: true, GlobalSearchExpandMaxUnits: 4,
		GlobalSearchExpandPerUnit: 3, GlobalSearchExpandFetchLimit: 200, GlobalSearchRerankListTimeoutSeconds: 2, GlobalSearchLaneDepthMax: 10000,
		Models: make(map[string]Model),
	}
}
