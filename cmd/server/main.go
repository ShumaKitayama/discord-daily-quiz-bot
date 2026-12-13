package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"cloud.google.com/go/firestore"

	"discord-daily-quiz-bot/internal/auth"
	"discord-daily-quiz-bot/internal/config"
	"discord-daily-quiz-bot/internal/discord"
	"discord-daily-quiz-bot/internal/handler"
	"discord-daily-quiz-bot/internal/store"
	"discord-daily-quiz-bot/internal/util"
)

func main() {
	logger := util.NewLogger()
	slog.SetDefault(logger)
	if err := run(logger); err != nil {
		logger.Error("fatal", "error", err)
		os.Exit(1)
	}
}

func run(logger *slog.Logger) error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}
	if cfg.DisableCronAuth {
		logger.Warn("DISABLE_CRON_AUTH=true: /cron/tick authentication is disabled (local development only)")
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	fsClient, err := firestore.NewClient(ctx, cfg.ProjectID)
	if err != nil {
		return fmt.Errorf("firestore client: %w", err)
	}
	defer fsClient.Close()

	h := handler.New(store.NewFirestore(fsClient), discord.NewClient(cfg.BotToken, "", nil), logger)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	})
	mux.Handle("POST /interactions", discord.VerifyMiddleware(cfg.PublicKey, http.HandlerFunc(h.HandleInteractions)))
	mux.Handle("POST /cron/tick", auth.OIDCMiddleware(cfg.CloudRunURL, cfg.SchedulerSAEmail, cfg.DisableCronAuth, nil, http.HandlerFunc(h.HandleCronTick)))

	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      60 * time.Second,
	}
	errCh := make(chan error, 1)
	go func() {
		logger.Info("server listening", "addr", srv.Addr)
		errCh <- srv.ListenAndServe()
	}()

	select {
	case err := <-errCh:
		if !errors.Is(err, http.ErrServerClosed) {
			return fmt.Errorf("listen: %w", err)
		}
	case <-ctx.Done():
		logger.Info("shutting down")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			return fmt.Errorf("shutdown: %w", err)
		}
	}
	return nil
}
