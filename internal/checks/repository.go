package checks

import (
	"context"
	"fmt"

	"gitlab-upgrade-validator/internal/config"
	"gitlab-upgrade-validator/internal/gitlabclient"
)

// skipNoProject returns a SKIPPED result for checks that need
// cfg.TestProjectID but none was configured — mirrors the old script's
// "No test project configured, skipping..." warnings, but as a visible
// result row instead of a log line that's easy to miss.
func skipNoProject(name string, cat Category) Result {
	return Result{Name: name, Category: cat, Status: StatusSkipped, Details: "no test_project_id configured"}
}

// --- Project listing (instance-wide, no project ID needed) ---

type ProjectListingCheck struct{}

func (ProjectListingCheck) Name() string                    { return "project listing" }
func (ProjectListingCheck) Category() Category              { return CategoryRepository }
func (ProjectListingCheck) Critical() bool                  { return false }
func (ProjectListingCheck) Enabled(cfg *config.Config) bool { return cfg.Categories.Repository }

func (ProjectListingCheck) Run(ctx context.Context, client *gitlabclient.Client, _ *config.Config) Result {
	res := Result{Name: "project listing", Category: CategoryRepository}
	count, err := client.CountAll(ctx, "projects")
	if err != nil {
		res.Status = StatusFail
		res.Err = err.Error()
		return res
	}
	res.Status = StatusPass
	res.Details = fmt.Sprintf("found %d projects (all pages)", count)
	return res
}

// --- Project-scoped checks (require TestProjectID) ---

type projectScopedCheck struct {
	name     string
	endpoint string // relative to projects/{id}/
	critical bool
}

func (c projectScopedCheck) Name() string                    { return c.name }
func (c projectScopedCheck) Category() Category              { return CategoryRepository }
func (c projectScopedCheck) Critical() bool                  { return c.critical }
func (c projectScopedCheck) Enabled(cfg *config.Config) bool { return cfg.Categories.Repository }

func (c projectScopedCheck) Run(ctx context.Context, client *gitlabclient.Client, cfg *config.Config) Result {
	if cfg.TestProjectID == "" {
		return skipNoProject(c.name, CategoryRepository)
	}
	res := Result{Name: c.name, Category: CategoryRepository, Critical: c.critical}
	endpoint := fmt.Sprintf("projects/%s%s", cfg.TestProjectID, c.endpoint)
	count, err := client.CountAll(ctx, endpoint)
	if err != nil {
		res.Status = StatusFail
		res.Err = err.Error()
		return res
	}
	res.Status = StatusPass
	res.Details = fmt.Sprintf("found %d item(s)", count)
	return res
}

// --- Project retrieval (single object, not a list) ---

type ProjectRetrievalCheck struct{}

func (ProjectRetrievalCheck) Name() string                    { return "specific project retrieval" }
func (ProjectRetrievalCheck) Category() Category              { return CategoryRepository }
func (ProjectRetrievalCheck) Critical() bool                  { return true }
func (ProjectRetrievalCheck) Enabled(cfg *config.Config) bool { return cfg.Categories.Repository }

func (ProjectRetrievalCheck) Run(ctx context.Context, client *gitlabclient.Client, cfg *config.Config) Result {
	if cfg.TestProjectID == "" {
		return skipNoProject("specific project retrieval", CategoryRepository)
	}
	res := Result{Name: "specific project retrieval", Category: CategoryRepository, Critical: true}
	var project struct {
		Name string `json:"name"`
	}
	if err := client.Get(ctx, "projects/"+cfg.TestProjectID, &project); err != nil {
		res.Status = StatusFail
		res.Err = err.Error()
		return res
	}
	res.Status = StatusPass
	res.Details = fmt.Sprintf("project: %s", project.Name)
	return res
}

// --- Repository archive download ---

type RepoArchiveCheck struct{}

func (RepoArchiveCheck) Name() string                    { return "repository archive download" }
func (RepoArchiveCheck) Category() Category              { return CategoryRepository }
func (RepoArchiveCheck) Critical() bool                  { return false }
func (RepoArchiveCheck) Enabled(cfg *config.Config) bool { return cfg.Categories.Repository }

func (RepoArchiveCheck) Run(ctx context.Context, client *gitlabclient.Client, cfg *config.Config) Result {
	if cfg.TestProjectID == "" {
		return skipNoProject("repository archive download", CategoryRepository)
	}
	res := Result{Name: "repository archive download", Category: CategoryRepository}
	// A HEAD-style presence check via Get with nil decode target is enough
	// to prove the endpoint responds without downloading the full archive
	// on every run — the old script downloaded it fully every time.
	endpoint := fmt.Sprintf("projects/%s/repository/archive.tar.gz", cfg.TestProjectID)
	if err := client.Get(ctx, endpoint, nil); err != nil {
		res.Status = StatusFail
		res.Err = err.Error()
		return res
	}
	res.Status = StatusPass
	res.Details = "archive endpoint responded"
	return res
}

func BuildRepositoryChecks() []Check {
	return []Check{
		ProjectListingCheck{},
		ProjectRetrievalCheck{},
		projectScopedCheck{name: "project members access", endpoint: "/members", critical: false},
		projectScopedCheck{name: "project variables access", endpoint: "/variables", critical: false},
		projectScopedCheck{name: "repository tree access", endpoint: "/repository/tree", critical: true},
		projectScopedCheck{name: "branches listing", endpoint: "/repository/branches", critical: false},
		projectScopedCheck{name: "tags listing", endpoint: "/repository/tags", critical: false},
		projectScopedCheck{name: "commits listing", endpoint: "/repository/commits", critical: false},
		RepoArchiveCheck{},
	}
}
