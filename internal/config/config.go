// Package config reads the two operator-owned Pyris YAML files.
package config

import (
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"unicode"
)

type Config struct {
	APIKeys                        []APIKey                                    `yaml:"api_keys"`
	EnvVars                        map[string]string                           `yaml:"env_vars"`
	Weaviate                       Weaviate                                    `yaml:"weaviate"`
	Langfuse                       Langfuse                                    `yaml:"langfuse"`
	LocalLLMEnabled                bool                                        `yaml:"local_llm_enabled"`
	APIDocsEnabled                 bool                                        `yaml:"api_docs_enabled"`
	WatchdogEnabled                bool                                        `yaml:"watchdog_enabled"`
	LLMConfiguration               map[string]map[string]map[string]RoleModels `yaml:"llm_configuration"`
	Models                         map[string]Model                            `yaml:"-"`
	Transcription                  Transcription                               `yaml:"transcription"`
	IngestionWorker                Worker                                      `yaml:"ingestion_worker"`
	LectureIngestion               LectureIngestion                            `yaml:"lecture_ingestion"`
	GlobalSearchRerankFloor        float64                                     `yaml:"global_search_rerank_floor"`
	GlobalSearchExpandUnits        bool                                        `yaml:"global_search_expand_units"`
	GlobalSearchExpandMaxUnits     int                                         `yaml:"global_search_expand_max_units"`
	GlobalSearchExpandPerUnit      int                                         `yaml:"global_search_expand_per_unit"`
	GlobalSearchExpandFetchLimit   int                                         `yaml:"global_search_expand_fetch_limit"`
	GlobalSearchRerankResultsList  bool                                        `yaml:"global_search_rerank_results_list"`
	GlobalSearchRerankListTimeoutS float64                                     `yaml:"global_search_rerank_list_timeout_s"`
	GlobalSearchLaneDepthMax       int                                         `yaml:"global_search_lane_depth_max"`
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
		GlobalSearchExpandPerUnit: 3, GlobalSearchExpandFetchLimit: 200, GlobalSearchRerankListTimeoutS: 2, GlobalSearchLaneDepthMax: 10000,
		Models: make(map[string]Model),
	}
}

// Application reads the service settings without loading model credentials.
// The standalone census measurement only needs the vector database.
func Application() (*Config, error) {
	cfg := Defaults()
	if err := read("APPLICATION_YML_PATH", &cfg); err != nil {
		return nil, err
	}
	return &cfg, nil
}

// Load applies environment overrides before resolving the model file.
func Load() (*Config, error) {
	cfg, err := Application()
	if err != nil {
		return nil, err
	}
	for key, value := range cfg.EnvVars {
		if err := os.Setenv(key, value); err != nil {
			return nil, fmt.Errorf("invalid env_vars key %q", key)
		}
	}
	var entries []Model
	if err := read("LLM_CONFIG_PATH", &entries); err != nil {
		return nil, err
	}
	assigned := cfg.assignedModels()
	for i, entry := range entries {
		if _, found := cfg.Models[entry.ID]; found {
			slog.Warn("Model id is configured twice, the first entry applies", "entry", i, "id", entry.ID)
			continue
		}
		if err := entry.validate(); err != nil {
			if assigned[entry.ID] {
				return nil, fmt.Errorf("LLM_CONFIG_PATH entry %d (%s): %w", i, entry.ID, err)
			}
			slog.Warn("Ignoring a model entry that no role uses", "entry", i, "id", entry.ID, "problem", err)
			continue
		}
		cfg.Models[entry.ID] = entry
	}
	if err := cfg.validate(); err != nil {
		return nil, err
	}
	return cfg, nil
}

func read(name string, target any) error {
	file := os.Getenv(name)
	if file == "" {
		return fmt.Errorf("%s is not set", name)
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return fmt.Errorf("cannot read %s: %w", name, err)
	}
	if err := decode(data, target); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	return nil
}

func (c *Config) assignedModels() map[string]bool {
	ids := make(map[string]bool)
	for _, variants := range c.LLMConfiguration {
		for _, roles := range variants {
			for _, models := range roles {
				ids[models.Cloud] = true
				ids[models.Local] = ids[models.Local] || c.LocalLLMEnabled
			}
		}
	}
	if c.Transcription.Enabled {
		ids[c.Transcription.WhisperModel] = true
	}
	return ids
}

func validSeconds(v float64) bool {
	return v >= 1e-9 && v < float64(math.MaxInt64)/1e9
}

