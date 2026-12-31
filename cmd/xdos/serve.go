package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"xdos/internal/api"
	"xdos/internal/config"
	"xdos/internal/console"
	"xdos/internal/db"
)

// runServe starts the http server on the deployment's settings and stops it
// when the context does.
func runServe(ctx context.Context, args []string) error {
	if len(args) > 0 {
		return exitError{code: 2, msg: "usage: xdos serve"}
	}

	cfg, err := config.LoadServe()
	if err != nil {
		return err
	}
	pool, err := db.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	if err := db.ApplySchema(ctx, pool); err != nil {
		return err
	}

	// The key the values this deployment stores are kept under. Without one
	// they are stored as they are given, and the console says so beside each
	// of them, because what that answers is what a backup of this database
	// would hand somebody.
	sealer, err := console.NewSealer(cfg.SecretKey, cfg.SecretKeyOld)
	if err != nil {
		return err
	}

	handler, err := api.New(cfg, pool, sealer)
	if err != nil {
		return err
	}

	srv := &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	errs := make(chan error, 1)
	go func() {
		slog.Info("api listening", "addr", cfg.ListenAddr, "tenant", cfg.Tenant, "contract", api.SchemaContract, "chat_key_in_env", cfg.GeminiAPIKey != "")
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errs <- err
		}
	}()

	select {
	case err := <-errs:
		return err
	case <-ctx.Done():
	}

	slog.Info("api stopping")
	shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
	defer cancel()
	return srv.Shutdown(shutdownCtx)
}
