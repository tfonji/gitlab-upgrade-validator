// Package diff compares two snapshots — before/after an upgrade on the
// same instance, or preprod-vs-prod to predict upgrade impact. This is
// the piece the old bash script had no equivalent of at all.
package diff

import (
	"gitlab-upgrade-validator/internal/checks"
	"gitlab-upgrade-validator/internal/snapshot"
)

type ChangeType string

const (
	Regressed ChangeType = "REGRESSED" // passed in A, failed in B — the important one
	Improved  ChangeType = "IMPROVED"  // failed in A, passed in B
	StillFail ChangeType = "STILL_FAILING"
	Unchanged ChangeType = "UNCHANGED"
	NewCheck  ChangeType = "NEW"     // present in B only
	Removed   ChangeType = "REMOVED" // present in A only
)

type ResultChange struct {
	Name       string          `json:"name"`
	Category   checks.Category `json:"category"`
	ChangeType ChangeType      `json:"change_type"`
	Before     string          `json:"before_status,omitempty"`
	After      string          `json:"after_status,omitempty"`
	Details    string          `json:"details,omitempty"`
}

type Delta struct {
	LabelBefore string         `json:"label_before"`
	LabelAfter  string         `json:"label_after"`
	Changes     []ResultChange `json:"changes"`
	Regressions int            `json:"regression_count"`
}

// Compare produces a Delta from two snapshots, keyed by check Name so it
// works regardless of which instance/run each snapshot came from.
func Compare(before, after *snapshot.Snapshot) *Delta {
	beforeMap := indexByName(before.Results)
	afterMap := indexByName(after.Results)

	seen := map[string]bool{}
	var changes []ResultChange

	for name, b := range beforeMap {
		seen[name] = true
		a, ok := afterMap[name]
		if !ok {
			changes = append(changes, ResultChange{Name: name, Category: b.Category, ChangeType: Removed, Before: string(b.Status)})
			continue
		}
		changes = append(changes, classify(b, a))
	}
	for name, a := range afterMap {
		if !seen[name] {
			changes = append(changes, ResultChange{Name: name, Category: a.Category, ChangeType: NewCheck, After: string(a.Status)})
		}
	}

	d := &Delta{LabelBefore: before.Label, LabelAfter: after.Label, Changes: changes}
	for _, c := range d.Changes {
		if c.ChangeType == Regressed {
			d.Regressions++
		}
	}
	return d
}

func classify(b, a checks.Result) ResultChange {
	rc := ResultChange{Name: b.Name, Category: b.Category, Before: string(b.Status), After: string(a.Status)}
	switch {
	case b.Status == checks.StatusPass && a.Status == checks.StatusFail:
		rc.ChangeType = Regressed
		rc.Details = a.Details + " " + a.Err
	case b.Status == checks.StatusFail && a.Status == checks.StatusPass:
		rc.ChangeType = Improved
	case b.Status == checks.StatusFail && a.Status == checks.StatusFail:
		rc.ChangeType = StillFail
	default:
		rc.ChangeType = Unchanged
	}
	return rc
}

func indexByName(results []checks.Result) map[string]checks.Result {
	m := make(map[string]checks.Result, len(results))
	for _, r := range results {
		m[r.Name] = r
	}
	return m
}
