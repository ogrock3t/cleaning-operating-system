package bootstrap

import (
	"context"
	"fmt"
	"time"

	"github.com/ogrock3t/cleaning-operating-system/internal/domain/account"
)

type Options struct {
	AdminLogin, AdminPassword string
	DemoData                  bool
	DemoPassword              string
}

func Run(ctx context.Context, repo Repository, transactions Transactions, hash func(string) (string, error), options Options) error {
	if options.AdminLogin == "" && !options.DemoData {
		return nil
	}

	var adminHash, demoHash, campusAdminHash string
	if options.AdminLogin != "" {
		result, err := hash(options.AdminPassword)
		if err != nil {
			return err
		}
		adminHash = result
	}
	var start, end time.Time
	if options.DemoData {
		result, err := hash(options.DemoPassword)
		if err != nil {
			return err
		}
		demoHash = result
		campusAdminHash, err = hash(account.DemoAdminPassword)
		if err != nil {
			return err
		}
		zone, err := time.LoadLocation("Europe/Moscow")
		if err != nil {
			return fmt.Errorf("load demo time zone: %w", err)
		}
		now := time.Now().In(zone)
		start = time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, zone)
		end = start.AddDate(0, 0, 1)
	}

	return transactions.WithinTransaction(ctx, func(ctx context.Context) error {
		if options.AdminLogin != "" {
			if err := repo.EnsureAdministrator(ctx, options.AdminLogin, adminHash); err != nil {
				return err
			}
		}
		if options.DemoData {
			if err := repo.EnsureDemo(ctx, demoHash, campusAdminHash, options.DemoPassword == account.DemoCleanerPassword, start, end); err != nil {
				return err
			}
		}
		return nil
	})
}
