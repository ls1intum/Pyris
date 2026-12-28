package config

import (
	"net"
	"strconv"
)

type Config struct {
	APIKeys                              []APIKey                                    `yaml:"api_keys"`
	EnvVars                              map[string]string                           `yaml:"env_vars"`
	Weaviate                             Weaviate                                    `yaml:"weaviate"`
	Langfuse                             Langfuse                                    `yaml:"langfuse"`
	LocalLLMEnabled                      bool                                        `yaml:"local_llm_enabled"`
	APIDocsEnabled                       bool                                        `yaml:"api_docs_enabled"`
	WatchdogEnabled                      bool                                        `yaml:"watchdog_enabled"`
	LLMConfiguration                     map[string]map[string]map[string]RoleModels `yaml:"llm_configuration"`
	Models                               map[string]Model                            `yaml:"-"`
	Transcription                        Transcription                               `yaml:"transcription"`
	IngestionWorker                      Worker                                      `yaml:"ingestion_worker"`
	LectureIngestion                     LectureIngestion                            `yaml:"lecture_ingestion"`
	GlobalSearchRerankFloor              float64                                     `yaml:"global_search_rerank_floor"`
	GlobalSearchExpandUnits              bool                                        `yaml:"global_search_expand_units"`
	GlobalSearchExpandMaxUnits           int                                         `yaml:"global_search_expand_max_units"`
	GlobalSearchExpandPerUnit            int                                         `yaml:"global_search_expand_per_unit"`
	GlobalSearchExpandFetchLimit         int                                         `yaml:"global_search_expand_fetch_limit"`
	GlobalSearchRerankResultsList        bool                                        `yaml:"global_search_rerank_results_list"`
	GlobalSearchRerankListTimeoutSeconds float64                                     `yaml:"global_search_rerank_list_timeout_s"`
	GlobalSearchLaneDepthMax             int                                         `yaml:"global_search_lane_depth_max"`
}

type Weaviate struct {
	Host       string `yaml:"host"`
	Port       int    `yaml:"port"`
	GRPCPort   int    `yaml:"grpc_port"`
	HTTPSecure bool   `yaml:"http_secure"`
	GRPCSecure bool   `yaml:"grpc_secure"`
	APIKey     string `yaml:"api_key"`
}

func (w Weaviate) URL() string {
	scheme := "http"
	if w.HTTPSecure {
		scheme = "https"
	}
	return scheme + "://" + net.JoinHostPort(w.Host, strconv.Itoa(w.Port)) + "/v1"
}

type Langfuse struct {
	Enabled   bool   `yaml:"enabled"`
	Host      string `yaml:"host"`
	PublicKey string `yaml:"public_key"`
	SecretKey string `yaml:"secret_key"`
}

type Worker struct {
	Capacity                 int       `yaml:"capacity"`
	PollIntervalSeconds      float64   `yaml:"poll_interval_seconds"`
	HeartbeatIntervalSeconds float64   `yaml:"heartbeat_interval_seconds"`
	HeartbeatTimeoutSeconds  float64   `yaml:"heartbeat_timeout_seconds"`
	AllowedUpstreamHosts     allowlist `yaml:"allowed_upstream_hosts"`
}

type LectureIngestion struct {
	VisionMaxAttempts         int    `yaml:"vision_max_attempts"`
	VisionConcurrency         int    `yaml:"vision_concurrency"`
	SegmentSummaryConcurrency int    `yaml:"segment_summary_concurrency"`
	SkipCheckFetchLimit       int    `yaml:"skip_check_fetch_limit"`
	ConvergenceMaxEscalations int    `yaml:"convergence_max_escalations"`
	CensusConfirmConcurrency  int    `yaml:"census_confirm_concurrency"`
	LanguageDetectionMinChars int    `yaml:"language_detection_min_chars"`
	LanguageDetectionMaxChars int    `yaml:"language_detection_max_chars"`
	DefaultLanguage           string `yaml:"default_language"`
}

type Transcription struct {
	Enabled                       bool    `yaml:"enabled"`
	TempDir                       string  `yaml:"temp_dir"`
	ChunkDurationSeconds          int     `yaml:"chunk_duration_seconds"`
	WhisperModel                  string  `yaml:"whisper_model"`
	WhisperMaxWorkers             int     `yaml:"whisper_max_workers"`
	WhisperRequestTimeoutSeconds  int     `yaml:"whisper_request_timeout_seconds"`
	WhisperMaxRetries             int     `yaml:"whisper_max_retries"`
	DownloadTimeoutSeconds        int     `yaml:"download_timeout_seconds"`
	ExtractAudioTimeoutSeconds    int     `yaml:"extract_audio_timeout_seconds"`
	YoutubeMaxDurationSeconds     int     `yaml:"youtube_max_duration_seconds"`
	YoutubeDownloadTimeoutSeconds int     `yaml:"youtube_download_timeout_seconds"`
	NoSpeechFilterThreshold       float64 `yaml:"no_speech_filter_threshold"`
}

// Application reads the service settings without loading model credentials.
// The standalone census measurement only needs the vector database.
func LoadSettings() (*Config, error) {
	cfg := Defaults()
	if err := readFile("APPLICATION_YML_PATH", &cfg); err != nil {
		return nil, err
	}
	return &cfg, nil
}
