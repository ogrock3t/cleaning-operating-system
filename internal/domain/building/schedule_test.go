package building

import (
	"testing"
	"time"
)

func TestDeadlineCountsOnlyOpenMinutes(t *testing.T) {
	schedule, err := NewSchedule("Europe/Moscow", []Hours{{4, 9 * 60, 18 * 60}, {5, 9 * 60, 18 * 60}})
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name, from, want string
	}{
		{"across closing", "2026-12-03T14:58:00Z", "2026-12-04T06:03:00Z"},
		{"at closing", "2026-12-03T15:00:00Z", "2026-12-04T06:05:00Z"},
		{"at opening", "2026-12-04T06:00:00Z", "2026-12-04T06:05:00Z"},
	} {
		t.Run(test.name, func(t *testing.T) {
			from := parseTime(t, test.from)
			if got := schedule.Deadline(from, 5); !got.Equal(parseTime(t, test.want)) {
				t.Fatalf("deadline = %s, want %s", got, test.want)
			}
		})
	}
}

func TestDeadlineUsesElapsedMinutesAcrossOffsetChanges(t *testing.T) {
	for _, test := range []struct {
		name, from, want string
		window           Hours
	}{
		{"skipped hour", "2026-03-08T06:58:00Z", "2026-03-08T07:03:00Z", Hours{7, 115, 190}},
		{"repeated hour", "2026-11-01T05:58:00Z", "2026-11-01T06:03:00Z", Hours{7, 60, 120}},
	} {
		t.Run(test.name, func(t *testing.T) {
			schedule, err := NewSchedule("America/New_York", []Hours{test.window})
			if err != nil {
				t.Fatal(err)
			}
			if got := schedule.Deadline(parseTime(t, test.from), 5); !got.Equal(parseTime(t, test.want)) {
				t.Fatalf("deadline = %s, want %s", got, test.want)
			}
		})
	}
}

func parseTime(t *testing.T, value string) time.Time {
	t.Helper()
	parsed, err := time.Parse(time.RFC3339, value)
	if err != nil {
		t.Fatal(err)
	}
	return parsed
}
