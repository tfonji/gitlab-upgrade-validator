// Package checks defines the pluggable Check interface. Every functional
// test (GitLab-native or external) implements this so the runner treats
// them uniformly — no per-category special-casing like the old bash
// script's separate test_* functions.
package checks

import (
	"context"
	"time"

	"gitlab-upgrade-validator/internal/config"
	"gitlab-upgrade-validator/internal/gitlabclient"
)

type Category string

const (
	CategoryHealth     Category = "health"
	CategoryAuth       Category = "auth"
	CategoryRepository Category = "repository"
	CategoryCICD       Category = "cicd"
	CategoryRegistry   Category = "registry"
	CategoryFeature    Category = "feature"
	CategorySecurity   Category = "security"
	CategoryBackup     Category = "backup"
	CategoryExternal   Category = "external"
)

type Status string

const (
	StatusPass    Status = "PASS"
	StatusFail    Status = "FAIL"
	StatusSkipped Status = "SKIPPED"
)

// Result is the outcome of a single check run.
type Result struct {
	Name      string        `json:"name"`
	Category  Category      `json:"category"`
	Status    Status        `json:"status"`
	Critical  bool          `json:"critical"`
	Details   string        `json:"details"`
	Err       string        `json:"error,omitempty"`
	Duration  time.Duration `json:"duration_ns"`
	Timestamp time.Time     `json:"timestamp"`
}

// Check is implemented by every functional test, GitLab-native or external.
type Check interface {
	Name() string
	Category() Category
	Critical() bool
	// Enabled lets a check opt out based on config (e.g. category toggles,
	// or "skip if TestProjectID is empty") without the runner needing to know why.
	Enabled(cfg *config.Config) bool
	Run(ctx context.Context, client *gitlabclient.Client, cfg *config.Config) Result
}

// Run wraps a Check's execution with timing and panic recovery so one
// misbehaving check can't take down the whole run.
func Run(ctx context.Context, c Check, client *gitlabclient.Client, cfg *config.Config) (res Result) {
	start := time.Now()
	defer func() {
		res.Duration = time.Since(start)
		res.Timestamp = start
		if r := recover(); r != nil {
			res = Result{
				Name: c.Name(), Category: c.Category(), Critical: c.Critical(),
				Status: StatusFail, Err: "panic during check execution",
				Duration: time.Since(start), Timestamp: start,
			}
		}
	}()
	return c.Run(ctx, client, cfg)
}
