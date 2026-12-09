package createreport

import (
	"encoding/json"
	"errors"
	"io"
	"unicode/utf8"
)

const maxBodyBytes = 8192

type input struct {
	problem *string
	comment string
}

func decodeInput(body io.Reader) (input, error) {
	data, err := io.ReadAll(body)
	if err != nil || !utf8.Valid(data) {
		return input{}, errors.New("invalid request body")
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil || fields == nil {
		return input{}, errors.New("expected a JSON object")
	}
	var result input
	for field, raw := range fields {
		var value *string
		if err := json.Unmarshal(raw, &value); err != nil || value == nil {
			return input{}, errors.New("expected a string field")
		}
		switch field {
		case "problem_type":
			result.problem = value
		case "comment":
			result.comment = *value
		default:
			return input{}, errors.New("unexpected report field")
		}
	}
	return result, nil
}
