package config

// This file contains the types of the application file. The name in the yaml
// tag is the name of the setting.

import (
	"net"
	"strconv"
)

// Config contains all settings of the application file and the models of the
// model file.
type Config struct {
	// APIKeys are the installations that may use Pyris. At least one is
	// required.
	APIKeys []APIKey `yaml:"api_keys"`
	// EnvVars are set as environment variables at startup, for example for
	// Sentry.
	EnvVars  map[string]string `yaml:"env_vars"`
	Weaviate Weaviate          `yaml:"weaviate"`
	Langfuse Langfuse          `yaml:"langfuse"`
	// LocalLLMEnabled allows requests for local models.
	LocalLLMEnabled bool `yaml:"local_llm_enabled"`
	// APIDocsEnabled serves the OpenAPI document and two pages that display it.
	APIDocsEnabled bool `yaml:"api_docs_enabled"`
	// WatchdogEnabled allows internal/watchdog to restart the process.
	WatchdogEnabled bool `yaml:"watchdog_enabled"`
	// LLMConfiguration assigns models by pipeline, variant and role, in this
	// order. Use [Config.ResolveModel] to read it.
	LLMConfiguration map[string]map[string]map[string]RoleModels `yaml:"llm_configuration"`
	// Models contains the valid entries of the model file by ID.
	Models           map[string]Model `yaml:"-"`
	Transcription    Transcription    `yaml:"transcription"`
	IngestionWorker  Worker           `yaml:"ingestion_worker"`
	LectureIngestion LectureIngestion `yaml:"lecture_ingestion"`
	// GlobalSearchRerankFloor is the reranker score below which a candidate
	// counts as unrelated. It only applies to a reranker with
	// [Model.RerankFloorCalibrated].
	GlobalSearchRerankFloor float64 `yaml:"global_search_rerank_floor"`
	// GlobalSearchExpandUnits adds further passages of the best lecture units
	// to the sources of an answer.
	GlobalSearchExpandUnits bool `yaml:"global_search_expand_units"`
	// GlobalSearchExpandMaxUnits is the number of units that are expanded.
	GlobalSearchExpandMaxUnits int `yaml:"global_search_expand_max_units"`
	// GlobalSearchExpandPerUnit is the number of passages added for each unit.
	GlobalSearchExpandPerUnit int `yaml:"global_search_expand_per_unit"`
	// GlobalSearchExpandFetchLimit is the number of rows read from each
	// collection for the expansion.
	GlobalSearchExpandFetchLimit int `yaml:"global_search_expand_fetch_limit"`
	// GlobalSearchRerankResultsList also reranks the plain result list, which
	// makes it better and slower.
	GlobalSearchRerankResultsList bool `yaml:"global_search_rerank_results_list"`
	// GlobalSearchRerankListTimeoutSeconds limits the reranker for the plain
	// result list.
	GlobalSearchRerankListTimeoutSeconds float64 `yaml:"global_search_rerank_list_timeout_s"`
	// GlobalSearchLaneDepthMax is the largest number of rows that a search asks
	// one collection for. A search asks for more rows when the first ones are
	// hidden from the user.
	GlobalSearchLaneDepthMax int `yaml:"global_search_lane_depth_max"`
}

// Weaviate is the address of the vector database. Pyris uses both of its
// interfaces: HTTP for the schema and for writing, gRPC for searching.
type Weaviate struct {
	Host       string `yaml:"host"`
	Port       int    `yaml:"port"`
	GRPCPort   int    `yaml:"grpc_port"`
	HTTPSecure bool   `yaml:"http_secure"`
	GRPCSecure bool   `yaml:"grpc_secure"`
	// APIKey is empty for a database without authentication.
	APIKey string `yaml:"api_key"`
}

// URL returns the HTTP address that the health response shows.
func (w Weaviate) URL() string {
	scheme := "http"
	if w.HTTPSecure {
		scheme = "https"
	}
	return scheme + "://" + net.JoinHostPort(w.Host, strconv.Itoa(w.Port)) + "/v1"
}

// Langfuse is the address of the service that collects traces of model calls.
type Langfuse struct {
	Enabled   bool   `yaml:"enabled"`
	Host      string `yaml:"host"`
	PublicKey string `yaml:"public_key"`
	SecretKey string `yaml:"secret_key"`
}

