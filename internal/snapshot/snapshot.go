// Package snapshot defines the structured state capture that powers both
// use cases: point-in-time validation (just look at Results) and
// pre/post-upgrade comparison (diff two Snapshots). This is the key
// structural difference from the old bash script, which only ever
// produced a flat pass/fail log with no notion of "state" to compare.
package snapshot

import (
	"encoding/json"
	"os"
	"time"

	"gitlab-upgrade-validator/internal/checks"
)

// Snapshot captures GitLab + external-dependency state at a point in time.
type Snapshot struct {
	CapturedAt    time.Time       `json:"captured_at"`
	Label         string          `json:"label"` // e.g. "preprod-pre-upgrade", "prod-post-upgrade"
	GitLabURL     string          `json:"gitlab_url"`
	GitLabVersion string          `json:"gitlab_version"`
	Results       []checks.Result `json:"results"`

	// State fields used specifically for diffing, beyond pass/fail —
	// e.g. settings values, integration presence, webhook lists.
	// Kept as a generic map so new state fields don't require schema
	// changes; diff.Compare walks this structurally.
	State map[string]interface{} `json:"state,omitempty"`
}

func Save(s *Snapshot, path string) error {
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0644)
}

func Load(path string) (*Snapshot, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var s Snapshot
	if err := json.Unmarshal(data, &s); err != nil {
		return nil, err
	}
	return &s, nil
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
