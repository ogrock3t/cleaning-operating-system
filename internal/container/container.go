package container

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/twmb/franz-go/pkg/kgo"

	"github.com/ogrock3t/cleaning-operating-system/internal/config"
	"github.com/ogrock3t/cleaning-operating-system/internal/domain/account"
	transport "github.com/ogrock3t/cleaning-operating-system/internal/http"
	adminhttp "github.com/ogrock3t/cleaning-operating-system/internal/http/admin"
	"github.com/ogrock3t/cleaning-operating-system/internal/http/middleware"
	"github.com/ogrock3t/cleaning-operating-system/internal/http/public/createreport"
	"github.com/ogrock3t/cleaning-operating-system/internal/http/public/openform"
	pushhttp "github.com/ogrock3t/cleaning-operating-system/internal/http/push"
	sessionhttp "github.com/ogrock3t/cleaning-operating-system/internal/http/session"
	"github.com/ogrock3t/cleaning-operating-system/internal/http/web"
	workerhttp "github.com/ogrock3t/cleaning-operating-system/internal/http/worker"
	"github.com/ogrock3t/cleaning-operating-system/internal/infra/password"
	"github.com/ogrock3t/cleaning-operating-system/internal/infra/postgres"
	"github.com/ogrock3t/cleaning-operating-system/internal/infra/postgres/transaction"
	pushinfra "github.com/ogrock3t/cleaning-operating-system/internal/infra/webpush"
	adminrepo "github.com/ogrock3t/cleaning-operating-system/internal/repository/admin"
	bootstraprepo "github.com/ogrock3t/cleaning-operating-system/internal/repository/bootstrap"
	dashboardrepo "github.com/ogrock3t/cleaning-operating-system/internal/repository/dashboard"
	locationrepo "github.com/ogrock3t/cleaning-operating-system/internal/repository/location"
	outboxrepo "github.com/ogrock3t/cleaning-operating-system/internal/repository/outbox"
	pushrepo "github.com/ogrock3t/cleaning-operating-system/internal/repository/push"
	reportrepo "github.com/ogrock3t/cleaning-operating-system/internal/repository/report"
	sessionrepo "github.com/ogrock3t/cleaning-operating-system/internal/repository/session"
	taskrepo "github.com/ogrock3t/cleaning-operating-system/internal/repository/task"
	workerrepo "github.com/ogrock3t/cleaning-operating-system/internal/repository/worker"
	adminusecase "github.com/ogrock3t/cleaning-operating-system/internal/usecase/admin"
	"github.com/ogrock3t/cleaning-operating-system/internal/usecase/bootstrap"
	"github.com/ogrock3t/cleaning-operating-system/internal/usecase/dashboard"
	"github.com/ogrock3t/cleaning-operating-system/internal/usecase/location/openqr"
	pushusecase "github.com/ogrock3t/cleaning-operating-system/internal/usecase/push"
	reportcreate "github.com/ogrock3t/cleaning-operating-system/internal/usecase/report/create"
	sessionusecase "github.com/ogrock3t/cleaning-operating-system/internal/usecase/session"
	workerusecase "github.com/ogrock3t/cleaning-operating-system/internal/usecase/worker"
	"github.com/ogrock3t/cleaning-operating-system/internal/worker"
)

type App struct {
	logger   *slog.Logger
	server   *http.Server
	db       *pgxpool.Pool
	kafka    *kgo.Client
	consumer *kgo.Client
	jobs     *worker.Jobs
	pushes   *pushusecase.Service
}

