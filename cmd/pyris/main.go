package main

// This file reads the flags and the configuration.

import (
	"context"
	"errors"
	"flag"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"strconv"
	"syscall"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/config"
	"github.com/ls1intum/Pyris/internal/telemetry"
)

// main starts the service, or only checks the configuration. It warns if local
// searches cannot use vectors, because an operator would otherwise only notice
// worse results.
func main() {
	host := flag.String("host", "0.0.0.0", "address to bind")
	port := flag.Int("port", 8000, "HTTP port")
	checkOnly := flag.Bool("check-config", false, "validate settings and model assignments without starting the service")
	flag.Parse()
	slog.SetDefault(telemetry.NewLogger(os.Stderr))
	cfg, err := config.Load()
	if err != nil {
		slog.Error("Configuration error", "error", err)
		os.Exit(1)
	}
	if cfg.LocalFAQSearchUsesKeywordsOnly() {
		slog.Warn("Local FAQ retrieval and ingestion use different embedding models. Local requests will use keyword search.")
	}
	if cfg.LocalLectureSearchUsesKeywordsOnly() {
		slog.Warn("Local lecture chat will use keyword search because its embedding model differs from an indexed model.")
	}
	if cfg.LocalGlobalSearchUsesKeywordsOnly() {
		slog.Warn("Local global search will use keywords because its embedding model differs from an indexed model.")
	}
	if *checkOnly {
		if err := checkConfig(cfg); err != nil {
			slog.Error("Configuration error", "error", err)
			os.Exit(1)
		}
		return
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := serve(ctx, cfg, net.JoinHostPort(*host, strconv.Itoa(*port))); err != nil {
		slog.Error("Server stopped", "error", err)
		os.Exit(1)
	}
}

// checkConfig reports what the start would not refuse: a missing Whisper model
// or a chat without models. It logs a summary of all features.
func checkConfig(cfg *config.Config) error {
	if cfg.Transcription.Enabled {
		model, ok := cfg.Models[cfg.Transcription.WhisperModel]
		if !ok || (model.Type != "openai_whisper" && model.Type != "azure_whisper") {
			return errors.New("transcription.whisper_model must name a configured Whisper model")
		}
	}
	modules := cfg.CheckFeatures().Health
	slog.Info("Pipeline configuration", "status", modules.Status, "summary", api.Value(modules.MetaData))
	if modules.Status == "DOWN" {
		return errors.New("chat pipeline is unavailable")
	}
	return nil
}
