package task

import "github.com/ogrock3t/cleaning-operating-system/internal/domain/report"

const (
	Critical = "CRITICAL"
	High     = "HIGH"
	Medium   = "MEDIUM"
	Standard = "STANDARD"
)

func InitialPolicy(problem report.ProblemType) (priority string, reactionMinutes int) {
	switch problem {
	case report.WetFloor:
		return Critical, 5
	case report.HeavyDirt:
		return High, 10
	case report.MissingSupplies, report.FullBin:
		return Medium, 20
	default:
		return Standard, 30
	}
}
