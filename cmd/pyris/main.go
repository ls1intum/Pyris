// Command pyris runs the Iris tutoring and ingestion service.
package main

import (
	"context"
	"errors"
	"flag"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"runtime/pprof"
	"strconv"
	"syscall"
	"time"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/config"
	"github.com/ls1intum/Pyris/internal/guard"
	"github.com/ls1intum/Pyris/internal/ingest"
	"github.com/ls1intum/Pyris/internal/llm"
	"github.com/ls1intum/Pyris/internal/search"
	"github.com/ls1intum/Pyris/internal/server"
	"github.com/ls1intum/Pyris/internal/telemetry"
	"github.com/ls1intum/Pyris/internal/tutor"
	"github.com/ls1intum/Pyris/internal/vector"
)

func main() {
	host := flag.String("host", "0.0.0.0", "address to bind")
	port := flag.Int("port", 8000, "HTTP port")
	check := flag.Bool("check-config", false, "validate settings and model assignments without starting the service")
	flag.Parse()
	slog.SetDefault(telemetry.NewLogger(os.Stderr))
	cfg, err := config.Load()
	if err != nil {
		slog.Error("Configuration error", "error", err)
		os.Exit(1)
	}
	if cfg.LocalFAQKeywordOnly() {
		slog.Warn("Local FAQ retrieval and ingestion use different embedding models. Local requests will use keyword search.")
	}
	if cfg.LocalLectureKeywordOnly() {
		slog.Warn("Local lecture chat will use keyword search because its embedding model differs from an indexed model.")
	}
	if cfg.LocalGlobalKeywordOnly() {
		slog.Warn("Local global search will use keywords because its embedding model differs from an indexed model.")
	}
	if *check {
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

func checkConfig(cfg *config.Config) error {
	if cfg.Transcription.Enabled {
		model, ok := cfg.Models[cfg.Transcription.WhisperModel]
		if !ok || (model.Type != "openai_whisper" && model.Type != "azure_whisper") {
			return errors.New("transcription.whisper_model must name a configured Whisper model")
		}
	}
	modules := cfg.Registry().Health
	slog.Info("Pipeline configuration", "status", modules.Status, "summary", api.Value(modules.MetaData))
	if modules.Status == "DOWN" {
		return errors.New("chat pipeline is unavailable")
	}
	return nil
}

func serve(shutdown context.Context, cfg *config.Config, addr string) error {
	if err := api.Prepare(); err != nil {
		return err
	}
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	defer listener.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Keep connection pools warm across runs, but never forward credentials
	// through redirects. Individual calls own their own deadlines.
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.MaxIdleConnsPerHost = 100
	transport.MaxIdleConns = 256
	// A stalled HTTP/2 connection would otherwise take every new request to the
	// same model gateway and let it time out.
	transport.HTTP2 = &http.HTTP2Config{SendPingTimeout: 30 * time.Second, PingTimeout: 15 * time.Second}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	ctx, flush := telemetry.Init(ctx, cfg.Langfuse, client)
	defer flush()
	ctx = telemetry.WithWatchdog(ctx, cfg.WatchdogEnabled)
	db := vector.New(cfg.Weaviate, client)
	defer db.Close()
	models := llm.New(cfg, client)
	retrieval := search.New(cfg, db, models)
	defer retrieval.Close()
	app := server.New(ctx, cfg, client, tutor.New(cfg, models, retrieval), ingest.New(cfg, db, models), retrieval, db.Ready)
	httpServer := &http.Server{
		Handler: app.Handler(), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 90 * time.Second,
		BaseContext: func(net.Listener) context.Context { return ctx },
	}

	var background guard.WaitGroup
	background.Go(ctx, func() { app.RunWorker(ctx, shutdown) })
	background.Go(ctx, func() { retrieval.WarmIntent(ctx) })
	background.Go(ctx, func() {
		if err := db.Ensure(ctx); err != nil && ctx.Err() == nil {
			slog.Warn("Vector index unavailable at startup, retrying on demand", "error", err)
		}
	})
	dumps := make(chan os.Signal, 1)
	signal.Notify(dumps, syscall.SIGUSR1)
	defer signal.Stop(dumps)
	background.Go(ctx, func() {
		for {
			select {
			case <-dumps:
				_ = pprof.Lookup("goroutine").WriteTo(os.Stderr, 1)
			case <-ctx.Done():
				return
			}
		}
	})
	stopped := make(chan error, 1)
	go func() { stopped <- httpServer.Serve(listener) }()
	slog.Info("Pyris listening", "address", listener.Addr())
	select {
	case <-shutdown.Done():
	case err = <-stopped:
		if errors.Is(err, http.ErrServerClosed) {
			err = nil
		}
	}
	// Stop taking requests before waiting for accepted asynchronous work.
	grace, stop := context.WithTimeout(context.Background(), 30*time.Second)
	defer stop()
	if e := httpServer.Shutdown(grace); e != nil {
		_ = httpServer.Close()
	}
	drained := make(chan struct{})
	go func() { app.Drain(); close(drained) }()
	select {
	case <-drained:
	case <-grace.Done():
		telemetry.NotifyRestart(ctx)
	}
	cancel()
	background.Wait()
	<-drained
	return err
}
