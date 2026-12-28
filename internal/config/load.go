package config

import (
	"errors"
	"fmt"
	"log/slog"
	"math"
	"os"
	"strings"
)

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
