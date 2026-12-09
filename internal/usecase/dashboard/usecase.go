package dashboard

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/ogrock3t/cleaning-operating-system/internal/domain/report"
	"github.com/ogrock3t/cleaning-operating-system/internal/model"
)

var ErrFilter = errors.New("invalid dashboard filter")

type Repository interface {
	Dashboard(context.Context, model.DashboardFilter) (model.Dashboard, error)
	Overview(context.Context, time.Time, time.Time, *uuid.UUID) (model.Overview, error)
}

type Usecase struct {
	repo       Repository
	now        func() time.Time
	campusZone *time.Location
}

func New(repo Repository, now func() time.Time) (*Usecase, error) {
	zone, err := time.LoadLocation("Europe/Moscow")
	if err != nil {
		return nil, err
	}
	return &Usecase{repo: repo, now: now, campusZone: zone}, nil
}

func (u *Usecase) Execute(ctx context.Context, filter model.DashboardFilter, period string) (model.Dashboard, error) {
	switch filter.Status {
	case "all", "active", "overdue", "new", "working", "completed", "attention":
	default:
		return model.Dashboard{}, ErrFilter
	}

	filter.Location = strings.TrimSpace(filter.Location)
	filter.Limit = 10
	if filter.ProblemType != "" {
		if _, err := report.Normalize(&filter.ProblemType, ""); err != nil {
			return model.Dashboard{}, ErrFilter
		}
	}
	if utf8.RuneCountInString(filter.Location) > 120 || filter.Offset < 0 || filter.Offset > 1000000 {
		return model.Dashboard{}, ErrFilter
	}

	switch period {
	case "today", "week":
		now := u.now().In(u.campusZone)
		today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, u.campusZone)
		from, to := today, today.AddDate(0, 0, 1)
		if period == "week" {
			from = today.AddDate(0, 0, -6)
		}
		filter.From, filter.To = &from, &to
	case "all":
	default:
		return model.Dashboard{}, ErrFilter
	}
	return u.repo.Dashboard(ctx, filter)
}

func (u *Usecase) Overview(ctx context.Context, days int, buildingID *uuid.UUID) (model.Overview, error) {
	if days != 1 && days != 7 && days != 30 {
		return model.Overview{}, ErrFilter
	}
	now := u.now().In(u.campusZone)
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, u.campusZone)
	return u.repo.Overview(ctx, today.AddDate(0, 0, 1-days), today.AddDate(0, 0, 1), buildingID)
}
