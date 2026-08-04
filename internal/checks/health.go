package checks

import (
	"context"
	"fmt"

	"gitlab-upgrade-validator/internal/config"
	"gitlab-upgrade-validator/internal/gitlabclient"
)

// HealthEndpointCheck validates a single GitLab health/readiness/liveness
// path. Registered once per path (see BuildHealthChecks) rather than one
// big function looping a hardcoded list, so results show up individually
// in reports instead of being collapsed into one pass/fail.
type HealthEndpointCheck struct {
	Path string
}

func (c HealthEndpointCheck) Name() string                    { return fmt.Sprintf("health endpoint %s", c.Path) }
func (c HealthEndpointCheck) Category() Category              { return CategoryHealth }
func (c HealthEndpointCheck) Critical() bool                  { return true }
func (c HealthEndpointCheck) Enabled(cfg *config.Config) bool { return cfg.Categories.Health }

func (c HealthEndpointCheck) Run(ctx context.Context, client *gitlabclient.Client, _ *config.Config) Result {
	res := Result{Name: c.Name(), Category: c.Category(), Critical: c.Critical()}
	status, err := client.PingHealth(ctx, c.Path)
	if err != nil {
		res.Status = StatusFail
		res.Err = err.Error()
		return res
	}
	if status != 200 {
		res.Status = StatusFail
		res.Details = fmt.Sprintf("HTTP %d", status)
		return res
	}
	res.Status = StatusPass
	res.Details = fmt.Sprintf("HTTP %d", status)
	return res
}

func BuildHealthChecks() []Check {
	paths := []string{"/-/health", "/-/readiness", "/-/liveness"}
	out := make([]Check, 0, len(paths))
	for _, p := range paths {
		out = append(out, HealthEndpointCheck{Path: p})
	}
	return out
}

// Registry is the full set of built-in (non-external) checks. New checks
// get added here — the runner and reporting layers need no changes.
func Registry() []Check {
	var all []Check
	all = append(all, BuildHealthChecks()...)
	all = append(all, BuildAllExtras()...)
	return all
}