func (c *Config) validate() error {
	if len(c.APIKeys) == 0 {
		return errors.New("api_keys must contain an installation key")
	}
	for i, k := range c.APIKeys {
		if strings.TrimSpace(k.Token) == "" {
			return fmt.Errorf("api_keys[%d] requires a token", i)
		}
		for j, base := range k.AllowedBaseURLs {
			if _, valid := NormalizeBaseURL(base); !valid {
				return fmt.Errorf("api_keys[%d].allowed_base_urls[%d] must be an HTTP(S) base URL", i, j)
			}
		}
		for _, previous := range c.APIKeys[:i] {
			if k.Token == previous.Token {
				slog.Warn("An installation key is configured twice, the first entry applies", "entry", i)
			}
		}
	}
	w := c.Weaviate
	if w.Host == "" || w.Port < 1 || w.Port > 65535 || w.GRPCPort < 1 || w.GRPCPort > 65535 {
		return errors.New("weaviate requires host, port and grpc_port")
	}
	if c.Langfuse.Enabled && (c.Langfuse.SecretKey == "" || c.Langfuse.PublicKey == "" || c.Langfuse.Host == "") {
		return errors.New("langfuse requires host, public_key and secret_key")
	}
	worker := c.IngestionWorker
	if worker.Capacity < 1 || !validSeconds(worker.PollIntervalSeconds) || !validSeconds(worker.HeartbeatIntervalSeconds) || !validSeconds(worker.HeartbeatTimeoutSeconds) || worker.HeartbeatTimeoutSeconds > 30 {
		return errors.New("ingestion_worker requires positive capacity and intervals and a heartbeat timeout of at most 30 seconds")
	}
	l := c.LectureIngestion
	if l.VisionMaxAttempts < 1 || l.VisionConcurrency < 1 || l.SegmentSummaryConcurrency < 1 || l.SkipCheckFetchLimit < 1 || l.ConvergenceMaxEscalations < 0 || l.CensusConfirmConcurrency < 1 ||
		l.LanguageDetectionMinChars < 1 || l.LanguageDetectionMaxChars < l.LanguageDetectionMinChars {
		return errors.New("invalid lecture_ingestion bounds or concurrency")
	}
	t := c.Transcription
	if t.Enabled && (t.ChunkDurationSeconds <= 0 || t.WhisperMaxWorkers < 1 || t.WhisperMaxRetries < 0 || t.WhisperRequestTimeoutSeconds <= 0 || t.DownloadTimeoutSeconds <= 0 || t.ExtractAudioTimeoutSeconds <= 0 || t.YoutubeDownloadTimeoutSeconds <= 0 || t.YoutubeMaxDurationSeconds <= 0) {
		return errors.New("invalid transcription limits or concurrency")
	}
	if !validSeconds(c.GlobalSearchRerankListTimeoutS) || c.GlobalSearchLaneDepthMax < 1 || c.GlobalSearchExpandMaxUnits < 0 || c.GlobalSearchExpandPerUnit < 0 || c.GlobalSearchExpandFetchLimit < 1 {
		return errors.New("invalid global search time or result limits")
	}
	for pipeline, variants := range c.LLMConfiguration {
		for variant, roles := range variants {
			for name := range roles {
				for _, local := range []bool{false, true} {
					if _, err := c.Resolve(pipeline, variant, name, local); err != nil {
						return err
					}
				}
			}
		}
	}
	return nil
}

// allowlist restricts nothing when it is empty. The configuration reader
// therefore rejects a list without values that the file only announces.
type allowlist []string

type APIKey struct {
	Token           string    `yaml:"token"`
	AllowedBaseURLs allowlist `yaml:"allowed_base_urls"`
}

func (c *Config) Authenticate(token string) *APIKey {
	digest := sha256.Sum256([]byte(token))
	var match *APIKey
	for i := range c.APIKeys {
		want := sha256.Sum256([]byte(c.APIKeys[i].Token))
		if subtle.ConstantTimeCompare(digest[:], want[:]) == 1 && match == nil {
			match = &c.APIKeys[i]
		}
	}
	return match
}

// NormalizeBaseURL is used only for authorization and discovery. Keep the
// unmodified installation URL for exact matches against existing vectors.
func NormalizeBaseURL(raw string) (string, bool) {
	if strings.ContainsAny(raw, "?#\\") || strings.IndexFunc(raw, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) != -1 {
		return "", false
	}
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return "", false
	}
	host := strings.ToLower(u.Hostname())
	if strings.ContainsAny(u.Host, "[]") || strings.Contains(host, ":") {
		if net.ParseIP(host) == nil || !strings.Contains(host, ":") || !strings.HasPrefix(u.Host, "[") {
			return "", false
		}
		host = "[" + host + "]"
	}
	if port := u.Port(); port != "" {
		n, err := strconv.ParseUint(port, 10, 16)
		if err != nil {
			return "", false
		}
		if !(u.Scheme == "http" && n == 80 || u.Scheme == "https" && n == 443) {
			host += ":" + strconv.FormatUint(n, 10)
		}
	}
	return u.Scheme + "://" + host + strings.TrimRight(u.EscapedPath(), "/"), true
}

func (k *APIKey) Permits(raw string) bool {
	if len(k.AllowedBaseURLs) == 0 {
		return true
	}
	value, valid := NormalizeBaseURL(raw)
	if !valid {
		return false
	}
	for _, base := range k.AllowedBaseURLs {
		if normalized, ok := NormalizeBaseURL(base); ok && normalized == value {
			return true
		}
	}
	return false
}
