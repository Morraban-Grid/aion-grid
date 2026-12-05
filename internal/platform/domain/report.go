package domain

// Status is the overall state reported by a role.
type Status string

// CheckStatus is the state of one dependency.
type CheckStatus string

// The possible values (ADR-0079).
const (
	StatusOK          Status      = "ok"
	StatusUnavailable Status      = "unavailable"
	CheckOK           CheckStatus = "ok"
	CheckUnreachable  CheckStatus = "unreachable"
)

// Report is the readiness of a role.
type Report struct {
	Status Status
	Checks map[string]CheckStatus
}

// NewReport builds a report from the result of each check. A role that is stopping is unavailable
// even when its dependencies are fine.
func NewReport(reachable map[string]bool, stopping bool) Report {
	report := Report{Status: StatusOK, Checks: make(map[string]CheckStatus, len(reachable))}
	for name, ok := range reachable {
		report.Checks[name] = CheckOK
		if !ok {
			report.Checks[name] = CheckUnreachable
			report.Status = StatusUnavailable
		}
	}
	if stopping {
		report.Status = StatusUnavailable
	}
	return report
}
