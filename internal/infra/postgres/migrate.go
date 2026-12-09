package postgres

import (
	"errors"
	"fmt"
	"net/url"

	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/pgx/v5"
	"github.com/golang-migrate/migrate/v4/source/iofs"

	"github.com/ogrock3t/cleaning-operating-system/migrations"
)

func Migrate(dsn string) (err error) {
	databaseURL, err := url.Parse(dsn)
	if err != nil {
		return fmt.Errorf("parse PostgreSQL URL: %w", err)
	}
	databaseURL.Scheme = "pgx5"

	source, err := iofs.New(migrations.Files, ".")
	if err != nil {
		return fmt.Errorf("open migration sources: %w", err)
	}

	runner, err := migrate.NewWithSourceInstance("iofs", source, databaseURL.String())
	if err != nil {
		return fmt.Errorf("open migration runner: %w", errors.Join(err, source.Close()))
	}
	defer func() {
		sourceErr, dbErr := runner.Close()
		err = errors.Join(err, sourceErr, dbErr)
	}()

	if err := runner.Up(); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		return fmt.Errorf("apply PostgreSQL migrations: %w", err)
	}
	return nil
}
