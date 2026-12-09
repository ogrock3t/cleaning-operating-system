package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"
	_ "time/tzdata"

	"github.com/ogrock3t/cleaning-operating-system/internal/config"
	"github.com/ogrock3t/cleaning-operating-system/internal/container"
	"github.com/ogrock3t/cleaning-operating-system/internal/infra/postgres"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(os.Args[1:], logger); err != nil {
		logger.Error("CleanOps stopped", "error", err)
		os.Exit(1)
	}
}

func run(args []string, logger *slog.Logger) error {
	command := "serve"
	if len(args) == 1 {
		command = args[0]
	}
	if len(args) > 1 || (command != "serve" && command != "migrate") {
		return fmt.Errorf("usage: cleanops [serve|migrate]")
	}

	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}
	if command == "migrate" {
		if err := postgres.Migrate(cfg.DatabaseURL); err != nil {
			return err
		}
		logger.Info("database schema is up to date")
		return nil
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	startup, cancel := context.WithTimeout(ctx, 30*time.Second)
	app, err := container.New(startup, cfg, logger)
	cancel()
	if err != nil {
		return err
	}
	defer app.Close()

	return app.Run(ctx)
}
