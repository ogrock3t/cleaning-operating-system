package admin

import (
	"errors"
	"fmt"
	"github.com/google/uuid"
	"github.com/ogrock3t/cleaning-operating-system/internal/domain/account"
	"github.com/ogrock3t/cleaning-operating-system/internal/domain/building"
	"github.com/ogrock3t/cleaning-operating-system/internal/model"
	"regexp"
	"strings"
	"unicode/utf8"
)

var (
	ErrInvalid   = errors.New("invalid admin input")
	ErrNotFound  = errors.New("admin entity not found")
	ErrForbidden = errors.New("outside administrator scope")
	ErrConflict  = errors.New("admin change conflicts with current state")
)

func Conflict(message string) error { return fmt.Errorf("%w: %s", ErrConflict, message) }
func Invalid(message string) error  { return fmt.Errorf("%w: %s", ErrInvalid, message) }
func Scope(user model.StaffUser, buildingID uuid.UUID) error {
	if user.Role != "ADMIN" || (user.BuildingID != nil && *user.BuildingID != buildingID) {
		return ErrForbidden
	}
	return nil
}
func Label(value string, max int) bool {
	return strings.TrimSpace(value) != "" && utf8.RuneCountInString(value) <= max
}

var clock = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$`)

func Minute(value string, closing bool) (int, error) {
	if closing && value == "24:00" {
		return 1440, nil
	}
	if !clock.MatchString(value) {
		return 0, Invalid("Укажите время в формате ЧЧ:ММ.")
	}
	var h, m int
	fmt.Sscanf(value, "%d:%d", &h, &m)
	return h*60 + m, nil
}
func Building(input model.BuildingInput) error {
	if !Label(input.Name, 200) || !Label(input.TimeZone, 100) || len(input.Hours) > 100 {
		return Invalid("Проверьте название и часовой пояс корпуса.")
	}
	hours := make([]building.Hours, 0, len(input.Hours))
	for _, h := range input.Hours {
		opens, err := Minute(h.Opens, false)
		if err != nil {
			return err
		}
		closes, err := Minute(h.Closes, true)
		if err != nil {
			return err
		}
		hours = append(hours, building.Hours{Weekday: h.Weekday, Opens: opens, Closes: closes})
	}
	if _, err := building.NewSchedule(input.TimeZone, hours); err != nil {
		return Invalid("Проверьте расписание: нужны рабочие интервалы без пересечений и действующий часовой пояс.")
	}
	return nil
}
func User(input model.UserInput, creating bool) error {
	if !Label(input.Name, 200) || (input.Role != "ADMIN" && input.Role != "WORKER") || (input.Role == "WORKER" && (input.BuildingID == nil || *input.BuildingID == uuid.Nil)) {
		return Invalid("Укажите имя, роль и корпус сотрудника.")
	}
	if creating && (!account.ValidLogin(input.Login) || !Password(input.Password)) {
		return Invalid("Укажите корректный логин и пароль от 4 до 128 символов.")
	}
	return nil
}
func Password(value string) bool { n := utf8.RuneCountInString(value); return n >= 4 && n <= 128 }
func Action(input model.AdminTaskAction) error {
	if input.ExpectedVersion < 1 {
		return Invalid("Обновите карточку заявки.")
	}
	switch input.Action {
	case "REQUEUE", "CANCEL":
	case "SET_PRIORITY":
		if input.Priority == nil || !Priority(*input.Priority) {
			return Invalid("Выберите приоритет.")
		}
	default:
		return Invalid("Неизвестное действие.")
	}
	reasonRequired := input.Action == "REQUEUE" || input.Action == "CANCEL"
	if reasonRequired && (input.Reason == nil || !Label(*input.Reason, 500)) {
		return Invalid("Укажите причину длиной до 500 символов.")
	}
	if !reasonRequired && input.Reason != nil || (input.Action != "SET_PRIORITY" && input.Priority != nil) || (input.Action != "ASSIGN" && input.Action != "REASSIGN" && input.WorkerID != nil) {
		return Invalid("Проверьте параметры действия.")
	}
	return nil
}
func Priority(s string) bool {
	return s == "CRITICAL" || s == "HIGH" || s == "MEDIUM" || s == "STANDARD"
}
