package building

import (
	"cmp"
	"fmt"
	"slices"
	"time"
)

type Hours struct {
	Weekday int // ISO weekday, Monday is 1.
	Opens   int // Minutes after midnight.
	Closes  int
}

type Schedule struct {
	zone  *time.Location
	byDay [7][]Hours
}

func NewSchedule(zoneName string, hours []Hours) (Schedule, error) {
	zone, err := time.LoadLocation(zoneName)
	if err != nil {
		return Schedule{}, fmt.Errorf("load building time zone: %w", err)
	}
	if len(hours) == 0 {
		return Schedule{}, fmt.Errorf("building has no opening hours")
	}
	schedule := Schedule{zone: zone}
	for _, window := range hours {
		if window.Weekday < 1 || window.Weekday > 7 || window.Opens < 0 || window.Closes > 1440 || window.Opens >= window.Closes {
			return Schedule{}, fmt.Errorf("invalid building opening hours")
		}
		index := window.Weekday - 1
		schedule.byDay[index] = append(schedule.byDay[index], window)
	}
	for _, windows := range schedule.byDay {
		slices.SortFunc(windows, func(a, b Hours) int { return cmp.Compare(a.Opens, b.Opens) })
		for i := 1; i < len(windows); i++ {
			if windows[i].Opens < windows[i-1].Closes {
				return Schedule{}, fmt.Errorf("overlapping building opening hours")
			}
		}
	}
	return schedule, nil
}

func isoIndex(day time.Weekday) int {
	return (int(day) + 6) % 7
}

func (s Schedule) Deadline(start time.Time, minutes int) time.Time {
	remaining := time.Duration(minutes) * time.Minute
	for cursor := start.UTC(); ; {
		local := cursor.In(s.zone)
		_, offsetSeconds := local.Zone()
		_, nextOffset := local.ZoneBounds()
		offset := time.Duration(offsetSeconds) * time.Second
		year, month, day := local.Date()
		midnight := time.Date(year, month, day, 0, 0, 0, 0, time.UTC).Add(-offset)
		until := midnight.Add(24 * time.Hour)
		// Split at clock changes so skipped wall minutes contribute zero and repeated minutes count twice.
		if !nextOffset.IsZero() && nextOffset.Before(until) {
			until = nextOffset.UTC()
		}

		for _, window := range s.byDay[isoIndex(local.Weekday())] {
			open := midnight.Add(time.Duration(window.Opens) * time.Minute)
			close := midnight.Add(time.Duration(window.Closes) * time.Minute)
			if open.Before(cursor) {
				open = cursor
			}
			if close.After(until) {
				close = until
			}
			if !close.After(open) {
				continue
			}
			available := close.Sub(open)
			if remaining <= available {
				return open.Add(remaining)
			}
			remaining -= available
		}
		cursor = until
	}
}

func (s Schedule) IsOpenAt(at time.Time) bool {
	local := at.In(s.zone)
	minute := local.Hour()*60 + local.Minute()
	for _, interval := range s.byDay[isoIndex(local.Weekday())] {
		if interval.Opens <= minute && minute < interval.Closes {
			return true
		}
	}
	return false
}
