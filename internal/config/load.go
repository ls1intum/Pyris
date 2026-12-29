package config

// This file reads both files and checks the result.

import (
	"errors"
	"fmt"
	"log/slog"
	"math"
	"os"
	"strings"
)

// Load reads and checks the complete configuration. The entries of env_vars
// become environment variables first, so they can also set the path of the
// model file.
//
// A model entry with a problem stops the start only if a role uses the model.
// Otherwise it is ignored with a warning, because operators keep prepared
// entries without a key in the file. The error text names the setting, but
// never its value.
func Load() (*Config, error) {
	cfg, err := LoadSettings()
	if err != nil {
		return nil, err
	}
	for key, value := range cfg.EnvVars {
		if err := os.Setenv(key, value); err != nil {
			return nil, fmt.Errorf("invalid env_vars key %q", key)
		}
	}
	var entries []Model
	if err := readFile("LLM_CONFIG_PATH", &entries); err != nil {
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

// readFile decodes the YAML file whose path is in the environment variable
// pathVariable into target. Values that the file does not contain keep the
// value they have in target.
func readFile(pathVariable string, target any) error {
	file := os.Getenv(pathVariable)
	if file == "" {
		return fmt.Errorf("%s is not set", pathVariable)
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return fmt.Errorf("cannot read %s: %w", pathVariable, err)
	}
	if err := decode(data, target); err != nil {
		return fmt.Errorf("%s: %w", pathVariable, err)
	}
	return nil
}

// assignedModels returns the IDs of all models that a role or the transcription
// can use. Local models only count while local models are enabled.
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

// isPositiveDuration reports whether seconds can be converted to a
// time.Duration greater than zero.
func isPositiveDuration(seconds float64) bool {
	return seconds >= 1e-9 && seconds < float64(math.MaxInt64)/1e9
}

// validate returns the first problem that would make the service fail later: a
// missing address, a limit of zero, or a role that names an unknown model.
// Every role is resolved for both selections, because a request can ask for
// either.
func (c *Config) validate() error {
	if len(c.APIKeys) == 0 {
		return errors.New("api_keys must contain an installation key")
	}
	for i, key := range c.APIKeys {
		if strings.TrimSpace(key.Token) == "" {
			return fmt.Errorf("api_keys[%d] requires a token", i)
		}
		for j, base := range key.AllowedBaseURLs {
			if _, valid := NormalizeBaseURL(base); !valid {
				return fmt.Errorf("api_keys[%d].allowed_base_urls[%d] must be an HTTP(S) base URL", i, j)
			}
		}
		for _, previous := range c.APIKeys[:i] {
			if key.Token == previous.Token {
				slog.Warn("An installation key is configured twice, the first entry applies", "entry", i)
			}
		}
	}
	weaviate := c.Weaviate
	if weaviate.Host == "" || weaviate.Port < 1 || weaviate.Port > 65535 || weaviate.GRPCPort < 1 || weaviate.GRPCPort > 65535 {
		return errors.New("weaviate requires host, port and grpc_port")
	}
	if c.Langfuse.Enabled && (c.Langfuse.SecretKey == "" || c.Langfuse.PublicKey == "" || c.Langfuse.Host == "") {
		return errors.New("langfuse requires host, public_key and secret_key")
	}
	worker := c.IngestionWorker
	if worker.Capacity < 1 || !isPositiveDuration(worker.PollIntervalSeconds) || !isPositiveDuration(worker.HeartbeatIntervalSeconds) || !isPositiveDuration(worker.HeartbeatTimeoutSeconds) || worker.HeartbeatTimeoutSeconds > 30 {
		return errors.New("ingestion_worker requires positive capacity and intervals and a heartbeat timeout of at most 30 seconds")
	}
	ingestion := c.LectureIngestion
	if ingestion.VisionMaxAttempts < 1 || ingestion.VisionConcurrency < 1 || ingestion.SegmentSummaryConcurrency < 1 || ingestion.SkipCheckFetchLimit < 1 || ingestion.ConvergenceMaxEscalations < 0 || ingestion.CensusConfirmConcurrency < 1 ||
		ingestion.LanguageDetectionMinChars < 1 || ingestion.LanguageDetectionMaxChars < ingestion.LanguageDetectionMinChars {
		return errors.New("invalid lecture_ingestion bounds or concurrency")
	}
	transcription := c.Transcription
	if transcription.Enabled && (transcription.ChunkDurationSeconds <= 0 || transcription.WhisperMaxWorkers < 1 || transcription.WhisperMaxRetries < 0 || transcription.WhisperRequestTimeoutSeconds <= 0 || transcription.DownloadTimeoutSeconds <= 0 || transcription.ExtractAudioTimeoutSeconds <= 0 || transcription.YoutubeDownloadTimeoutSeconds <= 0 || transcription.YoutubeMaxDurationSeconds <= 0) {
		return errors.New("invalid transcription limits or concurrency")
	}
	if !isPositiveDuration(c.GlobalSearchRerankListTimeoutSeconds) || c.GlobalSearchLaneDepthMax < 1 || c.GlobalSearchExpandMaxUnits < 0 || c.GlobalSearchExpandPerUnit < 0 || c.GlobalSearchExpandFetchLimit < 1 {
		return errors.New("invalid global search time or result limits")
	}
	for pipeline, variants := range c.LLMConfiguration {
		for variant, roles := range variants {
			for role := range roles {
				for _, local := range []bool{false, true} {
					if _, err := c.ResolveModel(pipeline, variant, role, local); err != nil {
						return err
					}
				}
			}
		}
	}
	return nil
}
