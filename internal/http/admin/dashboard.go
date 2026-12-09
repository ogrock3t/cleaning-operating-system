package admin

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/google/uuid"
	"github.com/ogrock3t/cleaning-operating-system/internal/http/domainerror"
	"github.com/ogrock3t/cleaning-operating-system/internal/http/session"
	"github.com/ogrock3t/cleaning-operating-system/internal/model"
	"github.com/ogrock3t/cleaning-operating-system/internal/usecase/dashboard"
)

func Dashboard(usecase *dashboard.Usecase) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		status, period := query.Get("status"), query.Get("period")
		if status == "" {
			status = "all"
		}
		if period == "" {
			period = "today"
		}
		offset := 0
		if query.Has("offset") {
			var err error
			offset, err = strconv.Atoi(query.Get("offset"))
			if err != nil {
				domainerror.Invalid(w, r, "Проверьте параметры списка заявок.")
				return
			}
		}
		filter := model.DashboardFilter{Status: status, Location: query.Get("location"), ProblemType: query.Get("problem_type"), Offset: offset}
		if value := query.Get("building_id"); value != "" {
			id, err := uuid.Parse(value)
			if err != nil {
				domainerror.Invalid(w, r, "Проверьте корпус.")
				return
			}
			filter.BuildingID = &id
		}
		if scope := session.Current(r).User.BuildingID; scope != nil {
			if filter.BuildingID != nil && *filter.BuildingID != *scope {
				domainerror.Write(w, r, domainerror.Problem{Status: 403, Code: "FORBIDDEN", Message: "Доступен только ваш корпус."})
				return
			}
			filter.BuildingID = scope
		}
		switch query.Get("sort") {
		case "", "newest":
		case "oldest":
			filter.OldestFirst = true
		default:
			domainerror.Invalid(w, r, "Проверьте порядок заявок.")
			return
		}
		result, err := usecase.Execute(r.Context(), filter, period)
		switch {
		case errors.Is(err, dashboard.ErrFilter):
			domainerror.Invalid(w, r, "Проверьте параметры списка заявок.")
		case err != nil:
			domainerror.Server(w, r, err)
		default:
			domainerror.JSON(w, http.StatusOK, result)
		}
	}
}

func Overview(usecase *dashboard.Usecase) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		days := 7
		if value := r.URL.Query().Get("days"); value != "" {
			var err error
			days, err = strconv.Atoi(value)
			if err != nil {
				domainerror.Invalid(w, r, "Выберите период статистики.")
				return
			}
		}

		scope := session.Current(r).User.BuildingID
		buildingID := scope
		if raw := r.URL.Query().Get("building_id"); raw != "" {
			id, err := uuid.Parse(raw)
			if err != nil {
				domainerror.Invalid(w, r, "Проверьте корпус.")
				return
			}
			if scope != nil && *scope != id {
				domainerror.Write(w, r, domainerror.Problem{Status: 403, Code: "FORBIDDEN", Message: "Доступен только ваш корпус."})
				return
			}
			buildingID = &id
		}
		result, err := usecase.Overview(r.Context(), days, buildingID)
		switch {
		case errors.Is(err, dashboard.ErrFilter):
			domainerror.Invalid(w, r, "Выберите период статистики.")
		case err != nil:
			domainerror.Server(w, r, err)
		default:
			domainerror.JSON(w, http.StatusOK, result)
		}
	}
}
