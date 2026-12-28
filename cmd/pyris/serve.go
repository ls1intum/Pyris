package main

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"runtime/pprof"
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
	"github.com/ls1intum/Pyris/internal/watchdog"
)

func serve(shutdown context.Context, cfg *config.Config, address string) error {
	if err := api.CompileSchemas(); err != nil {
		return err
	}
	listener, err := net.Listen("tcp", address)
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
	ctx = watchdog.WithContext(ctx, cfg.WatchdogEnabled)
	db := vector.New(cfg.Weaviate, client)
	defer db.Close()
	models := llm.New(cfg, client)
	retrieval := search.New(cfg, db, models)
	defer retrieval.Close()
	application := server.New(ctx, cfg, client, tutor.New(models, retrieval), ingest.New(cfg, db, models), retrieval, db.Ready)
	httpServer := &http.Server{
		Handler: application.Handler(), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 90 * time.Second,
		BaseContext: func(net.Listener) context.Context { return ctx },
	}

	var background guard.WaitGroup
	background.Go(ctx, func() { application.RunWorker(ctx, shutdown) })
	background.Go(ctx, func() { retrieval.WarmUp(ctx) })
	background.Go(ctx, func() {
		if err := db.EnsureSchema(ctx); err != nil && ctx.Err() == nil {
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
	if shutdownErr := httpServer.Shutdown(grace); shutdownErr != nil {
		_ = httpServer.Close()
	}
	drained := make(chan struct{})
	go func() { application.Drain(); close(drained) }()
	select {
	case <-drained:
	case <-grace.Done():
		watchdog.NotifyOpenRuns(ctx)
	}
	cancel()
	background.Wait()
	<-drained
	return err
}
