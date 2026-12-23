package main

import (
	"context"
	"testing"
	"time"

	"github.com/ls1intum/Pyris/internal/config"
)

func TestCheckConfiguration(t *testing.T) {
	t.Setenv("APPLICATION_YML_PATH", "../../integration/application.yml")
	t.Setenv("LLM_CONFIG_PATH", "../../integration/models.yml")
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if err := checkConfig(cfg); err != nil {
		t.Fatal(err)
	}
	cfg.Transcription.Enabled = true
	if err := checkConfig(cfg); err == nil {
		t.Fatal("missing transcription model passed configuration check")
	}
	cfg.Models[cfg.Transcription.WhisperModel] = config.Model{Type: "azure_whisper"}
	if err := checkConfig(cfg); err != nil {
		t.Fatal(err)
	}
	delete(cfg.LLMConfiguration, "chat_pipeline")
	if err := checkConfig(cfg); err == nil {
		t.Fatal("missing chat configuration passed configuration check")
	}
}

func TestShutdownWithoutDatabase(t *testing.T) {
	cfg := config.Defaults()
	cfg.Weaviate = config.Weaviate{Host: "127.0.0.1", Port: 1, GRPCPort: 1}
	t.Setenv("SENTRY_DSN", "")
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	done := make(chan error, 1)
	go func() { done <- serve(ctx, &cfg, "127.0.0.1:0") }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("shutdown blocked on a worker or unreachable database")
	}
}