func New(ctx context.Context, cfg config.Config, logger *slog.Logger) (*App, error) {
	qrScript, err := web.LoadQRScript()
	if err != nil {
		return nil, err
	}
	staffAssets, err := web.LoadStaffAssets()
	if err != nil {
		return nil, err
	}
	db, err := postgres.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return nil, err
	}

	kafka, err := kgo.NewClient(kgo.SeedBrokers(cfg.KafkaBrokers...), kgo.RecordDeliveryTimeout(6*time.Second), kgo.ProduceRequestTimeout(4*time.Second))
	if err != nil {
		db.Close()
		return nil, fmt.Errorf("configure Kafka client: %w", err)
	}

	consumer, err := kgo.NewClient(kgo.SeedBrokers(cfg.KafkaBrokers...),
		kgo.ConsumerGroup(workerusecase.DispatchConsumer), kgo.ConsumeTopics("cleanops.tasks.v1", "cleanops.workers.v1"),
		kgo.ConsumeResetOffset(kgo.NewOffset().AtStart()), kgo.DisableAutoCommit(), kgo.BlockRebalanceOnPoll())
	if err != nil {
		kafka.Close()
		db.Close()
		return nil, fmt.Errorf("configure Kafka consumer: %w", err)
	}
	transactions := transaction.New(db)
	locations := locationrepo.New(transactions)
	openQR := openform.New(openqr.New(locations), logger)
	outbox := outboxrepo.New(transactions)
	pushRepository := pushrepo.New(transactions)
	proposedKeys, err := pushinfra.GenerateKeys()
	if err != nil {
		consumer.Close()
		kafka.Close()
		db.Close()
		return nil, fmt.Errorf("generate push keys: %w", err)
	}
	pushKeys, err := pushRepository.Keys(ctx, proposedKeys)
	if err != nil {
		consumer.Close()
		kafka.Close()
		db.Close()
		return nil, fmt.Errorf("load push keys: %w", err)
	}
	pushService := pushusecase.New(pushRepository, transactions, pushinfra.New(pushKeys, cfg.PushSubject), pushKeys.Public, logger)

	reports := reportcreate.New(locations, reportrepo.New(transactions), taskrepo.New(transactions), outbox, transactions, time.Now)
	createReport := createreport.New(reports, logger)
	demoEnabled := cfg.LocalDemo && cfg.DemoPassword == account.DemoCleanerPassword
	workerService := workerusecase.New(workerrepo.New(transactions), outbox, locations, transactions, time.Now, demoEnabled)
	sessions := sessionhttp.New(sessionusecase.New(sessionrepo.New(transactions), password.Verify, time.Now), cfg.PublicURL)
	workers := workerhttp.New(workerService)
	dash, err := dashboard.New(dashboardrepo.New(transactions), time.Now)
	if err != nil {
		consumer.Close()
		kafka.Close()
		db.Close()
		return nil, fmt.Errorf("configure administrator dashboard: %w", err)
	}
	repository := bootstraprepo.New(transactions)
	var demoQR http.HandlerFunc
	var refillDemo func(context.Context) error
	if demoEnabled {
		refillDemo = func(ctx context.Context) error { return bootstrap.RefillDemoTasks(ctx, repository, reports) }
	}
	if cfg.LocalDemo {
		demoQR = openQR.Demo(repository.DemoQR)
	}
	limiter := middleware.NewReportLimiter(cfg.ReportsPerMinute, time.Now)
	app := &App{
		logger: logger,
		pushes: pushService,
		server: &http.Server{
			Addr:              cfg.HTTPAddr,
			Handler:           transport.NewRouter(db.Ping, openQR, createReport, qrScript, limiter, staffAssets, sessions, workers, adminhttp.Dashboard(dash), adminhttp.Overview(dash), demoQR, adminhttp.NewManagement(adminusecase.New(adminrepo.New(transactions, cfg.PublicURL.String()), transactions, outbox, password.Hash, time.Now), cfg.PublicURL.String()), pushhttp.New(pushService)),
			ReadHeaderTimeout: 5 * time.Second,
			ReadTimeout:       10 * time.Second,
			WriteTimeout:      15 * time.Second,
			IdleTimeout:       60 * time.Second,
		},
		db:    db,
		kafka: kafka, consumer: consumer,
		jobs: worker.New(transactions, outbox, kafka, consumer, workerService, refillDemo, logger, pushService),
	}

	if err := bootstrap.Run(ctx, repository, transactions, password.Hash, bootstrap.Options{
		AdminLogin: cfg.AdminLogin, AdminPassword: cfg.AdminPassword,
		DemoData: cfg.DemoData, DemoPassword: cfg.DemoPassword,
	}); err != nil {
		app.Close()
		return nil, fmt.Errorf("bootstrap database: %w", err)
	}

	if refillDemo != nil {
		if err := refillDemo(ctx); err != nil {
			app.Close()
			return nil, err
		}
	}
	return app, nil
}

func (a *App) Run(ctx context.Context) error {
	listener, err := net.Listen("tcp", a.server.Addr)
	if err != nil {
		return fmt.Errorf("listen for HTTP: %w", err)
	}
	a.logger.Info("HTTP server listening", "address", listener.Addr().String())
	ctx, stopJobs := context.WithCancel(ctx)
	var jobs sync.WaitGroup
	for _, run := range []func(context.Context){a.jobs.Relay, a.jobs.Consume, a.jobs.Schedule, a.pushes.Run} {
		jobs.Go(func() { run(ctx) })
	}
	defer func() {
		stopJobs()
		jobs.Wait()
	}()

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
	a.consumer.Close()
	a.kafka.Close()
	a.db.Close()
}
