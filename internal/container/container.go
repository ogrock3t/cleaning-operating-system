package container

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/twmb/franz-go/pkg/kgo"

	"github.com/ogrock3t/cleaning-operating-system/internal/config"
	transport "github.com/ogrock3t/cleaning-operating-system/internal/http"
	"github.com/ogrock3t/cleaning-operating-system/internal/infra/password"
	"github.com/ogrock3t/cleaning-operating-system/internal/infra/postgres"
	"github.com/ogrock3t/cleaning-operating-system/internal/infra/postgres/transaction"
	bootstraprepo "github.com/ogrock3t/cleaning-operating-system/internal/repository/bootstrap"
	"github.com/ogrock3t/cleaning-operating-system/internal/usecase/bootstrap"
)

type App struct {
	logger *slog.Logger
	server *http.Server
	db     *pgxpool.Pool
	kafka  *kgo.Client
}

func New(ctx context.Context, cfg config.Config, logger *slog.Logger) (*App, error) {
	db, err := postgres.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return nil, err
	}

	kafka, err := kgo.NewClient(kgo.SeedBrokers(cfg.KafkaBrokers...))
	if err != nil {
		db.Close()
		return nil, fmt.Errorf("configure Kafka client: %w", err)
	}

	app := &App{
		logger: logger,
		server: &http.Server{
			Addr:              cfg.HTTPAddr,
			Handler:           transport.NewRouter(db.Ping),
			ReadHeaderTimeout: 5 * time.Second,
			ReadTimeout:       10 * time.Second,
			WriteTimeout:      15 * time.Second,
			IdleTimeout:       60 * time.Second,
		},
		db:    db,
		kafka: kafka,
	}

	transactions := transaction.New(db)
	repository := bootstraprepo.New(transactions)
	if err := bootstrap.Run(ctx, repository, transactions, password.Hash, bootstrap.Options{
		AdminLogin: cfg.AdminLogin, AdminPassword: cfg.AdminPassword,
		DemoData: cfg.DemoData, DemoPassword: cfg.DemoPassword,
	}); err != nil {
		app.Close()
		return nil, fmt.Errorf("bootstrap database: %w", err)
	}

	return app, nil
}

func (a *App) Run(ctx context.Context) error {
	listener, err := net.Listen("tcp", a.server.Addr)
	if err != nil {
		return fmt.Errorf("listen for HTTP: %w", err)
	}
	a.logger.Info("HTTP server listening", "address", listener.Addr().String())

	result := make(chan error, 1)
	go func() { result <- a.server.Serve(listener) }()

	select {
	case err := <-result:
		return fmt.Errorf("serve HTTP: %w", err)
	case <-ctx.Done():
		a.logger.Info("stopping HTTP server")
		stopCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := a.server.Shutdown(stopCtx); err != nil {
			return errors.Join(fmt.Errorf("shut down HTTP: %w", err), a.server.Close())
		}
		if err := <-result; !errors.Is(err, http.ErrServerClosed) {
			return fmt.Errorf("serve HTTP: %w", err)
		}
		return nil
	}
}

func (a *App) Close() {
	a.kafka.Close()
	a.db.Close()
}
