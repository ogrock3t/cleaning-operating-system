package report

import (
	"crypto/sha256"
	"errors"
	"strings"
	"unicode/utf8"
)

type ProblemType string

const (
	Unspecified     ProblemType = "UNSPECIFIED"
	WetFloor        ProblemType = "WET_FLOOR"
	HeavyDirt       ProblemType = "HEAVY_DIRT"
	MissingSupplies ProblemType = "MISSING_SUPPLIES"
	FullBin         ProblemType = "FULL_BIN"
	NormalDirt      ProblemType = "NORMAL_DIRT"
	Other           ProblemType = "OTHER"
)

const MaxCommentLength = 200

// Previously submitted comments may still be replayed with their original request key.
const maxReplayCommentLength = 500

var (
	ErrProblemType         = errors.New("invalid problem type")
	ErrComment             = errors.New("invalid report comment")
	ErrIdempotencyConflict = errors.New("report key already used with different content")
)

type Input struct {
	Problem       ProblemType
	Comment       string
	commentLength int
}

func Normalize(problem *string, comment string) (Input, error) {
	kind := Unspecified
	if problem != nil {
		kind = ProblemType(*problem)
	}
	switch kind {
	case Unspecified, WetFloor, HeavyDirt, MissingSupplies, FullBin, NormalDirt, Other:
	default:
		return Input{}, ErrProblemType
	}
	length := utf8.RuneCountInString(comment)
	if !utf8.ValidString(comment) || length > maxReplayCommentLength || strings.ContainsRune(comment, 0) {
		return Input{}, ErrComment
	}
	return Input{Problem: kind, Comment: strings.TrimSpace(comment), commentLength: length}, nil
}

func (i Input) ValidateNew() error {
	if i.commentLength > MaxCommentLength {
		return ErrComment
	}
	return nil
}

func (i Input) Fingerprint() [32]byte {
	return sha256.Sum256([]byte(string(i.Problem) + "\x00" + i.Comment))
}
