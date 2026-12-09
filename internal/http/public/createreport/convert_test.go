package createreport

import (
	"strings"
	"testing"
)

func TestDecodeOptionalReportFields(t *testing.T) {
	empty, err := decodeInput(strings.NewReader("{}"))
	if err != nil || empty.problem != nil || empty.comment != "" {
		t.Fatalf("empty report: %+v, %v", empty, err)
	}
	got, err := decodeInput(strings.NewReader(`{"problem_type":"WET_FLOOR","comment":"Мокро"}`))
	if err != nil || got.problem == nil || *got.problem != "WET_FLOOR" || got.comment != "Мокро" {
		t.Fatalf("filled report: %+v, %v", got, err)
	}
}

func TestDecodeRejectsInvalidReportFields(t *testing.T) {
	for _, body := range []string{
		`null`, `[]`, `{} {}`, `{"location_id":"another room"}`,
		`{"Problem_Type":"WET_FLOOR"}`, `{"problem_type":null}`, `{"comment":100}`,
	} {
		if _, err := decodeInput(strings.NewReader(body)); err == nil {
			t.Errorf("accepted %s", body)
		}
	}
}