// Worker configures how internal/worker fetches lectures from Artemis.
type Worker struct {
	// Capacity is the number of lectures that are processed at the same time.
	Capacity int `yaml:"capacity"`
	// PollIntervalSeconds is the time between two questions for new jobs.
	PollIntervalSeconds float64 `yaml:"poll_interval_seconds"`
	// HeartbeatIntervalSeconds is the time between two messages that renew the
	// lease of the running jobs.
	HeartbeatIntervalSeconds float64 `yaml:"heartbeat_interval_seconds"`
	// HeartbeatTimeoutSeconds limits one such message. It must stay well below
	// the lease in Artemis, therefore more than 30 is refused.
	HeartbeatTimeoutSeconds float64 `yaml:"heartbeat_timeout_seconds"`
	// AllowedUpstreamHosts are the Artemis hosts whose lectures are processed.
	// Empty means every host that announces itself.
	AllowedUpstreamHosts allowlist `yaml:"allowed_upstream_hosts"`
}

// LectureIngestion configures internal/ingest.
type LectureIngestion struct {
	// VisionMaxAttempts is how often a slide is sent to the vision model before
	// the run fails.
	VisionMaxAttempts int `yaml:"vision_max_attempts"`
	// VisionConcurrency is the number of slides that are interpreted at the
	// same time.
	VisionConcurrency int `yaml:"vision_concurrency"`
	// SegmentSummaryConcurrency is the number of summaries that are written at
	// the same time.
	SegmentSummaryConcurrency int `yaml:"segment_summary_concurrency"`
	// SkipCheckFetchLimit is the number of rows of a unit that are read to
	// check whether it is complete. A unit that reaches the limit never counts
	// as complete.
	SkipCheckFetchLimit int `yaml:"skip_check_fetch_limit"`
	// ConvergenceMaxEscalations is how often old rows are removed again if some
	// survive. With zero, the run fails and Artemis starts it again.
	ConvergenceMaxEscalations int `yaml:"convergence_max_escalations"`
	// CensusConfirmConcurrency is the number of rows that are checked at the
	// same time for whether they still exist.
	CensusConfirmConcurrency int `yaml:"census_confirm_concurrency"`
	// LanguageDetectionMinChars is the amount of text below which the language
	// is not detected.
	LanguageDetectionMinChars int `yaml:"language_detection_min_chars"`
	// LanguageDetectionMaxChars is the amount of text that the detection reads.
	LanguageDetectionMaxChars int `yaml:"language_detection_max_chars"`
	// DefaultLanguage is the ISO 639-1 code that applies if the language is
	// unknown.
	DefaultLanguage string `yaml:"default_language"`
}

// Transcription configures how a lecture video becomes text.
type Transcription struct {
	Enabled bool `yaml:"enabled"`
	// TempDir is where videos and audio files are stored while a job runs.
	TempDir string `yaml:"temp_dir"`
	// ChunkDurationSeconds is the length of the audio parts that are sent to
	// Whisper.
	ChunkDurationSeconds int `yaml:"chunk_duration_seconds"`
	// WhisperModel is the ID of the Whisper entry in the model file.
	WhisperModel string `yaml:"whisper_model"`
	// WhisperMaxWorkers is the number of parts that one job sends at the same
	// time.
	WhisperMaxWorkers            int `yaml:"whisper_max_workers"`
	WhisperRequestTimeoutSeconds int `yaml:"whisper_request_timeout_seconds"`
	// WhisperMaxRetries is the number of attempts for one part.
	WhisperMaxRetries      int `yaml:"whisper_max_retries"`
	DownloadTimeoutSeconds int `yaml:"download_timeout_seconds"`
	// ExtractAudioTimeoutSeconds limits a single call of ffmpeg or ffprobe,
	// also when it extracts a frame.
	ExtractAudioTimeoutSeconds int `yaml:"extract_audio_timeout_seconds"`
	// YoutubeMaxDurationSeconds is the longest YouTube video that is accepted.
	YoutubeMaxDurationSeconds     int `yaml:"youtube_max_duration_seconds"`
	YoutubeDownloadTimeoutSeconds int `yaml:"youtube_download_timeout_seconds"`
	// NoSpeechFilterThreshold is a probability between 0 and 1. A segment that
	// Whisper considers silent with a higher probability is dropped.
	NoSpeechFilterThreshold float64 `yaml:"no_speech_filter_threshold"`
}

// LoadSettings reads only the application file. The command measure-census uses
// it, because it needs the vector database but no model. The result is not
// validated.
func LoadSettings() (*Config, error) {
	cfg := Defaults()
	if err := readFile("APPLICATION_YML_PATH", &cfg); err != nil {
		return nil, err
	}
	return &cfg, nil
}
