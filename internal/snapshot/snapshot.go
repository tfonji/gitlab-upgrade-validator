// Package snapshot defines the structured result of a single validation
// run against one GitLab instance.
package snapshot

import (
	"time"

	"gitlab-upgrade-validator/internal/checks"
)

// Snapshot captures GitLab + external-dependency check results from one
// validation run.
type Snapshot struct {
	CapturedAt    time.Time       `json:"captured_at"`
	Label         string          `json:"label"`
	GitLabURL     string          `json:"gitlab_url"`
	GitLabVersion string          `json:"gitlab_version"`
	Results       []checks.Result `json:"results"`
}

// OverallStatus mirrors the old script's healthy/degraded/unhealthy logic,
// but as real Go instead of bash string-matching on test names.
func (s *Snapshot) OverallStatus() string {
	failed := 0
	criticalFailed := 0
	for _, r := range s.Results {
		if r.Status == checks.StatusFail {
			failed++
			if r.Critical {
				criticalFailed++
			}
		}
	}
	switch {
	case criticalFailed > 0:
		return "unhealthy"
	case failed > 0:
		return "degraded"
	default:
		return "healthy"
	}
}
