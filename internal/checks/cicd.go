package checks

import (
	"context"
	"fmt"

	"gitlab-upgrade-validator/internal/config"
	"gitlab-upgrade-validator/internal/gitlabclient"
)

type PipelineListingCheck struct{}

func (PipelineListingCheck) Name() string                    { return "pipeline listing" }
func (PipelineListingCheck) Category() Category              { return CategoryCICD }
func (PipelineListingCheck) Critical() bool                  { return false }
func (PipelineListingCheck) Enabled(cfg *config.Config) bool { return cfg.Categories.CICD }

func (PipelineListingCheck) Run(ctx context.Context, client *gitlabclient.Client, cfg *config.Config) Result {
	if cfg.TestProjectID == "" {
		return skipNoProject("pipeline listing", CategoryCICD)
	}
	res := Result{Name: "pipeline listing", Category: CategoryCICD}
	count, err := client.CountAll(ctx, "projects/"+cfg.TestProjectID+"/pipelines")
	if err != nil {
		res.Status = StatusFail
		res.Err = err.Error()
		return res
	}
	res.Status = StatusPass
	res.Details = fmt.Sprintf("found %d pipelines", count)
	return res
}

// LatestPipelineCheck fetches the most recent pipeline's status and,
// if found, its jobs — combining what the old script did as two separate
// dependent calls into one check so a missing pipeline doesn't produce a
// confusing second failure for "jobs" when there's nothing to look up.
type LatestPipelineCheck struct{}

func (LatestPipelineCheck) Name() string                    { return "latest pipeline & jobs" }
func (LatestPipelineCheck) Category() Category              { return CategoryCICD }
func (LatestPipelineCheck) Critical() bool                  { return false }
func (LatestPipelineCheck) Enabled(cfg *config.Config) bool { return cfg.Categories.CICD }

func (LatestPipelineCheck) Run(ctx context.Context, client *gitlabclient.Client, cfg *config.Config) Result {
	if cfg.TestProjectID == "" {
		return skipNoProject("latest pipeline & jobs", CategoryCICD)
	}
	res := Result{Name: "latest pipeline & jobs", Category: CategoryCICD}

	// Only the single most recent pipeline is needed here — request just
	// one page of one item (GitLab returns pipelines newest-first by
	// default) instead of walking the entire pipeline history.
	var page []struct {
		ID     int    `json:"id"`
		Status string `json:"status"`
	}
	if err := client.Get(ctx, "projects/"+cfg.TestProjectID+"/pipelines?per_page=1&page=1", &page); err != nil {
		res.Status = StatusFail
		res.Err = err.Error()
		return res
	}
	if len(page) == 0 {
		res.Status = StatusPass
		res.Details = "no pipelines found in test project"
		return res
	}
	latest := page[0]

	jobCount, err := client.CountAll(ctx, fmt.Sprintf("projects/%s/pipelines/%d/jobs", cfg.TestProjectID, latest.ID))
	if err != nil {
		res.Status = StatusFail
		res.Err = err.Error()
		return res
	}

	res.Status = StatusPass
	res.Details = fmt.Sprintf("pipeline #%d status=%s, %d jobs", latest.ID, latest.Status, jobCount)
	return res
}

func BuildCICDChecks() []Check {
	return []Check{
		PipelineListingCheck{},
		LatestPipelineCheck{},
		projectScopedCICD{name: "pipeline schedules access", endpoint: "/pipeline_schedules"},
		projectScopedCICD{name: "project runners access", endpoint: "/runners"},
		RunnerListingCheck{},
	}
}

// projectScopedCICD mirrors projectScopedCheck but tagged CICD category —
// kept separate rather than reusing repository's struct so category stays
// correct without adding a category field to the shared type.
type projectScopedCICD struct {
	name     string
	endpoint string
}

func (c projectScopedCICD) Name() string                    { return c.name }
func (c projectScopedCICD) Category() Category              { return CategoryCICD }
func (c projectScopedCICD) Critical() bool                  { return false }
func (c projectScopedCICD) Enabled(cfg *config.Config) bool { return cfg.Categories.CICD }

func (c projectScopedCICD) Run(ctx context.Context, client *gitlabclient.Client, cfg *config.Config) Result {
	if cfg.TestProjectID == "" {
		return skipNoProject(c.name, CategoryCICD)
	}
	res := Result{Name: c.name, Category: CategoryCICD}
	count, err := client.CountAll(ctx, fmt.Sprintf("projects/%s%s", cfg.TestProjectID, c.endpoint))
	if err != nil {
		res.Status = StatusFail
		res.Err = err.Error()
		return res
	}
	res.Status = StatusPass
	res.Details = fmt.Sprintf("found %d item(s)", count)
	return res
}

// RunnerListingCheck requires admin privileges — expected to fail on
// non-admin tokens, so it's non-critical.
type RunnerListingCheck struct{}

func (RunnerListingCheck) Name() string                    { return "runner listing (admin)" }
func (RunnerListingCheck) Category() Category              { return CategoryCICD }
func (RunnerListingCheck) Critical() bool                  { return false }
func (RunnerListingCheck) Enabled(cfg *config.Config) bool { return cfg.Categories.CICD }

func (RunnerListingCheck) Run(ctx context.Context, client *gitlabclient.Client, _ *config.Config) Result {
	res := Result{Name: "runner listing (admin)", Category: CategoryCICD}
	count, err := client.CountAll(ctx, "runners")
	if err != nil {
		res.Status = StatusFail
		res.Err = "may require admin privileges: " + err.Error()
		return res
	}
	res.Status = StatusPass
	res.Details = fmt.Sprintf("found %d runners", count)
	return res
}
